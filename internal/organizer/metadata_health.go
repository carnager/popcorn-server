package organizer

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

// Inspect saved XML only. An episode file can contain multiple sibling roots.
// Provider IDs are compared only between titles of the same kind and library.
func inspectMetadata(id, raw string) (string, string, string) {
	var findings []StudioHygieneItem
	issue := func(kind, detail string, count int) {
		findings = append(findings, StudioHygieneItem{Kind: kind, Detail: detail, Count: count})
	}
	expected := map[string]string{"m": "movie", "s": "tvshow", "e": "episodedetails"}[strings.SplitN(id, ":", 2)[0]]
	dec := xml.NewDecoder(strings.NewReader(raw))
	var name, provider string
	roots, dead := 0, 0
	missingTitle := false
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			issue("invalid", "Invalid XML", 0)
			break
		}
		if text, ok := token.(xml.CharData); ok && strings.TrimSpace(string(text)) != "" {
			issue("invalid", "Unexpected text outside metadata", 0)
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local != expected || (roots > 0 && expected != "episodedetails") {
			issue("inconsistent", "Unexpected document type for this title", 0)
			break
		}
		var probe nfoRootProbe
		if dec.DecodeElement(&probe, &start) != nil {
			issue("invalid", "Invalid XML", 0)
			break
		}
		roots++
		if name == "" {
			name = strings.TrimSpace(probe.Title)
		}
		if strings.TrimSpace(probe.Title) == "" {
			missingTitle = true
		}
		if expected == "episodedetails" {
			continue
		}
		tmdb, imdb, tvdb := probeIDs(probe)
		if tmdb > 0 {
			provider = fmt.Sprintf("%s:%d", expected, tmdb)
		} else if imdb != "" || tvdb > 0 {
			issue("missing_tmdb", "Missing TMDb ID · external ID available", 0)
		} else {
			issue("unmatched", "No provider ID", 0)
		}
		for _, a := range probe.Actors {
			if isLegacyOrBrokenThumb(strings.TrimSpace(a.Thumb)) {
				dead++
			}
		}
	}
	if len(findings) > 0 && (findings[len(findings)-1].Kind == "invalid" || findings[len(findings)-1].Kind == "inconsistent") {
		findings = findings[len(findings)-1:]
		provider = ""
	} else {
		if roots == 0 {
			issue("missing", "No saved XML", 0)
		} else if missingTitle {
			issue("incomplete", "Missing title", 0)
		}
		if dead > 0 {
			issue("dead_thumbs", fmt.Sprintf("%d legacy actor image references", dead), dead)
		}
	}
	b, _ := json.Marshal(findings)
	return name, provider, string(b)
}

func (s *Service) healthWorker(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		n, err := s.checkMetadataBatch(ctx)
		delay := 2 * time.Second
		if err != nil && ctx.Err() == nil && s.log != nil {
			s.log.Warn("metadata health", "error", err)
		}
		if n == 64 && err == nil {
			delay = 50 * time.Millisecond
		}
		timer.Reset(delay)
	}
}

// Release the reader before parsing or writing. A concurrent edit leaves its
// entry dirty for the next batch, even when it replaces a path at revision 0.
func (s *Service) checkMetadataBatch(ctx context.Context) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT h.title_id,m.xml FROM studio_health h CROSS JOIN studio_metadata m
 WHERE h.findings IS NULL AND m.title_id=h.title_id LIMIT 64`)
	if err != nil {
		return 0, err
	}
	type row struct{ id, raw, name, provider, findings string }
	batch := []row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.raw); err != nil {
			rows.Close()
			return 0, err
		}
		batch = append(batch, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(batch) == 0 {
		return 0, err
	}
	for i, r := range batch {
		batch[i].name, batch[i].provider, batch[i].findings = inspectMetadata(r.id, r.raw)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, r := range batch {
		if _, err = tx.ExecContext(ctx, `UPDATE studio_health SET title=?,provider_id=?,findings=? WHERE title_id=? AND findings IS NULL AND EXISTS (SELECT 1 FROM studio_metadata WHERE title_id=? AND xml=?)`, r.name, r.provider, r.findings, r.id, r.id, r.raw); err != nil {
			return 0, err
		}
	}
	return len(batch), tx.Commit()
}

func (s *Service) MetadataHealth(ctx context.Context) (StudioHygieneReport, error) {
	rep := StudioHygieneReport{Items: []StudioHygieneItem{}, ScannedAt: time.Now().Format(time.RFC3339)}
	s.mu.RLock()
	libs := map[string]string{}
	for _, lib := range s.libs {
		libs[lib.ID] = lib.Path
	}
	s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `SELECT h.title_id,m.library_id,m.path,coalesce(h.title,''),coalesce(h.findings,''),coalesce(h.provider_id,'')
 FROM studio_health h JOIN studio_metadata m USING(title_id) ORDER BY h.title_id`)
	if err != nil {
		return rep, err
	}
	defer rows.Close()
	type key struct{ lib, provider string }
	matches := map[key][]StudioHygieneItem{}
	for rows.Next() {
		var item StudioHygieneItem
		var lib, findings, provider string
		if err := rows.Scan(&item.ID, &lib, &item.Path, &item.Title, &findings, &provider); err != nil {
			return rep, err
		}
		root, ok := libs[lib]
		if !ok {
			continue
		}
		if findings == "" {
			rep.Pending++
			continue
		}
		rep.ScannedNFOs++
		if item.Title == "" {
			item.Title = filepath.Base(item.Path)
		}
		rel, _ := filepath.Rel(root, item.Path)
		item.RelPath = lib + " / " + filepath.ToSlash(rel)
		if provider != "" {
			k := key{lib, provider}
			matches[k] = append(matches[k], item)
		}
		var issues []StudioHygieneItem
		if err := json.Unmarshal([]byte(findings), &issues); err != nil {
			return rep, err
		}
		for _, issue := range issues {
			item.Kind, item.Detail, item.Count = issue.Kind, issue.Detail, issue.Count
			switch issue.Kind {
			case "dead_thumbs":
				rep.DeadThumbNFOs++
				rep.DeadThumbCount += issue.Count
			case "missing_tmdb":
				rep.MissingTMDbNFOs++
			}
			rep.Items = append(rep.Items, item)
		}
	}
	for k, items := range matches {
		if len(items) > 1 {
			for _, item := range items {
				item.Kind = "duplicate"
				item.Detail = "Shared TMDb ID · " + strings.SplitN(k.provider, ":", 2)[1]
				rep.Items = append(rep.Items, item)
			}
		}
	}
	return rep, rows.Err()
}

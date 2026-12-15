package organizer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"popcorn/internal/media"
	"popcorn/internal/nfoexport"
)

// ExportQueue lists unsynchronized documents without opening NFOs or decoding
// their XML and full Studio snapshots.
type ExportQueue struct {
	AgentState  string           `json:"agentState,omitempty"`
	Rate        int              `json:"rate"`
	LastSuccess int64            `json:"lastSuccess"`
	Paused      []string         `json:"paused"`
	Documents   []ExportDocument `json:"documents"`
}

type ExportDocument struct {
	Attempts int    `json:"attempts"`
	Due      int64  `json:"due"`
	ID       string `json:"id"`
	Library  string `json:"library"`
	Path     string `json:"path"`
	State    string `json:"state"`
	Message  string `json:"message,omitempty"`
}

func (s *Service) ExportQueue(ctx context.Context) (ExportQueue, error) {
	out := ExportQueue{Paused: []string{}, Documents: []ExportDocument{}}
	if s.agent != nil {
		out.AgentState = "offline"
		if s.agent.Connected() {
			out.AgentState = "connected"
		}
	}
	if err := s.db.QueryRowContext(ctx, "SELECT rate,last_success FROM studio_export_settings WHERE id=1").Scan(&out.Rate, &out.LastSuccess); err != nil {
		return out, err
	}
	s.mu.RLock()
	for _, lib := range s.libs {
		if lib.PauseNFOExports {
			out.Paused = append(out.Paused, lib.ID)
		}
	}
	s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `SELECT title_id,library_id,path,state,message,attempts,due FROM studio_metadata
 WHERE state IN ('conflict','pending') ORDER BY state, attempts DESC,library_id,path,title_id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var doc ExportDocument
		if err := rows.Scan(&doc.ID, &doc.Library, &doc.Path, &doc.State, &doc.Message, &doc.Attempts, &doc.Due); err != nil {
			return out, err
		}
		doc.State = s.visibleExportState(doc.Library, doc.State)
		out.Documents = append(out.Documents, doc)
	}
	return out, rows.Err()
}

// A snapshot and its export intent share a row. A new edit replaces the
// desired XML, never the last acknowledged XML or the in-flight write.
func (s *Service) rememberDetail(ctx context.Context, t *upkeepTitle, d StudioTitleDetail, xml string, observed int64) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	summary, err := json.Marshal(d.Title)
	if t.Kind == "episode" {
		summary = nil
	}
	if err != nil {
		return err
	}
	path := t.item.Path
	if t.Kind == "tv" {
		path = t.dir
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO studio_metadata(title_id,library_id,media_path,path,detail,xml,base_xml,summary)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(title_id) DO UPDATE SET
 library_id=excluded.library_id,media_path=excluded.media_path,path=excluded.path,
 summary=excluded.summary,detail=excluded.detail,xml=excluded.xml,base_xml=excluded.xml,
 revision=revision+(xml<>excluded.xml) WHERE state='synced' AND revision=?`, t.ID, t.lib.ID, path, t.nfo, raw, xml, xml, summary, observed)
	return err
}

// Pausing is a library policy. Preserve the actual queue state and retry
// history so resuming needs neither a migration nor another scan.
func (s *Service) visibleExportState(library, state string) string {
	if state != "pending" {
		return state
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, lib := range s.libs {
		if lib.ID == library && !lib.PauseNFOExports {
			return state
		}
	}
	return "paused"
}

func (s *Service) savedDetail(ctx context.Context, id string) (StudioTitleDetail, string, error) {
	var d StudioTitleDetail
	var b []byte
	var xml, state, msg string
	var rev int64
	err := s.db.QueryRowContext(ctx, `SELECT detail,xml,revision,state,message FROM studio_metadata WHERE title_id=?`, id).Scan(&b, &xml, &rev, &state, &msg)
	if err != nil {
		return d, "", err
	}
	if err = json.Unmarshal(b, &d); err != nil {
		return d, "", err
	}
	d.Revision, d.ExportState, d.ExportError = rev, s.visibleExportState(d.Title.LibraryID, state), msg
	if rev > 0 && state == "synced" && xml != "" {
		d.HasNFO = true
		d.Title.HasNFO = true
	}
	return d, xml, nil
}

var ErrStaleMetadata = errors.New("metadata changed, reload before saving")

func (s *Service) StudioSaveNFO(ctx context.Context, id string, in StudioNFO) (StudioTitleDetail, error) {
	return s.SaveMetadata(ctx, id, in, nil)
}

func (s *Service) SaveMetadata(ctx context.Context, id string, in StudioNFO, expected *int64) (StudioTitleDetail, error) {
	if strings.HasPrefix(id, "e:") {
		return s.saveEpisode(ctx, id, in, expected)
	}
	t, _, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return StudioTitleDetail{}, err
	}
	d, xml, err := s.savedDetail(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err = s.studioTitleDetail(ctx, id, false); err != nil {
			return d, err
		}
		d, xml, err = s.savedDetail(ctx, id)
	}
	if err != nil {
		return d, err
	}
	if expected != nil && *expected != d.Revision {
		return d, ErrStaleMetadata
	}
	if d.Title.LibraryID != t.lib.ID || filepath.Dir(d.NFOPath) != t.dir {
		return d, ErrStaleMetadata
	}
	updated, err := applyStudioNFOPatch(xml, t.Kind, in)
	if err != nil {
		return d, err
	}
	return s.commitDocument(ctx, t, d, updated, nil, false)
}

func (s *Service) commitDocument(ctx context.Context, t *upkeepTitle, d StudioTitleDetail, updated string, reviewed *string, replaceCast bool) (StudioTitleDetail, error) {
	id := t.ID
	n, ok := parseStudioNFO([]byte(updated), t.dir, nil)
	if !ok {
		return d, fmt.Errorf("invalid metadata")
	}
	if !replaceCast {
		n.Actors = d.NFO.Actors
	}
	doc, err := media.ParseDocument(updated)
	if err != nil {
		return d, err
	}
	d.NFO = n
	row := &d.Title
	row.Rating = doc.Rating
	if n.Title != "" {
		row.Title = n.Title
	}
	row.Year, row.SortTitle, row.OriginalTitle = n.Year, n.SortTitle, n.OriginalTitle
	row.Genres, row.OfficialRating, row.IMDbID = n.Genres, n.OfficialRating, n.IMDbID
	row.TMDbID, _ = strconv.Atoi(n.TMDbID)
	row.TVDbID, _ = strconv.Atoi(n.TVDbID)
	raw, err := json.Marshal(d)
	if err != nil {
		return d, err
	}
	summary, err := json.Marshal(d.Title)
	if t.Kind == "episode" {
		summary = nil
	}
	if err != nil {
		return d, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE studio_metadata SET writing=CASE WHEN ? IS NULL THEN writing END,base_xml=COALESCE(?,base_xml),summary=?,detail=?,xml=?,revision=revision+1,
 state='pending',message='',attempts=0,due=unixepoch()+1 WHERE title_id=? AND revision=? AND path=?`, reviewed, reviewed, summary, raw, updated, id, d.Revision, d.NFOPath)
	if err != nil {
		return d, err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return d, ErrStaleMetadata
	}
	sortTitle := n.SortTitle
	if sortTitle == "" {
		sortTitle = row.Title
	}
	join := func(l []string) string { return strings.Join(l, ", ") }
	if t.Kind == "episode" {
		err = doc.IndexEpisodeTx(ctx, tx, t.item)
	} else if t.Kind == "movie" {
		_, err = tx.ExecContext(ctx, `UPDATE media_items SET title=?,sort_title=?,original_title=?,year=?,overview=?,tagline=?,official_rating=?,genres=?,studios=?,countries=?,directors=?,writers=?,premiered=?,imdb_id=?,tmdb_id=?,updated_at=CURRENT_TIMESTAMP WHERE id=? AND library_id=? AND path=?`, row.Title, strings.ToLower(sortTitle), n.OriginalTitle, n.Year, n.Plot, n.Tagline, n.OfficialRating, join(n.Genres), join(n.Studios), join(n.Countries), join(n.Directors), join(n.Writers), n.Premiered, n.IMDbID, n.TMDbID, t.item.ID, t.lib.ID, t.item.Path)
	} else {
		// show_title is also the join key for episodes and user state.
		_, err = tx.ExecContext(ctx, `UPDATE media_shows SET sort_title=?,original_title=?,year=?,overview=?,genres=?,premiered=?,imdb_id=?,tmdb_id=?,tvdb_id=?,updated_at=CURRENT_TIMESTAMP WHERE library_id=? AND show_title=?`, strings.ToLower(sortTitle), n.OriginalTitle, n.Year, n.Plot, join(n.Genres), n.Premiered, n.IMDbID, n.TMDbID, n.TVDbID, t.lib.ID, t.item.ShowTitle)
	}
	if err != nil {
		return d, err
	}
	if t.Kind == "tv" && row.Title != "" && t.item.ShowTitle != row.Title {
		if err := media.RenameShowTx(ctx, tx, t.lib.ID, t.item.ShowTitle, row.Title); err != nil {
			return d, err
		}
	}
	item := t.item
	if t.Kind == "tv" {
		item.ShowTitle = row.Title
	}
	if t.Kind != "episode" {
		if err = doc.IndexTitleTx(ctx, tx, item, replaceCast); err != nil {
			return d, err
		}
	}
	if err = tx.Commit(); err != nil {
		return d, err
	}
	if s.onMetadataCommit != nil {
		s.onMetadataCommit()
	}
	d.Revision++
	d.ExportState, d.ExportError = s.visibleExportState(t.lib.ID, "pending"), ""
	s.revision.Add(1)
	if t.Kind != "episode" {
		s.patchStudioCacheTitle(*row)
	}
	return d, nil
}

// SetExportRate limits all background publishers, including automatic fills.
func (s *Service) SetExportRate(ctx context.Context, rate int) error {
	if rate < 1 || rate > 32 {
		return fmt.Errorf("choose 1 to 32 files per second")
	}
	_, err := s.db.ExecContext(ctx, "UPDATE studio_export_settings SET rate=? WHERE id=1", rate)
	return err
}

// SyncNow lifts retry delays only for enabled libraries. Publication stays
// serialized in the worker and retains the normal conflict checks.
func (s *Service) SyncNow(ctx context.Context) error    { return s.syncPending(ctx, false) }
func (s *Service) AgentReady(ctx context.Context) error { return s.syncPending(ctx, true) }
func (s *Service) syncPending(ctx context.Context, agentOnly bool) error {
	s.mu.RLock()
	var enabled []string
	for _, lib := range s.libs {
		if !lib.PauseNFOExports && (!agentOnly || (s.agent != nil && s.agent.Roots[lib.ID] == lib.Path)) {
			enabled = append(enabled, lib.ID)
		}
	}
	s.mu.RUnlock()
	ids, err := json.Marshal(enabled)
	if err != nil {
		return err
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE studio_metadata SET due=0 WHERE state='pending' AND library_id IN (SELECT value FROM json_each(?))`, string(ids)); err != nil {
		return err
	}
	select {
	case s.exportWake <- struct{}{}:
	default:
	}
	return nil
}

func (s *Service) exportWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.exportWake:
		}
		for i := 0; i < 32; i++ {
			err := s.exportOne(ctx)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				if s.log != nil {
					s.log.Warn("NFO export", "error", err)
				}
				break
			}
		}
	}
}

var errExternalEdit = errors.New("NFO changed outside Studio")

func (s *Service) exportOne(ctx context.Context) error {
	return s.exportRevision(ctx, "", 0)
}

// Background fill publishes its committed revision before checking the
// resulting assets. Both workers share serialization, validation and retries.
func (s *Service) exportRevision(ctx context.Context, key string, revision int64) error {
	s.exportMu.Lock()
	defer s.exportMu.Unlock()
	var id, library, mediaPath, path, base, target string
	var writing sql.NullString
	var rev int64
	var attempts int
	query := `SELECT title_id,library_id,media_path,path,base_xml,xml,writing,revision,attempts FROM studio_metadata WHERE state='pending' AND `
	var args []any
	if key == "" {
		s.mu.RLock()
		var enabled []string
		for _, lib := range s.libs {
			if !lib.PauseNFOExports {
				enabled = append(enabled, lib.ID)
			}
		}
		s.mu.RUnlock()
		if len(enabled) == 0 {
			return sql.ErrNoRows
		}
		ids, err := json.Marshal(enabled)
		if err != nil {
			return err
		}
		query += "due<=unixepoch() AND library_id IN (SELECT value FROM json_each(?)) ORDER BY due LIMIT 1"
		args = []any{string(ids)}
	} else {
		query += "title_id=? AND revision=?"
		args = []any{key, revision}
	}
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&id, &library, &mediaPath, &path, &base, &target, &writing, &rev, &attempts)
	if err != nil {
		return err
	}
	if s.visibleExportState(library, "pending") == "paused" {
		return sql.ErrNoRows
	}
	var rate int
	if err := s.db.QueryRowContext(ctx, "SELECT rate FROM studio_export_settings WHERE id=1").Scan(&rate); err != nil {
		return err
	}
	if delay := time.Until(s.lastExport.Add(time.Second / time.Duration(max(1, rate)))); delay > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	s.lastExport = time.Now()
	if s.visibleExportState(library, "pending") == "paused" {
		return sql.ErrNoRows
	}
	publish := func() error {
		t, _, err := s.resolveDocument(ctx, id)
		if err != nil {
			return err
		}
		current := t.item.Path
		if t.Kind == "episode" && path != t.nfo {
			return ErrStaleMetadata
		}
		if t.Kind == "tv" {
			current = t.dir
		}
		if library != t.lib.ID || mediaPath != current || filepath.Dir(path) != t.dir {
			return ErrStaleMetadata
		}
		recordIntent := func(observed string) error {
			res, err := s.db.ExecContext(ctx, `UPDATE studio_metadata SET writing=?,base_xml=? WHERE title_id=? AND revision=?`, target, observed, id, rev)
			if err != nil {
				return err
			}
			if count, _ := res.RowsAffected(); count != 1 {
				return ErrStaleMetadata
			}
			return nil
		}
		var host string
		agentRoot := ""
		if s.agent != nil {
			agentRoot = s.agent.Roots[library]
		}
		if agentRoot != "" && filepath.Clean(t.lib.Path) != agentRoot {
			return errors.New("agent root differs from configured library")
		}
		if raw := os.Getenv("POPCORN_NFO_HELPERS"); agentRoot == "" && raw != "" {
			var helpers map[string]string
			if err := json.Unmarshal([]byte(raw), &helpers); err != nil {
				return fmt.Errorf("invalid POPCORN_NFO_HELPERS mapping")
			}
			var ok bool
			if host, ok = helpers[library]; ok && host == "" {
				return errors.New("empty SSH helper host")
			}
		}
		if agentRoot != "" || host != "" {
			media, err := filepath.Rel(t.lib.Path, t.item.Path)
			if err != nil {
				return err
			}
			file, err := filepath.Rel(t.lib.Path, path)
			if err != nil {
				return err
			}
			req := nfoexport.Request{Media: media, File: file}
			authorize := func(hash string) error {
				if hash == nfoexport.Digest(base) {
					return recordIntent(base)
				}
				if writing.Valid && hash == nfoexport.Digest(writing.String) {
					return recordIntent(writing.String)
				}
				return errExternalEdit
			}
			if agentRoot != "" {
				err = s.agent.Publish(ctx, library, req, target, authorize)
			} else {
				err = nfoexport.Publish(ctx, host, req, target, authorize)
			}
			if errors.Is(err, nfoexport.ErrConflict) {
				return errExternalEdit
			}
			return err
		}
		if _, err = os.Stat(t.item.Path); err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		missing := errors.Is(err, os.ErrNotExist)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if string(b) == target {
			return nil
		}
		if string(b) != base && (!writing.Valid || string(b) != writing.String) {
			return errExternalEdit
		}
		if err := recordIntent(string(b)); err != nil {
			return err
		}
		err = writeAtomicDocument(path, []byte(target), missing)
		if errors.Is(err, os.ErrExist) {
			return errExternalEdit
		}
		return err
	}
	if err = publish(); err != nil {
		state := "pending"
		if errors.Is(err, errExternalEdit) || errors.Is(err, ErrStaleMetadata) {
			state = "conflict"
		}
		_, err = s.db.ExecContext(ctx, `UPDATE studio_metadata SET state=?,message=?,attempts=attempts+1,due=unixepoch()+? WHERE title_id=? AND revision=?`, state, err.Error(), 1<<min(attempts+1, 10), id, rev)
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE studio_metadata SET base_xml=?,writing=NULL,message='',attempts=0,
 state=CASE WHEN revision=? THEN 'synced' ELSE 'pending' END WHERE title_id=?`, target, rev, id)
	return err
}

// A moved or deleted destination must not be recreated by a pending export.
func (s *Service) dropSyncedSnapshot(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if dir, ok := strings.CutPrefix(id, "s:"); ok {
		var pending bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_metadata WHERE title_id LIKE 'e:%' AND state!='synced' AND media_path>=? AND media_path<?)`, dir+string(filepath.Separator), dir+string(filepath.Separator+1)).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return errors.New("resolve pending episode exports before moving or deleting the show")
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM studio_metadata WHERE title_id=? AND state='synced'", id); err != nil {
		return err
	}
	var pending bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM studio_metadata WHERE title_id=?)", id).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return errors.New("resolve the pending metadata export before moving or deleting this title")
	}
	return tx.Commit()
}

// Fill only creates missing documents. A saved edit, even one whose export
// is still pending, takes precedence over freshly fetched provider data.
func (s *Service) fillDocument(ctx context.Context, t *upkeepTitle, ep *episodeRef, data []byte, added *int) error {
	target, d, current, err := s.maintenanceInput(ctx, t, ep)
	if err != nil {
		return err
	}
	if current != "" || d.ExportState != "synced" {
		return nil
	}
	if !wellFormedXML(string(data)) {
		return errors.New("invalid generated metadata")
	}
	saved, err := s.commitDocument(ctx, target, d, string(data), nil, true)
	if err != nil {
		return err
	}
	if saved.ExportState == "paused" {
		*added++
		return nil
	}
	if err = s.exportRevision(ctx, target.ID, saved.Revision); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	latest, _, err := s.savedDetail(ctx, target.ID)
	if err != nil {
		return err
	}
	if latest.ExportState != "synced" {
		return fmt.Errorf("metadata saved, export %s: %s", latest.ExportState, latest.ExportError)
	}
	*added++
	return nil
}

package organizer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"popcorn/internal/media"
)

// Project only title summaries. Loading every detail would also decode every
// cast list and episode whenever the Studio grid is opened.
func (s *Service) applyInventory(ctx context.Context, titles []StudioTitle) error {
	byID := make(map[string]*StudioTitle, len(titles))
	for i := range titles {
		byID[titles[i].ID] = &titles[i]
	}
	rows, err := s.db.QueryContext(ctx, `SELECT title_id,summary FROM studio_metadata WHERE summary IS NOT NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return err
		}
		if row := byID[id]; row != nil {
			var stored StudioTitle
			if err := json.Unmarshal(data, &stored); err != nil {
				return err
			}
			if stored.LibraryID != row.LibraryID || stored.Dir != row.Dir {
				continue
			}
			stored.ItemID = row.ItemID
			stored.EpisodeCount, stored.SeasonCount = row.EpisodeCount, row.SeasonCount
			stored.SizeBytes = row.SizeBytes
			*row = stored
		}
	}
	return rows.Err()
}

func (s *Service) inventoryWorker(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if media.ScanInProgress() {
			continue
		}
		if err := s.refreshBatch(ctx); err != nil && ctx.Err() == nil && s.log != nil {
			s.log.Warn("Studio inventory refresh", "error", err)
		}
	}
}

func (s *Service) refreshBatch(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT i.id,q.generation,i.kind,i.library_id,i.path
 FROM studio_inventory_queue q JOIN media_items i ON i.id=q.item_id
 WHERE q.due<=unixepoch() ORDER BY q.due LIMIT 128`)
	if err != nil {
		return err
	}
	type task struct{ item, generation int64 }
	grouped := map[string][]task{}
	s.mu.RLock()
	roots := map[string]string{}
	for _, l := range s.libs {
		roots[l.ID] = l.Path
	}
	s.mu.RUnlock()
	for rows.Next() {
		var job task
		var kind, library, path string
		if err := rows.Scan(&job.item, &job.generation, &kind, &library, &path); err != nil {
			rows.Close()
			return err
		}
		id := "m:" + strconv.FormatInt(job.item, 10)
		if kind == "episode" {
			rel, err := filepath.Rel(roots[library], path)
			if err == nil {
				first, _, _ := strings.Cut(rel, string(filepath.Separator))
				id = "s:" + filepath.Join(roots[library], first)
			}
		}
		grouped[id] = append(grouped[id], job)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for id, jobs := range grouped {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if media.ScanInProgress() {
			break
		}
		err := s.refreshInventory(ctx, id)
		for _, job := range jobs {
			query := "DELETE FROM studio_inventory_queue WHERE item_id=? AND generation=?"
			if err != nil {
				query = "UPDATE studio_inventory_queue SET due=unixepoch()+300 WHERE item_id=? AND generation=?"
			}
			if _, dbErr := s.db.ExecContext(ctx, query, job.item, job.generation); dbErr != nil {
				return dbErr
			}
		}
	}
	return nil
}

func (s *Service) refreshInventory(ctx context.Context, id string) error {
	var pending bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_metadata WHERE title_id=? AND state!='synced')`, id).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return ErrStaleMetadata
	}
	t, _, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return err
	}
	if _, err = os.Stat(t.item.Path); err != nil {
		return err
	}
	_, err = s.studioTitleDetail(ctx, id, false)
	if err != nil {
		return err
	}
	s.revision.Add(1)
	s.InvalidateStudioCatalog()
	return nil
}

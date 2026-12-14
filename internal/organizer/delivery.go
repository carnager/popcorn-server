package organizer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// AcceptDelivery inspects only the atomic rename target. Replays can arrive
// after a successful import has removed the source, so check the receipt first.
func (s *Service) AcceptDelivery(ctx context.Context, path, delivery string, choice *Choice, auto bool) (string, int64, error) {
	path = filepath.Clean(path)
	root, name := filepath.Dir(path), filepath.Base(path)
	if !filepath.IsAbs(path) || strings.HasPrefix(name, ".") || len(delivery) > 256 {
		return "", 0, errors.New("invalid delivery")
	}
	id := ReleaseID(root, name)
	if delivery != "" {
		var prior string
		var job int64
		err := s.db.QueryRowContext(ctx, "SELECT release_id,job_id FROM acquisition_receipts WHERE delivery_id=?", delivery).Scan(&prior, &job)
		if err == nil {
			if prior != id {
				return "", 0, errors.New("delivery ID reused for a different release")
			}
			return prior, job, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", 0, err
		}
	}
	incoming := s.IncomingDir()
	if root == incoming || slices.Contains(s.Folders(), root) {
		if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", 0, errors.New("release missing or symbolic link")
		}
		r, ok := detectEntry(ctx, root, name, s.lister, time.Now())
		if !ok || r.partial || r.Kind == KindIgnored {
			return "", 0, errors.New("release unavailable or incomplete")
		}
		r.Incoming = root == incoming
		r.Busy = false
		if delivery == "" {
			delivery = fmt.Sprintf("legacy:%s:%d:%d", id, r.Size, r.ModTime)
			var job int64
			err := s.db.QueryRowContext(ctx, "SELECT job_id FROM acquisition_receipts WHERE delivery_id=?", delivery).Scan(&job)
			if err == nil {
				return id, job, nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return "", 0, err
			}
		}
		s.mu.RLock()
		idx := s.index
		s.mu.RUnlock()
		if idx == nil {
			var err error
			idx, err = s.buildIndex(ctx)
			if err != nil {
				return "", 0, err
			}
		}
		s.MarkSettled(path)
		s.mu.Lock()
		if s.index == nil {
			s.index = idx
		}
		e := &entry{Release: r}
		if old := s.entries[id]; old != nil {
			e.choice = old.choice
			e.Match = old.Match
		}
		e.judge(s.index)
		s.entries[id] = e
		s.mu.Unlock()
	} else {
		if delivery != "" {
			return "", 0, errors.New("delivery outside configured Inbox")
		}
		// Preserve hand-selected releases supported by the legacy bridge.
		s.MarkSettled(path)
		var err error
		id, err = s.AddManual(ctx, path)
		if err != nil {
			return "", 0, err
		}
	}
	if choice != nil {
		if err := s.SetChoice(ctx, id, choice); err != nil {
			return "", 0, err
		}
	}
	if auto {
		job, err := s.queueImport(ctx, id, delivery)
		return id, job, err
	}
	if delivery != "" {
		if _, err := s.db.ExecContext(ctx, "INSERT INTO acquisition_receipts(delivery_id,release_id,job_id) VALUES(?,?,0)", delivery, id); err != nil {
			return "", 0, err
		}
	}
	return id, 0, nil
}

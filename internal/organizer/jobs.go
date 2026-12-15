package organizer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"popcorn/internal/config"
)

// Job states.
const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobDone      = "done"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

const stagingName = ".cinnamon-staging"

// JobView is one import as the page sees it.
type JobView struct {
	ID         int64    `json:"id"`
	ReleaseID  string   `json:"releaseId"`
	Title      string   `json:"title"`
	Status     string   `json:"status"`
	Stage      string   `json:"stage,omitempty"`
	Done       int64    `json:"done,omitempty"`
	Total      int64    `json:"total,omitempty"`
	Error      string   `json:"error,omitempty"`
	Warnings   []string `json:"warnings,omitempty"`
	Target     string   `json:"target,omitempty"`
	CreatedAt  string   `json:"createdAt,omitempty"`
	FinishedAt string   `json:"finishedAt,omitempty"`
}

type runningJob struct {
	view   JobView
	done   atomic.Int64
	cancel context.CancelFunc
	// publishing jobs can no longer be cancelled
	publishing atomic.Bool
}

// Start runs the import worker. Jobs interrupted by a restart run again from
// the beginning: nothing reaches the library before the final step, so all an
// interruption leaves behind is a staging folder, which is removed here.
func (s *Service) Start(ctx context.Context) {
	_, _ = s.db.ExecContext(ctx, `UPDATE organizer_jobs SET status = ?, stage = '' WHERE status = ?`, JobQueued, JobRunning)
	s.wake = make(chan struct{}, 1)
	go s.worker(ctx)
	go s.exportWorker(ctx)
	go s.healthWorker(ctx)
	if s.itemByID != nil {
		go s.inventoryWorker(ctx)
	}
}

func (s *Service) signal() {
	if s.wake == nil {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) worker(ctx context.Context) {
	s.cleanStaging(ctx)
	for {
		id, ok := s.nextJob(ctx)
		if !ok {
			select {
			case <-s.wake:
				continue
			case <-time.After(time.Minute):
				continue
			case <-ctx.Done():
				return
			}
		}
		s.runJob(ctx, id)
		if ctx.Err() != nil {
			return
		}
	}
}

func (s *Service) nextJob(ctx context.Context) (int64, bool) {
	// A job waits until the scan after a restart knows its release.
	s.mu.RLock()
	ready := s.index != nil
	s.mu.RUnlock()
	if !ready {
		var pending int
		_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM organizer_jobs WHERE status = ?`, JobQueued).Scan(&pending)
		if pending > 0 {
			s.RefreshIfStale(ctx, 0)
		}
		return 0, false
	}
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM organizer_jobs WHERE status = ? ORDER BY id LIMIT 1`, JobQueued).Scan(&id)
	return id, err == nil
}

func (s *Service) stagingRoots() []string {
	s.mu.RLock()
	libs := append([]config.Library(nil), s.libs...)
	s.mu.RUnlock()
	seen := map[string]bool{}
	var out []string
	for _, l := range libs {
		dir := filepath.Join(filepath.Dir(filepath.Clean(l.Path)), stagingName)
		if !seen[dir] {
			seen[dir] = true
			out = append(out, dir)
		}
	}
	return out
}

// cleanStaging removes leftovers of interrupted jobs. It only ever touches
// job-<n> folders inside the staging folder.
func (s *Service) cleanStaging(context.Context) {
	for _, root := range s.stagingRoots() {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), "job-") {
				_ = os.RemoveAll(filepath.Join(root, e.Name()))
			}
		}
	}
}

// Import queues a release that is ready to be added.
func (s *Service) Import(ctx context.Context, id string) (int64, error) {
	return s.queueImport(ctx, id, "")
}
func (s *Service) queueImport(ctx context.Context, id, delivery string) (int64, error) {
	s.mu.RLock()
	e := s.entries[id]
	idx := s.index
	var snapshot entry
	if e != nil {
		snapshot = *e
		snapshot.Files = append([]File{}, e.Files...)
	}
	s.mu.RUnlock()
	if e == nil || idx == nil {
		return 0, ErrNotFound
	}
	if s.tmdb == nil {
		return 0, fmt.Errorf("TMDb is not configured")
	}
	var active int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM organizer_jobs WHERE release_id = ? AND status IN (?, ?)`, id, JobQueued, JobRunning).Scan(&active); err != nil {
		return 0, err
	}
	if active > 0 {
		return 0, fmt.Errorf("this release is already being added")
	}
	plan := s.buildPlan(ctx, &snapshot, idx)
	if !plan.Ready {
		return 0, fmt.Errorf("not ready: %s", strings.Join(plan.Blockers, "; "))
	}
	title := snapshot.Title
	if snapshot.Match != nil {
		title = snapshot.Match.Title
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM organizer_jobs WHERE release_id=? AND status IN (?,?)`, id, JobQueued, JobRunning).Scan(&active); err != nil {
		return 0, err
	}
	if active > 0 {
		return 0, fmt.Errorf("this release is already being added")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO organizer_jobs(release_id, title, status, release_size, release_mod) VALUES (?, ?, ?, ?, ?)`,
		id, title, JobQueued, snapshot.Size, snapshot.ModTime)
	if err != nil {
		return 0, err
	}
	jobID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if delivery != "" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO acquisition_receipts(delivery_id,release_id,job_id) VALUES(?,?,?)`, delivery, id, jobID); err != nil {
			return 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	s.signal()
	return jobID, nil
}

// CancelJob stops a job before it publishes.
func (s *Service) CancelJob(ctx context.Context, id int64) error {
	s.mu.RLock()
	r := s.running
	s.mu.RUnlock()
	if r != nil && r.view.ID == id {
		if r.publishing.Load() {
			return fmt.Errorf("it is already being published")
		}
		r.cancel()
		return nil
	}
	res, err := s.db.ExecContext(ctx, `UPDATE organizer_jobs SET status = ?, finished_at = CURRENT_TIMESTAMP WHERE id = ? AND status = ?`, JobCancelled, id, JobQueued)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func normalizeSQLiteTime(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return s
}

// Jobs lists active imports and the most recent finished ones.
func (s *Service) Jobs(ctx context.Context) []JobView {
	rows, err := s.db.QueryContext(ctx, `SELECT id, release_id, title, status, COALESCE(stage, ''), COALESCE(error, ''), COALESCE(warnings, ''), COALESCE(target, ''), COALESCE(created_at, ''), COALESCE(finished_at, '')
FROM organizer_jobs ORDER BY CASE WHEN status IN ('queued', 'running') THEN 0 ELSE 1 END, id DESC LIMIT 30`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	s.mu.RLock()
	r := s.running
	s.mu.RUnlock()
	out := []JobView{}
	for rows.Next() {
		var j JobView
		var warnings, createdAt, finishedAt string
		if rows.Scan(&j.ID, &j.ReleaseID, &j.Title, &j.Status, &j.Stage, &j.Error, &warnings, &j.Target, &createdAt, &finishedAt) != nil {
			continue
		}
		j.CreatedAt = normalizeSQLiteTime(createdAt)
		j.FinishedAt = normalizeSQLiteTime(finishedAt)
		if warnings != "" {
			j.Warnings = strings.Split(warnings, "\n")
		}
		if r != nil && r.view.ID == j.ID {
			s.mu.RLock()
			j.Stage, j.Total = r.view.Stage, r.view.Total
			s.mu.RUnlock()
			j.Status, j.Done = JobRunning, r.done.Load()
		}
		out = append(out, j)
	}
	return out
}

func (s *Service) setStage(r *runningJob, stage string, total int64) {
	s.mu.Lock()
	r.view.Stage, r.view.Total = stage, total
	s.mu.Unlock()
	r.done.Store(0)
}

func (s *Service) finishJob(ctx context.Context, id int64, status, errText string, warnings []string, target string) {
	// The service context may be gone during shutdown; the record still matters.
	_, _ = s.db.ExecContext(context.WithoutCancel(ctx), `UPDATE organizer_jobs SET status = ?, stage = '', error = ?, warnings = ?, target = ?, finished_at = CURRENT_TIMESTAMP WHERE id = ?`,
		status, errText, strings.Join(warnings, "\n"), target, id)
}

func (s *Service) runJob(ctx context.Context, id int64) {
	var j JobView
	var size, mod int64
	if err := s.db.QueryRowContext(ctx, `SELECT release_id, title, release_size, release_mod FROM organizer_jobs WHERE id = ?`, id).
		Scan(&j.ReleaseID, &j.Title, &size, &mod); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			s.log.Warn("inbox job load failed", "job", id, "error", err)
		}
		return
	}
	j.ID, j.Status = id, JobRunning
	_, _ = s.db.ExecContext(ctx, `UPDATE organizer_jobs SET status = ? WHERE id = ?`, JobRunning, id)
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	r := &runningJob{view: j, cancel: cancel}
	s.mu.Lock()
	s.running = r
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = nil
		s.mu.Unlock()
	}()
	started := time.Now()
	target, warnings, err := s.importRelease(jobCtx, r, size, mod)
	switch {
	case err == nil:
		s.finishJob(ctx, id, JobDone, "", warnings, target)
		s.log.Info("inbox import finished", "job", id, "title", j.Title, "target", target, "elapsed", time.Since(started).Round(time.Second))
	case ctx.Err() != nil:
		// Shutting down: run it again after the restart.
		_, _ = s.db.ExecContext(context.WithoutCancel(ctx), `UPDATE organizer_jobs SET status = ?, stage = '' WHERE id = ?`, JobQueued, id)
	case errors.Is(err, context.Canceled):
		s.finishJob(ctx, id, JobCancelled, "", nil, "")
	default:
		s.finishJob(ctx, id, JobFailed, err.Error(), warnings, target)
		s.log.Warn("inbox import failed", "job", id, "title", j.Title, "error", err)
	}
}

// staged is one video being prepared.
type stagedFile struct {
	plan     PlannedFile
	file     string // staged video path
	sidecars []string
}

func (s *Service) importRelease(ctx context.Context, r *runningJob, size, mod int64) (string, []string, error) {
	s.setStage(r, "Checking", 0)
	s.mu.RLock()
	e := s.entries[r.view.ReleaseID]
	idx := s.index
	var snapshot entry
	if e != nil {
		snapshot = *e
		snapshot.Files = append([]File{}, e.Files...)
	}
	s.mu.RUnlock()
	if e == nil || idx == nil {
		return "", nil, fmt.Errorf("the download is no longer there")
	}
	if snapshot.Size != size || snapshot.ModTime != mod {
		return "", nil, fmt.Errorf("the download changed after it was queued: review it again")
	}
	plan := s.buildPlan(ctx, &snapshot, idx)
	if !plan.Ready {
		return "", nil, fmt.Errorf("not ready: %s", strings.Join(plan.Blockers, "; "))
	}
	var files []PlannedFile
	var need int64
	for _, f := range plan.Files {
		if f.State == "new" {
			files = append(files, f)
			need += f.Size
		}
	}
	if len(files) == 0 {
		return "", nil, fmt.Errorf("nothing new to add")
	}
	if snapshot.Archived {
		need = snapshot.Size
	} else if snapshot.Incoming {
		need = 0 // linked within the same filesystem, nothing is copied
	}
	stagingRoot := filepath.Join(filepath.Dir(filepath.Clean(plan.Root)), stagingName)
	if err := os.MkdirAll(stagingRoot, 0o755); err != nil {
		return "", nil, fmt.Errorf("staging folder: %w", err)
	}
	if same, err := sameDevice(stagingRoot, plan.Root); err != nil || !same {
		return "", nil, fmt.Errorf("staging folder is not on the library's filesystem")
	}
	if free, err := freeBytes(stagingRoot); err == nil && free < need+need/20+(1<<30) {
		return "", nil, fmt.Errorf("not enough free space on the library disk")
	}
	staging := filepath.Join(stagingRoot, "job-"+strconv.FormatInt(r.view.ID, 10))
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(staging)

	// Metadata comes first: there is no point copying gigabytes for a title
	// TMDb cannot describe.
	s.setStage(r, "Fetching metadata", 0)
	var warnings []string
	var movie tmdbMovie
	var show tmdbShow
	seasons := map[int]map[int]tmdbEpisode{}
	var err error
	if plan.Kind == "movie" {
		if movie, err = s.movieFull(ctx, snapshot.Match.ID); err != nil {
			return "", nil, fmt.Errorf("metadata: %w", err)
		}
	} else {
		if show, err = s.showFull(ctx, snapshot.Match.ID); err != nil {
			return "", nil, fmt.Errorf("metadata: %w", err)
		}
		for _, f := range files {
			if _, ok := seasons[f.Season]; ok {
				continue
			}
			if seasons[f.Season], err = s.seasonFull(ctx, snapshot.Match.ID, f.Season); err != nil {
				return "", nil, fmt.Errorf("metadata: %w", err)
			}
		}
	}

	// Video files.
	done := make([]stagedFile, 0, len(files))
	for i, f := range files {
		dst := filepath.Join(staging, f.Target)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", warnings, err
		}
		label := fmt.Sprintf(" (%d of %d)", i+1, len(files))
		if len(files) == 1 {
			label = ""
		}
		source := filepath.Join(snapshot.Folder, f.Source)
		if f.Archive != "" {
			s.setStage(r, "Extracting"+label, 0)
			archive := filepath.Join(snapshot.Folder, f.Archive)
			member, err := filepath.Rel(filepath.Dir(f.Archive), f.Source)
			if err != nil {
				return "", warnings, err
			}
			tmp := filepath.Join(staging, ".extract-"+strconv.Itoa(i))
			out, err := extractMember(ctx, archive, member, tmp)
			if err != nil {
				return "", warnings, err
			}
			if err := os.Rename(out, dst); err != nil {
				return "", warnings, err
			}
			_ = os.RemoveAll(tmp)
		} else {
			if snapshot.Incoming {
				s.setStage(r, "Moving"+label, f.Size)
				if err := linkOrCopy(ctx, source, dst, f.Size, func(n int64) { r.done.Add(n) }); err != nil {
					return "", warnings, err
				}
			} else {
				s.setStage(r, "Copying"+label, f.Size)
				if err := copyFile(ctx, source, dst, func(n int64) { r.done.Add(n) }); err != nil {
					return "", warnings, err
				}
			}
		}
		s.setStage(r, "Checking video"+label, 0)
		if _, err := s.probe(ctx, dst); err != nil {
			return "", warnings, fmt.Errorf("%s: %w", filepath.Base(f.Source), err)
		}
		done = append(done, stagedFile{plan: f, file: dst})
	}

	s.setStage(r, "Writing metadata", 0)
	if plan.Kind == "movie" {
		w, err := s.writeMovieExtras(ctx, movie, done[0], staging, plan.Folder)
		warnings = append(warnings, w...)
		if err != nil {
			return "", warnings, err
		}
	} else {
		w, err := s.writeShowExtras(ctx, show, seasons, done, staging, &plan, idx)
		warnings = append(warnings, w...)
		if err != nil {
			return "", warnings, err
		}
	}

	// Past this point the job is committed.
	r.publishing.Store(true)
	if err := ctx.Err(); err != nil {
		return "", warnings, err
	}
	s.setStage(r, "Publishing", 0)
	target := filepath.Join(plan.Root, plan.Folder)
	var scan []string
	if plan.ExistsAs == "" {
		if err := publishDir(filepath.Join(staging, plan.Folder), target); err != nil {
			return "", warnings, err
		}
		scan = []string{target}
	} else {
		if err := publishEpisodes(done, staging, plan.Root, &scan); err != nil {
			return target, warnings, err
		}
	}

	if snapshot.Incoming {
		warnings = append(warnings, s.clearIncoming(ctx, &snapshot, &plan, done)...)
	}

	s.setStage(r, "Updating library", 0)
	var videos []string
	for _, f := range done {
		videos = append(videos, filepath.Join(plan.Root, f.plan.Target))
	}
	s.finishPublish(ctx, plan.Root, scan, videos)
	return target, warnings, nil
}

// publishEpisodes adds episodes to a show that already exists, each one
// complete: its sidecars appear before its video.
func publishEpisodes(done []stagedFile, staging, root string, scan *[]string) error {
	seen := map[string]bool{}
	for _, f := range done {
		rel := filepath.Dir(f.plan.Target)
		dir := filepath.Join(root, rel)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		names := append(append([]string{}, f.sidecars...), filepath.Base(f.plan.Target))
		if err := publishFiles(filepath.Join(staging, rel), dir, names); err != nil {
			return err
		}
		if !seen[dir] {
			seen[dir] = true
			*scan = append(*scan, dir)
		}
	}
	return nil
}

// finishPublish has the scanner pick the new files up, then refreshes the inbox.
func (s *Service) finishPublish(ctx context.Context, root string, scan, videos []string) {
	s.mu.RLock()
	libs := append([]config.Library(nil), s.libs...)
	scanPaths := s.scanPaths
	s.mu.RUnlock()
	for _, l := range libs {
		if filepath.Clean(l.Path) == filepath.Clean(root) && scanPaths != nil {
			scanPaths(l, scan)
		}
	}
	if s.indexed != nil {
		deadline := time.Now().Add(90 * time.Second)
		for time.Now().Before(deadline) && !s.indexed(ctx, videos) && ctx.Err() == nil {
			select {
			case <-time.After(500 * time.Millisecond):
			case <-ctx.Done():
			}
		}
	}
	if ctx.Err() != nil {
		return
	}
	// The job counts as done only once the inbox knows the title is in the
	// library; otherwise the page reloads it and still sees it as new.
	s.Refresh(ctx)
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		s.mu.RLock()
		busy := s.scanning || s.matching
		s.mu.RUnlock()
		if !busy {
			return
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
		}
	}
}

func stem(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

func (s *Service) saveArtwork(ctx context.Context, dir, name, path string, warnings *[]string) {
	if path == "" {
		*warnings = append(*warnings, "TMDb has no "+strings.TrimSuffix(name, ".jpg"))
		return
	}
	data, err := s.fetchImage(ctx, path)
	if err == nil {
		err = writeNew(filepath.Join(dir, name), data)
	}
	if err != nil && ctx.Err() == nil {
		*warnings = append(*warnings, "Could not save "+name+": "+err.Error())
	}
}

func (s *Service) writeMovieExtras(ctx context.Context, m tmdbMovie, f stagedFile, staging, folder string) ([]string, error) {
	var warnings []string
	nfo, err := s.movieNFO(ctx, m, filepath.Base(f.plan.Source), s.nfoCertCountries()...)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(staging, folder)
	if err := writeNew(filepath.Join(dir, stem(f.plan.Target)+".nfo"), nfo); err != nil {
		return nil, err
	}
	if images, err := s.images(ctx, "movie", m.ID, m.OriginalLang); err != nil {
		warnings = append(warnings, "Could not load artwork: "+err.Error())
	} else {
		s.saveArtwork(ctx, dir, "poster.jpg", pickImage(images.Posters, "en", "de", "", m.OriginalLang), &warnings)
		s.saveArtwork(ctx, dir, "fanart.jpg", pickImage(images.Backdrops, "", "en", "de", m.OriginalLang), &warnings)
		if !s.saveFanartLogo(ctx, dir, "movies", m.ID, m.OriginalLang, &warnings) {
			s.saveLogo(ctx, dir, images.Logos, m.OriginalLang, &warnings)
		}
	}
	s.saveActors(ctx, dir, m.Credits, &warnings)
	s.saveTrailer(ctx, dir, m.ID, &warnings)
	return warnings, ctx.Err()
}

func (s *Service) writeShowExtras(ctx context.Context, m tmdbShow, seasons map[int]map[int]tmdbEpisode, done []stagedFile, staging string, plan *Plan, idx *Index) ([]string, error) {
	var warnings []string
	showName := m.Name
	if plan.ExistsAs != "" {
		if have := idx.ShowByID(m.ID); have != nil {
			showName = have.Title
		}
	}
	for i := range done {
		f := &done[i]
		var docs []any
		for n := f.plan.Episode; n <= max(f.plan.EpisodeEnd, f.plan.Episode); n++ {
			ep, ok := seasons[f.plan.Season][n]
			if !ok {
				warnings = append(warnings, fmt.Sprintf("TMDb has no details for S%02dE%02d", f.plan.Season, n))
				ep = tmdbEpisode{Name: fmt.Sprintf("Episode %d", n)}
			}
			docs = append(docs, s.episodeDoc(ctx, showName, ep, f.plan.Season, n, s.episodeExternal(ctx, m.ID, f.plan.Season, n), filepath.Base(f.plan.Source)))
		}
		nfo, err := renderNFO(docs...)
		if err != nil {
			return warnings, err
		}
		name := stem(f.plan.Target) + ".nfo"
		if err := writeNew(filepath.Join(staging, filepath.Dir(f.plan.Target), name), nfo); err != nil {
			return warnings, err
		}
		f.sidecars = append(f.sidecars, name)
		// The preview image of a double episode is its first part's.
		if ep, ok := seasons[f.plan.Season][f.plan.Episode]; ok && ep.Still != "" {
			still := stem(f.plan.Target) + ".jpg"
			dir := filepath.Join(staging, filepath.Dir(f.plan.Target))
			s.saveArtwork(ctx, dir, still, ep.Still, &warnings)
			if _, err := os.Stat(filepath.Join(dir, still)); err == nil {
				f.sidecars = append(f.sidecars, still)
			}
		}
	}
	s.writeSeasonPosters(ctx, m.ID, m.OriginalLang, done, staging, plan, &warnings)
	if plan.ExistsAs != "" {
		return warnings, ctx.Err()
	}
	// A new show gets its own NFO and artwork; an existing one is left alone.
	dir := filepath.Join(staging, plan.Folder)
	nfo, err := s.showNFO(ctx, m, s.nfoCertCountries()...)
	if err != nil {
		return warnings, err
	}
	if err := writeNew(filepath.Join(dir, "tvshow.nfo"), nfo); err != nil {
		return warnings, err
	}
	if images, err := s.images(ctx, "tv", m.ID, m.OriginalLang); err != nil {
		warnings = append(warnings, "Could not load artwork: "+err.Error())
	} else {
		s.saveArtwork(ctx, dir, "poster.jpg", pickImage(images.Posters, "en", "de", "", m.OriginalLang), &warnings)
		s.saveArtwork(ctx, dir, "fanart.jpg", pickImage(images.Backdrops, "", "en", "de", m.OriginalLang), &warnings)
		if !s.saveFanartLogo(ctx, dir, "tv", m.External.TVDb, m.OriginalLang, &warnings) {
			s.saveLogo(ctx, dir, images.Logos, m.OriginalLang, &warnings)
		}
	}
	s.saveActors(ctx, dir, m.Credits, &warnings)
	s.saveTheme(ctx, dir, m.ID, &warnings)
	return warnings, ctx.Err()
}

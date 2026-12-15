package server

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"time"

	"popcorn/internal/organizer"
)

// Keep only the latest operation in memory. An immutable snapshot lets a
// returning administrator collect the result after the initiating tab closes.
type storageJob struct {
	FinishedAt string                         `json:"finishedAt,omitempty"`
	ID         string                         `json:"id"`
	Applying   bool                           `json:"applying"`
	Running    bool                           `json:"running"`
	Progress   *organizer.StorageProgress     `json:"progress,omitempty"`
	Report     *organizer.StudioHygieneReport `json:"report,omitempty"`
	Result     *organizer.StudioHygieneResult `json:"result,omitempty"`
	Error      string                         `json:"error,omitempty"`
}

type storageRequestKey struct{}

func logStorageRequest(log *slog.Logger, next http.Handler, w http.ResponseWriter, r *http.Request) {
	id := rand.Text()
	start := time.Now()
	logger := log.With("job", id, "path", r.URL.Path, "method", r.Method)
	logger.Info("Studio maintenance request received")
	out := &statusResponse{ResponseWriter: w, status: http.StatusOK}
	next.ServeHTTP(out, r.WithContext(context.WithValue(r.Context(), storageRequestKey{}, id)))
	if out.status >= 400 {
		logger.Warn("Studio maintenance request failed", "status", out.status, "elapsed", time.Since(start))
		return
	}
	logger.Info("Studio maintenance response", "status", out.status, "elapsed", time.Since(start))
}

func (a *App) startStorageJob(w http.ResponseWriter, r *http.Request, req *organizer.StudioHygieneApplyRequest) {
	prev := a.storageJob.Load()
	id, _ := r.Context().Value(storageRequestKey{}).(string)
	if id == "" {
		id = rand.Text()
	}
	background := r.URL.Query().Get("background") == "1"
	job := &storageJob{ID: id, Running: true, Applying: req != nil}
	if prev != nil && prev.Running || a.organizer.StorageProgress() != nil {
		http.Error(w, organizer.ErrStorageBusy.Error(), http.StatusConflict)
		return
	}
	var reviewed *organizer.StudioHygieneReport
	if req != nil && background {
		if prev == nil || prev.Report == nil || prev.Report.Fingerprint != req.Fingerprint {
			http.Error(w, "Inspection expired. Inspect storage again before cleanup.", http.StatusConflict)
			return
		}
		reviewed = prev.Report
	}
	if !a.storageJob.CompareAndSwap(prev, job) {
		http.Error(w, organizer.ErrStorageBusy.Error(), http.StatusConflict)
		return
	}
	log := a.log.With("job", id)
	if req == nil {
		log.Info("storage inspection accepted")
	} else {
		log.Info("storage cleanup accepted", "releaseNFOs", req.RemoveSceneNFOs, "artwork", req.RemoveArtworkClutter, "actors", req.ConsolidateActors)
	}
	if background {
		go a.runStorageJob(log, *job, req, reviewed)
		writeJSON(w, http.StatusAccepted, job)
		return
	}
	final := a.runStorageJob(log, *job, req, nil)
	if final.Error != "" {
		http.Error(w, final.Error, http.StatusInternalServerError)
		return
	}
	if req == nil {
		writeJSON(w, http.StatusOK, final.Report)
	} else {
		writeJSON(w, http.StatusOK, final.Result)
	}
}

func (a *App) runStorageJob(log *slog.Logger, job storageJob, req *organizer.StudioHygieneApplyRequest, reviewed *organizer.StudioHygieneReport) storageJob {
	start := time.Now()
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Minute)
	defer cancel()
	stop := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if p := a.organizer.StorageProgress(); p != nil {
					log.Info("storage progress", "stage", p.Stage, "done", p.Done, "total", p.Total, "current", p.Current, "elapsed", time.Since(start))
				}
			}
		}
	}()
	var err error
	if req == nil {
		var report organizer.StudioHygieneReport
		report, err = a.organizer.StudioHygieneScan(ctx)
		if err == nil {
			job.Report = &report
		}
		log = log.With("nfos", report.ScannedNFOs, "candidates", len(report.Items))
	} else {
		var result organizer.StudioHygieneResult
		result, err = a.organizer.ApplyReviewedStorage(ctx, *req, reviewed)
		job.Result = &result
		log = log.With("releaseNFOsRemoved", result.SceneNFOsRemoved, "artworkRemoved", result.ClutterRemoved, "portraitsConsolidated", result.ActorsConsolidated, "actorDirsRemoved", result.ActorDirsRemoved, "errors", len(result.Errors), "backup", result.BackupPath)
	}
	close(stop)
	<-stopped
	job.Running = false
	job.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	log = log.With("elapsed", time.Since(start))
	if err != nil {
		job.Error = err.Error()
		log.Error("storage job failed", "error", err)
	} else if job.Result != nil && len(job.Result.Errors) > 0 {
		log.Warn("storage job finished with errors")
	} else {
		log.Info("storage job finished")
	}
	a.storageJob.Store(&job)
	return job
}

func (a *App) studioStorageProgress(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	job := a.storageJob.Load()
	if job == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	snapshot := *job
	if snapshot.Running {
		snapshot.Progress = a.organizer.StorageProgress()
	}
	if r.URL.Query().Get("active") == "1" && !snapshot.Running {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

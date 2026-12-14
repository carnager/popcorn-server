package organizer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
)

type ExportReview struct {
	Disk        string `json:"disk"`
	Saved       string `json:"saved"`
	Fingerprint string `json:"fingerprint"`
	Revision    int64  `json:"revision"`
}

// ReviewExport is an explicit inspection of the conflicting file. Bind both
// decisions to the exact disk content and database revision that were shown.
func (s *Service) ReviewExport(ctx context.Context, id string) (ExportReview, error) {
	var review ExportReview
	d, saved, err := s.savedDetail(ctx, id)
	if err != nil {
		return review, err
	}
	if d.ExportState != "conflict" {
		return review, ErrStaleMetadata
	}
	t, _, err := s.resolveDocument(ctx, id)
	if err != nil {
		return review, err
	}
	if t.dir != filepath.Dir(d.NFOPath) || t.lib.ID != d.Title.LibraryID {
		return review, ErrStaleMetadata
	}
	if _, err = os.Stat(t.item.Path); err != nil {
		return review, err
	}
	data, err := os.ReadFile(d.NFOPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return review, err
	}
	sum := sha256.Sum256(data)
	return ExportReview{Disk: string(data), Saved: saved, Revision: d.Revision, Fingerprint: hex.EncodeToString(sum[:])}, nil
}

func (s *Service) ResolveExport(ctx context.Context, id string, revision int64, fingerprint, choice string) (StudioTitleDetail, error) {
	review, err := s.ReviewExport(ctx, id)
	if err != nil {
		return StudioTitleDetail{}, err
	}
	if review.Revision != revision || review.Fingerprint != fingerprint {
		return StudioTitleDetail{}, ErrStaleMetadata
	}
	t, _, err := s.resolveDocument(ctx, id)
	if err != nil {
		return StudioTitleDetail{}, err
	}
	d, _, err := s.savedDetail(ctx, id)
	if err != nil {
		return d, err
	}
	if d.Revision != revision || d.ExportState != "conflict" {
		return d, ErrStaleMetadata
	}
	selected := review.Saved
	switch choice {
	case "disk":
		var doc rawStudioNFO
		if xml.Unmarshal([]byte(review.Disk), &doc) != nil || !(t.Kind == "episode" && doc.XMLName.Local == "episodedetails" || t.Kind == "movie" && doc.XMLName.Local == "movie" || t.Kind == "tv" && doc.XMLName.Local == "tvshow") {
			return d, errors.New("cannot import this NFO")
		}
		selected = review.Disk
	case "saved":
	default:
		return d, errors.New("choose disk or saved")
	}
	return s.commitDocument(ctx, t, d, selected, &review.Disk, true)
}

package organizer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	_ "golang.org/x/image/webp"
)

const MaxArtworkBytes = 16 << 20

func (s *Service) StudioUploadArtwork(ctx context.Context, id, kind string, season int, data []byte) (StudioAssetStatus, error) {
	var empty StudioAssetStatus
	if len(data) > MaxArtworkBytes {
		return empty, errors.New("image exceeds 16 MiB")
	}
	ext, ok := sniffImageExt(data)
	if !ok {
		return empty, errors.New("choose a JPEG, PNG or WebP image")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 16384 || cfg.Height > 16384 || cfg.Width*cfg.Height > 24000000 {
		return empty, errors.New("invalid image or larger than 24 megapixels")
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return empty, errors.New("could not decode the image")
	}
	t, _, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return empty, err
	}
	if _, err = os.Stat(t.item.Path); err != nil {
		return empty, fmt.Errorf("media unavailable: %w", err)
	}
	return s.saveStudioArtwork(ctx, t, kind, season, data, ext)
}

// Update only the inventory. Artwork changes must preserve saved XML, revision
// history and pending exports even when the file on disk is out of date.
func (s *Service) recordArtwork(ctx context.Context, t *upkeepTitle, kind string, season int, st StudioAssetStatus, dir string, bases []string) error {
	for attempt := 0; attempt < 3; attempt++ {
		var raw []byte
		err := s.db.QueryRowContext(ctx, "SELECT detail FROM studio_metadata WHERE title_id=?", t.ID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var d StudioTitleDetail
		if err = json.Unmarshal(raw, &d); err != nil {
			return err
		}
		if d.Title.Dir != t.dir || d.Title.LibraryID != t.lib.ID {
			return ErrStaleMetadata
		}
		if kind != "season" {
			if d.Assets == nil {
				d.Assets = make(map[string]StudioAssetStatus)
			}
			d.Assets[kind] = st
		}
		switch kind {
		case "poster":
			d.Title.HasPoster = true
			d.Title.PosterV = st.MTime
			d.Missing.Poster = 0
			d.Unavail.Poster = 0
		case "fanart":
			d.Title.HasFanart = true
			d.Title.BackdropV = st.MTime
			d.Missing.Fanart = 0
			d.Unavail.Fanart = 0
		case "logo":
			d.Title.HasLogo = true
			d.Missing.Logo = 0
			d.Unavail.Logo = 0
		case "season":
			for i := range d.Seasons {
				row := &d.Seasons[i]
				if row.Number != season {
					continue
				}
				if !row.HasPoster {
					if d.Missing.Seasons > 0 {
						d.Missing.Seasons--
					} else if d.Unavail.Seasons > 0 {
						d.Unavail.Seasons--
					}
				}
				row.HasPoster = true
				row.PosterV = st.MTime
			}
			d.Title.MissingSeasons = d.Missing.Seasons
		}
		d.Title.Missing, d.Title.Unavailable = d.Missing, d.Unavail
		if dir == t.dir {
			d.Files = slices.DeleteFunc(d.Files, func(f StudioFile) bool {
				ext := filepath.Ext(f.Name)
				return f.RelPath == f.Name && slices.Contains(imageExts, ext) && slices.Contains(bases, strings.TrimSuffix(f.Name, ext))
			})
			d.Files = append(d.Files, StudioFile{Name: st.File, RelPath: st.File, Kind: "image", Size: st.Size, MTime: st.MTime})
		}
		detail, err := json.Marshal(d)
		if err != nil {
			return err
		}
		summary, err := json.Marshal(d.Title)
		if err != nil {
			return err
		}
		result, err := s.db.ExecContext(ctx, "UPDATE studio_metadata SET detail=?,summary=? WHERE title_id=? AND detail=?", detail, summary, t.ID, raw)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n == 1 {
			return err
		}
	}
	return ErrStaleMetadata
}

func currentArtwork(t *upkeepTitle, kind string, season int) StudioAssetStatus {
	switch kind {
	case "poster":
		if t.Kind == "movie" && t.flat {
			st := stem(t.item.Path)
			return statImageBase(t.dir, st+"-poster", st)
		} else if t.Kind == "movie" {
			st := stem(t.item.Path)
			return statImageBase(t.dir, "poster", "folder", "cover", st+"-poster", st)
		} else {
			return statImageBase(t.dir, "poster", "folder", "cover")
		}
	case "fanart":
		if t.Kind == "movie" && t.flat {
			return statImageBase(t.dir, stem(t.item.Path)+"-fanart")
		} else if t.Kind == "movie" {
			return statImageBase(t.dir, "fanart", "backdrop", stem(t.item.Path)+"-fanart")
		} else {
			return statImageBase(t.dir, "fanart", "backdrop")
		}
	case "logo":
		return statImageBase(t.dir, "clearlogo", "clearlogoart", "logo", "clearart")
	case "season":
		return seasonPosterStatus(t.dir, t.seasonOf[season], season)
	default:
		return StudioAssetStatus{}
	}
}

// The media scanner may still know the previous filename after a format
// change. Serve the selected slot directly until the next scan catches up.
func (s *Service) StudioArtworkPath(ctx context.Context, id, kind string) (string, error) {
	if kind == "season" {
		return "", os.ErrNotExist
	}
	t, _, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return "", err
	}
	st := currentArtwork(t, kind, 0)
	if !st.Present {
		return "", os.ErrNotExist
	}
	return filepath.Join(t.dir, st.File), nil
}

package media

import (
	"context"
	"path/filepath"
	"strings"
)

// SQLite's binary path ordering makes all descendants a contiguous range.
// Filenames containing LIKE wildcards must stay literal, especially on delete.
func descendantRange(path string) (string, string) {
	base := strings.TrimSuffix(filepath.Clean(path), string(filepath.Separator))
	return base + string(filepath.Separator), base + string(filepath.Separator+1)
}

// ScopedSnapshot loads only the paths a notification can affect. Sidecars
// trigger discovery in their parent, including nested season directories.
func (s *Store) ScopedSnapshot(ctx context.Context, library string, paths []string) (map[string]Item, error) {
	roots := map[string]bool{}
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		if isMetadataOrArtwork(abs) {
			abs = filepath.Dir(abs)
		}
		roots[abs] = true
	}
	if len(roots) > 128 {
		return s.LibrarySnapshot(ctx, library)
	}
	out := map[string]Item{}
	for root := range roots {
		start, end := descendantRange(root)
		rows, err := s.db.QueryContext(ctx, itemSelectWithStreamState+` FROM media_items WHERE library_id=? AND (path=? OR (path>=? AND path<?))`, library, root, start, end)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			item, err := scanItem(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			out[item.Path] = item
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

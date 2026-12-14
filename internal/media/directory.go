package media

import (
	"os"
	"path/filepath"
	"sync"

	"popcorn/internal/inventory"
)

// directoryIndex lives for one scan. Loading names once eliminates repeated
// negative stats for absent poster, backdrop, season and NFO candidates.
type directoryIndex struct {
	dirs  sync.Map
	hints map[string]inventory.Directory
}

func (idx *directoryIndex) exists(path string) bool {
	if idx != nil {
		dir := filepath.Dir(path)
		load, ok := idx.dirs.Load(dir)
		if !ok {
			load, _ = idx.dirs.LoadOrStore(dir, sync.OnceValue(func() map[string]bool {
				names := map[string]bool{}
				if hint, ok := idx.hints[dir]; ok {
					if st, err := os.Stat(dir); err == nil && st.IsDir() && st.ModTime().UnixNano() == hint.Modified {
						for _, name := range hint.Names {
							names[name] = true
						}
						return names
					}
				}
				entries, err := os.ReadDir(dir)
				if err != nil {
					return nil
				}
				for _, entry := range entries {
					if isMetadataOrArtwork(entry.Name()) {
						names[entry.Name()] = true
					}
				}
				return names
			}))
		}
		if names := load.(func() map[string]bool)(); names != nil && !names[filepath.Base(path)] {
			return false
		}
	}
	_, err := os.Stat(path)
	return err == nil
}

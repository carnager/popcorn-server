// Package inventory describes optional read-only hints from popcorn-watch.
package inventory

import (
	"os"
	"path/filepath"
	"strings"
)

// Directory contains sidecar names, never file contents or deletion requests.
type Directory struct {
	Modified int64    `json:"modified"`
	Names    []string `json:"names"`
}

// Read only returns a complete, stable snapshot of one directory.
func Read(path string) (Directory, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return Directory{}, err
	}
	if !before.IsDir() {
		return Directory{}, os.ErrInvalid
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return Directory{}, err
	}
	out := Directory{Modified: before.ModTime().UnixNano()}
	for _, e := range entries {
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".nfo", ".png", ".jpg", ".jpeg", ".webp":
			out.Names = append(out.Names, e.Name())
		}
	}
	after, err := os.Lstat(path)
	if err != nil {
		return Directory{}, err
	}
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		return Directory{}, os.ErrInvalid
	}
	return out, nil
}

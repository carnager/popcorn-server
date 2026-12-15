//go:build !linux

package organizer

import "os"

// Platforms without Linux O_NOATIME use the filesystem access-time policy.
func openSource(path string) (*os.File, error) { return os.Open(path) }

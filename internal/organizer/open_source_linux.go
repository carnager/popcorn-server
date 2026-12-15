package organizer

import (
	"errors"
	"os"
	"syscall"
)

// Avoid changing the original access time when permissions allow it.
func openSource(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOATIME, 0)
	if err != nil && errors.Is(err, syscall.EPERM) {
		return os.Open(path)
	}
	return f, err
}

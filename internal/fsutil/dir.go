package fsutil

import (
	"fmt"
	"os"
	"strings"
)

// CheckWritableDir proves a directory can be created and written to before a
// long job starts. An empty value is accepted: callers treat it as "use the
// default location", which they own.
//
// MkdirAll succeeds on an existing directory even when this user cannot write to
// it, so the only honest check is to actually create a file.
func CheckWritableDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot use that folder: %w", err)
	}
	f, err := os.CreateTemp(dir, ".stemscribe-write-test-*")
	if err != nil {
		return fmt.Errorf("that folder is not writable: %w", err)
	}
	name := f.Name()
	if closeErr := f.Close(); closeErr != nil {
		_ = os.Remove(name)
		return fmt.Errorf("that folder is not writable: %w", closeErr)
	}
	if rmErr := os.Remove(name); rmErr != nil {
		return fmt.Errorf("that folder is not writable: %w", rmErr)
	}
	return nil
}

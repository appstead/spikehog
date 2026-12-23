// Package atomicfile replaces files whole and durably, for state that must survive a power cut on an SD card.
package atomicfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Write replaces path with data at once, so a reader never sees half a file, and syncs the file and its
// directory, so a power cut leaves the old file or the new one. The directory must exist.
func Write(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()

		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()

		return fmt.Errorf("chmod %s: %w", path, err)
	}
	// without it a power cut can leave the renamed file empty on filesystems that reorder metadata
	if err := tmp.Sync(); err != nil {
		tmp.Close()

		return fmt.Errorf("sync %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}

	return syncDir(filepath.Dir(path))
}

// syncDir makes a rename in dir durable. Some NAS and FUSE filesystems cannot fsync a directory; there the
// rename is as durable as the filesystem allows, and failing every write would only break the caller.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open %s: %w", dir, err)
	}
	defer d.Close()

	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) {
		return fmt.Errorf("sync %s: %w", dir, err)
	}

	return nil
}

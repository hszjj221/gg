// Package atomicfile replaces a destination with a complete sibling file.
package atomicfile

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Options controls the published file's permissions and whether its contents
// are synced before publication. Sync does not fsync the parent directory.
type Options struct {
	Mode fs.FileMode
	Sync bool
}

// WriteFile replaces path with data.
func WriteFile(path string, data []byte, opts Options) error {
	return Replace(context.Background(), path, opts, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// Replace writes a sibling temp file, then renames it over path. The parent
// directory must exist. Callers own any locks needed for a read-modify-write
// transaction. A failed write or a context canceled before commit leaves the
// destination untouched.
func Replace(ctx context.Context, path string, opts Options, write func(io.Writer) error) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".gg-atomic-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() {
		_ = file.Close()
		_ = os.Remove(file.Name())
	}()

	if err := write(file); err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := file.Chmod(opts.Mode); err != nil {
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if opts.Sync {
		if err := file.Sync(); err != nil {
			return fmt.Errorf("sync temp file: %w", err)
		}
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}

// Package securefile reads and writes JSON files that hold secrets: written
// atomically with mode 0600 inside a 0700 directory, and refused on read if
// group or others can read them.
//
// Module: leaf. Depends on nothing else in this repository.
// API: ReadJSON, WriteJSON, Remove, ErrNotExist.
package securefile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// ErrNotExist is wrapped when the file is absent.
var ErrNotExist = fs.ErrNotExist

// ReadJSON decodes the file at path into v. Errors never quote file content.
func ReadJSON(path string, v any) error {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s: %w", path, ErrNotExist)
		}
		return err
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s has mode %v; it must be 0600 (chmod 600 it)", path, info.Mode().Perm())
	}
	raw, err := os.ReadFile(path) //nolint:gosec // the caller chooses the secrets file; mode checked above
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%s is not valid JSON", path) // do not wrap: may quote content
	}
	return nil
}

// WriteJSON encodes v and replaces the file at path atomically, mode 0600.
func WriteJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp") // created 0600
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op after a successful rename

	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// Remove deletes the file at path; a missing file is not an error.
func Remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

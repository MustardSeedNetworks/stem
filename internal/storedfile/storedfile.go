// SPDX-License-Identifier: BUSL-1.1

// Package storedfile reads and writes the JSON files Stem keeps in its data directory.
// Each has the number of its format, and belongs to the service's account. One that a
// later version of Stem wrote, or that is damaged, is refused and stays as it is: no
// save goes over it, except [Replace], which a person has to ask for.
package storedfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/MustardSeedNetworks/roots/pkg/fileformat"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// Kind is one kind of file.
type Kind struct {
	Format   fileformat.Format
	MaxBytes int64
}

// First is a kind of file in its first format.
func First(maxBytes int64) Kind {
	return Kind{Format: fileformat.Format{Product: "Stem", Number: 1}, MaxBytes: maxBytes}
}

// Refused reports whether err is about a file that is there and cannot be used.
func Refused(err error) bool {
	return errors.Is(err, fileformat.ErrNewer) || errors.Is(err, fileformat.ErrUnreadable)
}

// Checked is what a file holds when not every value of its type can be used. A file that
// fails the check is refused like a damaged one.
type Checked interface {
	Check() error
}

// Read reads the file at path. A missing one is [fs.ErrNotExist], and one that is refused
// is [fileformat.ErrNewer] or [fileformat.ErrUnreadable].
func Read[T any](kind Kind, path string, trust securedir.Options) (T, error) {
	var v, none T
	path, err := canonical(path, trust)
	if err != nil {
		return none, err
	}
	file, err := securedir.OpenFile(path, os.O_RDONLY, trust)
	if err != nil {
		return none, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, kind.MaxBytes+1))
	if err != nil {
		return none, fmt.Errorf("read %s: %w", path, err)
	}
	if int64(len(data)) > kind.MaxBytes {
		return none, fmt.Errorf("%s: %w: it is larger than %d bytes", path, fileformat.ErrUnreadable, kind.MaxBytes)
	}
	if err = kind.Format.Decode(data, &v); err != nil {
		return none, fmt.Errorf("%s: %w", path, err)
	}
	if checked, ok := any(v).(Checked); ok {
		if err = checked.Check(); err != nil {
			return none, fmt.Errorf("%s: %w: %w", path, fileformat.ErrUnreadable, err)
		}
	}
	return v, nil
}

// Write writes v to the file at path, unless [Read] would refuse the one that is there.
func Write[T any](kind Kind, path string, v T, trust securedir.Options) error {
	if _, err := Read[T](kind, path, trust); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return write(kind, path, v, trust)
}

// Replace is [Write] for a person who enters all that the file holds. A file that is
// refused is kept beside the new one, under another name.
func Replace[T any](kind Kind, path string, v T, trust securedir.Options) error {
	_, err := Read[T](kind, path, trust)
	switch {
	case Refused(err):
		if err = setAside(path, trust, err); err != nil {
			return err
		}
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return write(kind, path, v, trust)
}

// Encode is the file that holds v, for what writes it by a way of its own.
func Encode(kind Kind, v any) ([]byte, error) {
	data, err := kind.Format.Encode(v)
	if err != nil {
		return nil, err
	}
	var compact bytes.Buffer
	if err = json.Compact(&compact, data); err != nil {
		return nil, err
	}
	if int64(compact.Len()) > kind.MaxBytes {
		return nil, fmt.Errorf("the file would be larger than %d bytes", kind.MaxBytes)
	}
	return compact.Bytes(), nil
}

func write(kind Kind, path string, v any, trust securedir.Options) error {
	data, err := Encode(kind, v)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if path, err = canonical(path, trust); err != nil {
		return err
	}
	return securedir.WriteFile(path, data, trust)
}

func setAside(path string, trust securedir.Options, why error) error {
	path, err := canonical(path, trust)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	kept, err := fileformat.SetAside(root, filepath.Base(path))
	if err != nil {
		return fmt.Errorf("keep %s beside the new one: %w", path, err)
	}
	logging.Warn("a file that Stem cannot read was replaced and kept under another name",
		"event", "storedfile.set_aside", "path", path, "kept", kept, "error", why)
	return nil
}

// canonical resolves the links that root owns on the way to path (/var on macOS):
// securedir follows none.
func canonical(path string, trust securedir.Options) (string, error) {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	if dir, err = securedir.Canonical(dir, trust); err != nil {
		return "", fmt.Errorf("open the directory of %s: %w", path, err)
	}
	return filepath.Join(dir, filepath.Base(path)), nil
}

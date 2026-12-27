// SPDX-License-Identifier: BUSL-1.1

// Package storedfile reads and writes the JSON files Stem keeps in its data directory.
// Each has the number of its format, and belongs to the service's account. One that a
// later version of Stem wrote, or that is damaged, is refused and stays as it is: no
// save goes over it, except [Replace], which a person has to ask for.
//
// It is [fileformat.Private] with Stem's own checks, and with compact files.
package storedfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/MustardSeedNetworks/roots/pkg/fileformat"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// maxKeptBytes bounds the copy of a refused file, which may be larger than its kind. A
// refused file above it is replaced without a copy, and the log says so (not_kept).
const maxKeptBytes = 64 << 20

// Kind is one kind of file.
type Kind struct {
	Format   fileformat.Format
	MaxBytes int64
	// Secret keeps out of the errors what a damaged file holds.
	Secret bool
}

// First is a kind of file in its first format.
func First(maxBytes int64) Kind {
	return Kind{Format: fileformat.Format{Product: "Stem", Number: 1}, MaxBytes: maxBytes}
}

// FirstSecret is [First] for a file with a secret in it.
func FirstSecret(maxBytes int64) Kind {
	kind := First(maxBytes)
	kind.Secret = true
	return kind
}

// Later reports a file that a later version of Stem wrote.
func Later(err error) bool { return errors.Is(err, fileformat.ErrNewer) }

// Damaged reports a file whose content cannot be used.
func Damaged(err error) bool {
	_, notRead := errors.AsType[*fs.PathError](err)
	return errors.Is(err, fileformat.ErrUnreadable) && !notRead && !Denied(err)
}

// Refused reports a file whose content this version cannot use, for either reason.
func Refused(err error) bool { return Later(err) || Damaged(err) }

// Denied reports a file that Stem's account may not read, or that others could have
// changed. It says nothing of the content.
func Denied(err error) bool {
	return errors.Is(err, fileformat.ErrUnreadable) &&
		(errors.Is(err, fs.ErrPermission) || errors.Is(err, securedir.ErrUntrustedOwner) ||
			errors.Is(err, securedir.ErrUnsafeAccess) || errors.Is(err, securedir.ErrReparsePoint))
}

// Checked is what a file holds when not every value of its type can be used. A file that
// fails the check is refused like a damaged one.
type Checked interface {
	Check() error
}

// Read reads the file at path. A missing one is [fs.ErrNotExist]; for the others see
// [Later], [Damaged] and [Denied].
func Read[T any](kind Kind, path string, trust securedir.Options) (T, error) {
	var v, none T
	path, err := canonical(path, trust)
	if err != nil {
		return none, err
	}
	file := fileformat.Private{Format: kind.Format, Path: path, Trust: trust, Limit: kind.MaxBytes}
	if err = file.Read(&v); err == nil {
		err = check(path, &v)
	}
	if err != nil {
		return none, kind.quiet(path, err)
	}
	return v, nil
}

// Decode is [Read] for the content of a file that was read by a way of its own.
func Decode[T any](kind Kind, name string, data []byte) (T, error) {
	var v, none T
	if int64(len(data)) > kind.MaxBytes {
		return none, fmt.Errorf("%s: %w: larger than %d bytes", name, fileformat.ErrUnreadable, kind.MaxBytes)
	}
	err := kind.Format.Decode(data, &v)
	if err != nil {
		err = fmt.Errorf("%s: %w", name, err)
	} else {
		err = check(name, &v)
	}
	if err != nil {
		return none, kind.quiet(name, err)
	}
	return v, nil
}

func check(name string, v any) error {
	checked, ok := v.(Checked)
	if !ok {
		return nil
	}
	if err := checked.Check(); err != nil {
		return fmt.Errorf("%s: %w: %w", name, fileformat.ErrUnreadable, err)
	}
	return nil
}

// quiet is err, without what a damaged file with a secret in it holds.
func (k Kind) quiet(name string, err error) error {
	if k.Secret && Damaged(err) {
		return fmt.Errorf("%s: %w", name, fileformat.ErrUnreadable)
	}
	return err
}

// Write writes v to the file at path, unless [Read] would refuse the one that is there.
func Write[T any](kind Kind, path string, v T, trust securedir.Options) error {
	if _, err := Read[T](kind, path, trust); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return save(kind, path, v, trust, func(path string, data []byte) error {
		return securedir.WriteFile(path, data, trust)
	})
}

// Replace is [Write] for a person who enters all that the file holds. A file that is
// refused is kept beside the new one, under another name. Until the new one is there, the
// refused one stays in its place.
func Replace[T any](kind Kind, path string, v T, trust securedir.Options) error {
	_, err := Read[T](kind, path, trust)
	if !Refused(err) {
		return Write(kind, path, v, trust)
	}
	why := "damaged"
	if Later(err) {
		why = "written by a later version"
	}
	return save(kind, path, v, trust, func(path string, data []byte) error {
		kept, replaceErr := fileformat.ReplacePrivate(path, data, max(kind.MaxBytes, maxKeptBytes), trust)
		if kept.Path != "" || kept.Err != nil {
			logging.Warn("a file that Stem cannot use was replaced", "event", "storedfile.replaced",
				"path", path, "why", why, "kept", kept.Path, "not_kept", kept.Err)
		}
		return replaceErr
	})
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

func save(
	kind Kind, path string, v any, trust securedir.Options, write func(path string, data []byte) error,
) error {
	data, err := Encode(kind, v)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if path, err = canonical(path, trust); err != nil {
		return err
	}
	return write(path, data)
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

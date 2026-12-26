// SPDX-License-Identifier: BUSL-1.1

package storedfile_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/fileformat"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/storedfile"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
)

type content struct {
	Name string `json:"name"`
}

func newFile(t *testing.T) (string, securedir.Options) {
	t.Helper()
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(t.TempDir(), "file.json"), trust
}

func TestWhatIsWrittenIsRead(t *testing.T) {
	path, trust := newFile(t)
	kind := storedfile.First(100)
	if _, err := storedfile.Read[content](kind, path, trust); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
	for _, name := range []string{"first", "second"} {
		if err := storedfile.Write(kind, path, content{Name: name}, trust); err != nil {
			t.Fatal(err)
		}
		if got, err := storedfile.Read[content](kind, path, trust); err != nil || got.Name != name {
			t.Errorf("%+v, %v; want %s", got, err, name)
		}
	}
	storedfiletest.Unchanged(t, path, []byte(`{"format":1,"name":"second"}`))
	if err := storedfile.Write(kind, path, content{Name: strings.Repeat("x", 100)}, trust); err == nil {
		t.Error("a file too large to be read again was written")
	}
	storedfiletest.Unchanged(t, path, []byte(`{"format":1,"name":"second"}`))
}

func TestARefusedFileIsOnlyReplacedOnRequest(t *testing.T) {
	kind := storedfile.First(100)
	files := storedfiletest.Refused(t, []byte(`{"format":1,"name":"kept"}`))
	files["too large"] = []byte(`{"format":1,"name":"` + strings.Repeat("x", 100) + `"}`)
	for name, refused := range files {
		t.Run(name, func(t *testing.T) {
			path, trust := newFile(t)
			storedfiletest.Put(t, path, refused)
			want := fileformat.ErrUnreadable
			if name == "a later version" {
				want = fileformat.ErrNewer
			}
			if _, err := storedfile.Read[content](
				kind,
				path,
				trust,
			); !errors.Is(err, want) ||
				!storedfile.Refused(err) {
				t.Errorf("read: %v, want %v", err, want)
			}
			if err := storedfile.Write(kind, path, content{Name: "new"}, trust); !errors.Is(err, want) {
				t.Errorf("write: %v, want %v", err, want)
			}
			storedfiletest.Unchanged(t, path, refused)
			if err := storedfile.Replace(kind, path, content{Name: "new"}, trust); err != nil {
				t.Fatal(err)
			}
			storedfiletest.SetAside(t, path, refused)
			if got, err := storedfile.Read[content](kind, path, trust); err != nil || got.Name != "new" {
				t.Errorf("replaced: %+v, %v", got, err)
			}
		})
	}
}

// A file that others may write is not Stem's word, and it is not moved out of the way.
func TestAFileOthersCanWriteIsNeitherReadNorReplaced(t *testing.T) {
	path, trust := newFile(t)
	kind := storedfile.First(100)
	storedfiletest.Put(t, path, []byte(`{"format":1,"name":"theirs"}`))
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o666 {
		t.Skip("this system has no such mode")
	}
	if _, err := storedfile.Read[content](kind, path, trust); err == nil || storedfile.Refused(err) {
		t.Errorf("read: %v", err)
	}
	if err := storedfile.Replace(kind, path, content{Name: "new"}, trust); err == nil {
		t.Error("it was replaced")
	}
	storedfiletest.Unchanged(t, path, []byte(`{"format":1,"name":"theirs"}`))
}

type pointerChecked struct {
	Name string `json:"name"`
}

func (p *pointerChecked) Check() error { return errors.New("never good, says " + p.Name) }

// A check on the pointer counts like one on the value.
func TestACheckOnThePointerCounts(t *testing.T) {
	path, trust := newFile(t)
	storedfiletest.Put(t, path, []byte(`{"format":1,"name":"PRIVATE"}`))
	if _, err := storedfile.Read[pointerChecked](storedfile.First(1<<10), path, trust); !storedfile.Damaged(err) {
		t.Errorf("read = %v, want it refused", err)
	}
	_, err := storedfile.Read[pointerChecked](storedfile.FirstSecret(1<<10), path, trust)
	if !storedfile.Damaged(err) || strings.Contains(err.Error(), "PRIVATE") {
		t.Errorf("read of a secret = %v, want it refused without its content", err)
	}
}

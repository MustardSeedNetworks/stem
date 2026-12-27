// SPDX-License-Identifier: BUSL-1.1

package pairing_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
)

const address = "192.0.2.10:3842"

func newStore(t *testing.T) (*pairing.Store, string) {
	t.Helper()
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return pairing.NewStore(dir, trust), dir
}

func pair(t *testing.T, s *pairing.Store) (*pairing.Pairing, pairing.Code) {
	t.Helper()
	made, code, err := s.Create(address, 0)
	if err != nil {
		t.Fatal(err)
	}
	return made, code
}

func TestTheCodeCarriesThePairingToTheTestMaster(t *testing.T) {
	reflector, _ := newStore(t)
	made, code := pair(t, reflector)
	encoded, err := code.Encode()
	if err != nil {
		t.Fatal(err)
	}
	// A copy out of a terminal or a message can wrap.
	pasted, err := pairing.Decode("  " + encoded[:40] + "\n " + encoded[40:] + "\n")
	if err != nil {
		t.Fatal(err)
	}
	master, _ := newStore(t)
	if err = master.SaveDevice("oslo", pasted); err != nil {
		t.Fatal(err)
	}
	saved, err := master.Device("oslo")
	if err != nil {
		t.Fatal(err)
	}
	kept := saved.At("192.0.2.10")
	if kept.Address != address || kept.Fingerprint != made.Fingerprint {
		t.Errorf("the test master kept %s %s, want %s %s", kept.Address, kept.Fingerprint, address, made.Fingerprint)
	}
	loaded, err := reflector.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Matches(kept.Secret) || loaded.Fingerprint != made.Fingerprint {
		t.Error("the reflector does not recognize the code it gave out after a restart")
	}
}

func TestReplacingThePairingEndsTheOldCode(t *testing.T) {
	s, _ := newStore(t)
	first, old := pair(t, s)
	second, code := pair(t, s)
	if second.Matches(old.Secret) || !second.Matches(code.Secret) {
		t.Error("the old secret still works, or the new one does not")
	}
	if first.Fingerprint == second.Fingerprint {
		t.Error("the certificate was kept: a test master with the old code would not notice")
	}
}

func TestARefusedPairingIsReplacedByANewCode(t *testing.T) {
	source, sourceDir := newStore(t)
	pair(t, source)
	files := storedfiletest.RefusedAt(t, filepath.Join(sourceDir, filepath.FromSlash(pairing.File)))
	files["no certificate"] = []byte(
		`{"format":1,"certificate":"","key":"","secretHash":"","created":"2026-12-01T00:00:00Z"}`,
	)
	for name, content := range files {
		t.Run(name, func(t *testing.T) {
			s, dir := newStore(t)
			pair(t, s)
			file := filepath.Join(dir, filepath.FromSlash(pairing.File))
			storedfiletest.Put(t, file, content)
			if _, err := s.Load(); !storedfile.Refused(err) || strings.Contains(err.Error(), "PRIVATE") {
				t.Errorf("Load = %v, want it refused", err)
			}
			storedfiletest.Unchanged(t, file, content)
			made, _ := pair(t, s)
			storedfiletest.SetAside(t, file, content)
			if loaded, err := s.Load(); err != nil || loaded.Fingerprint != made.Fingerprint {
				t.Errorf("after a new code: %v", err)
			}
		})
	}
}

func TestRemovingAPairingLeavesNone(t *testing.T) {
	s, dir := newStore(t)
	for _, tc := range []struct {
		name   string
		save   func() error
		remove func() error
		load   func() error
	}{
		{
			"reflector", func() error { _, _, err := s.Create(address, 0); return err }, s.Remove,
			func() error { _, err := s.Load(); return err },
		},
		{
			"test master", func() error { _, code := pair(t, s); return s.SaveDevice("oslo", code) },
			func() error { return s.ForgetDevice("oslo") },
			func() error { _, err := s.Device("oslo"); return err },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := errors.Join(tc.save(), tc.load(), tc.remove(), tc.remove()); err != nil {
				t.Fatalf("save, load and remove twice: %v", err)
			}
			if err := tc.load(); !errors.Is(err, pairing.ErrNotPaired) {
				t.Errorf("after removal: %v, want ErrNotPaired", err)
			}
		})
	}
	_ = s.Remove()
	left, err := filepath.Glob(filepath.Join(dir, "session", "*.json"))
	if err != nil || len(left) != 0 {
		t.Errorf("files left behind: %v (%v)", left, err)
	}
}

// The reflector never stores the secret, and what either side stores is for the
// service account alone.
func TestWhatIsStored(t *testing.T) {
	s, dir := newStore(t)
	_, code := pair(t, s)
	encoded, err := code.Encode()
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(filepath.Join(dir, "session", "pairing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), strings.TrimPrefix(encoded, "stem-pair-1.")[43:86]) {
		t.Error("the reflector stored the secret")
	}
	if runtime.GOOS == "windows" {
		return // roots' securedir tests cover the access list.
	}
	for path, want := range map[string]os.FileMode{"session": 0o700, "session/pairing.json": 0o600} {
		info, statErr := os.Stat(filepath.Join(dir, path))
		if statErr != nil {
			t.Fatal(statErr)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s has mode %o, want %o", path, got, want)
		}
	}
}

// A negative limit would read as none. Only a file that somebody else wrote has one.
func TestAPairingWithANegativeLimitIsRefused(t *testing.T) {
	s, _ := newStore(t)
	if _, _, err := s.Create(address, -1); err == nil {
		t.Error("made a pairing with a negative rate limit")
	}
}

func TestNothingPrintsTheSecret(t *testing.T) {
	s, _ := newStore(t)
	_, code := pair(t, s)
	var logged strings.Builder
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("paired", "code", code, "secret", code.Secret)
	asJSON, err := json.Marshal(code)
	if err != nil {
		t.Fatal(err)
	}
	plain := fmt.Sprintf("%v", pairing.Secret{})
	for name, out := range map[string]string{
		"%v": fmt.Sprintf("%v", code), "%+v": fmt.Sprintf("%+v", code), "%#v": fmt.Sprintf("%#v", code),
		"%x": fmt.Sprintf("%x", code.Secret), "log": logged.String(), "JSON": string(asJSON),
	} {
		if name == "%x" {
			if out != fmt.Sprintf("%x", plain) {
				t.Errorf("%s prints more than the placeholder: %s", name, out)
			}
			continue
		}
		if !strings.Contains(out, plain) {
			t.Errorf("%s does not print the placeholder: %s", name, out)
		}
	}
}

func TestAMistypedCodeIsRefused(t *testing.T) {
	s, _ := newStore(t)
	_, code := pair(t, s)
	encoded, err := code.Encode()
	if err != nil {
		t.Fatal(err)
	}
	swapped := []byte(encoded)
	swapped[50] = map[bool]byte{true: 'B', false: 'A'}[swapped[50] == 'A']
	for name, tc := range map[string]struct {
		pasted string
		want   error
	}{
		"empty":            {"", pairing.ErrNotACode},
		"something else":   {"https://192.0.2.10:8444", pairing.ErrNotACode},
		"cut short":        {encoded[:len(encoded)-3], pairing.ErrIncomplete},
		"one letter wrong": {string(swapped), pairing.ErrIncomplete},
		"prefix only":      {"stem-pair-1.", pairing.ErrIncomplete},
	} {
		if _, decodeErr := pairing.Decode(tc.pasted); !errors.Is(decodeErr, tc.want) {
			t.Errorf("%s: %v, want %v", name, decodeErr, tc.want)
		}
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte{}, false)
	f.Add(append(make([]byte, 64), address...), true)
	f.Add(append(make([]byte, 64), "[2001:db8::10]:3842"...), true)
	f.Fuzz(func(t *testing.T, body []byte, sealed bool) {
		pasted := "stem-pair-1." + string(body)
		if sealed {
			pasted = pairing.SealForTest(body)
		}
		code, err := pairing.Decode(pasted)
		if err != nil {
			return
		}
		encoded, err := code.Encode()
		if err != nil {
			t.Fatalf("a code that decodes does not encode: %v", err)
		}
		again, err := pairing.Decode(encoded)
		if err != nil || again != code {
			t.Fatalf("a code changed in a round trip: %v", err)
		}
	})
}

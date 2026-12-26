// SPDX-License-Identifier: BUSL-1.1

package vlantags_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

const port = "eth7"

var errDriver = errors.New("operation not supported")

// fakeCard is one card, and what goes wrong with it.
type fakeCard struct {
	mu      sync.Mutex
	virtual bool
	strips  bool
	address string
	link    vlantags.Link

	unseen                        error // Virtual fails
	unasked                       error // Strips fails
	unknown                       error // StripsServiceTags fails
	refuses                       error
	ignores                       bool          // the driver accepts a change and does nothing
	restarts                      time.Duration // the link goes down over a change for this long
	upAt                          time.Time
	unreadable, gone, serviceTags bool
	onChange                      func()
}

// The caller gives XDP up over it, so somebody must be able to read why.
func TestAnInterfaceThatCannotBeLookedUpIsInTheLog(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	t.Cleanup(func() { slog.SetDefault(before) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))

	card := &fakeCard{unseen: fs.ErrNotExist}
	_, err := vlantags.NewWith(t.TempDir(), securedir.Options{}, card).Keep(t.Context(), port)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Keep = %v, want ErrNotExist", err)
	}
	if text := log.String(); !strings.Contains(text, "level=WARN") || !strings.Contains(text, "interface="+port) {
		t.Errorf("the log says %q", text)
	}
}

func (c *fakeCard) Virtual(string) (bool, error) { return c.virtual, c.unseen }

func (c *fakeCard) Strips(string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.strips, c.unasked
}

func (c *fakeCard) SetStrips(_ string, strips bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.onChange != nil {
		c.onChange()
	}
	if c.refuses != nil {
		return c.refuses
	}
	if c.restarts != 0 {
		c.link = vlantags.Link{Changes: c.link.Changes + 1}
		c.upAt = time.Now().Add(c.restarts)
	}
	if !c.ignores {
		c.strips = strips
	}
	return nil
}

func (c *fakeCard) StripsServiceTags(string) (bool, error) { return c.serviceTags, c.unknown }

func (c *fakeCard) Link(string) (vlantags.Link, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.restarts != 0 && !c.link.Up && !time.Now().Before(c.upAt) {
		c.link = vlantags.Link{Up: true, Changes: c.link.Changes + 1}
	}
	return c.link, nil
}

func (c *fakeCard) Address(string) (string, error) {
	if c.gone {
		return "", fs.ErrNotExist
	}
	if c.unreadable {
		return "", errDriver
	}
	return c.address, nil
}

func dataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// nothing is a file that names no card.
const nothing = `{"format":1,"cards":{}}`

// noting is a file that names the card of [fakeCard]s with that address on iface.
func noting(iface string) string {
	return `{"format":1,"cards":{"` + iface + `":"02:00:00:00:00:01"}}`
}

// noted is what the file says, "" for no file.
func noted(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "vlan-stripping.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

func TestStrippingIsOffWhileSomebodyNeedsTheTags(t *testing.T) {
	dir := dataDir(t)
	card := &fakeCard{strips: true, address: "02:00:00:00:00:01"}
	card.onChange = func() {
		if got := noted(t, dir); got != noting("eth7") {
			t.Errorf("the card changes while the file says %q", got)
		}
	}
	keeper := vlantags.NewWith(dir, securedir.Options{}, card)
	reflector, err := keeper.Keep(t.Context(), port)
	if err != nil {
		t.Fatal(err)
	}
	test, err := keeper.Keep(t.Context(), port)
	if err != nil {
		t.Fatal(err)
	}
	reflector()
	reflector() // a second call must not count for the test
	if card.strips {
		t.Error("stripping is on again while the test still needs the tags")
	}
	test()
	if !card.strips || noted(t, dir) != nothing {
		t.Errorf("after the last one: strips %v, file %q", card.strips, noted(t, dir))
	}
}

func TestACardThatLeavesTheTagsIsNotTouched(t *testing.T) {
	for name, card := range map[string]*fakeCard{
		"stripping is off": {}, "no such setting": {strips: true, unasked: syscall.EOPNOTSUPP},
	} {
		t.Run(name, func(t *testing.T) {
			dir := dataDir(t)
			card.onChange = func() { t.Error("the card was changed") }
			release, err := vlantags.NewWith(dir, securedir.Options{}, card).Keep(t.Context(), port)
			if err != nil {
				t.Fatal(err)
			}
			release()
			if noted(t, dir) != "" {
				t.Errorf("file %q", noted(t, dir))
			}
		})
	}
}

// Not knowing what a card does is no reason to trust it with the tags.
func TestACardThatCannotBeStoppedIsRestored(t *testing.T) {
	for name, tc := range map[string]struct {
		card *fakeCard
		want error
	}{
		"refuses":            {&fakeCard{refuses: errDriver}, errDriver},
		"does nothing":       {&fakeCard{ignores: true}, vlantags.ErrRefused},
		"loses its link":     {&fakeCard{restarts: time.Hour, link: vlantags.Link{Up: true}}, vlantags.ErrLinkDropped},
		"802.1ad unknown":    {&fakeCard{unknown: errDriver}, errDriver},
		"takes 802.1ad tags": {&fakeCard{serviceTags: true}, vlantags.ErrServiceTags},
	} {
		synctest.Test(t, func(t *testing.T) {
			t.Log(name)
			dir := dataDir(t)
			tc.card.strips, tc.card.address = true, "02:00:00:00:00:01"
			if _, err := vlantags.NewWith(dir, securedir.Options{}, tc.card).
				Keep(t.Context(), port); !errors.Is(
				err,
				tc.want,
			) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
			if !tc.card.strips {
				t.Error("the card was left changed")
			}
			if left := noted(t, dir); left != nothing {
				t.Errorf("the next start would restore %s, and nothing is changed", left)
			}
		})
	}
}

func TestAVirtualInterfaceIsNotTrusted(t *testing.T) {
	card := &fakeCard{virtual: true, strips: true}
	card.onChange = func() { t.Error("a setting that does nothing was changed") }
	_, err := vlantags.NewWith(dataDir(t), securedir.Options{}, card).Keep(t.Context(), port)
	if !errors.Is(err, vlantags.ErrVirtual) {
		t.Errorf("error %v, want %v", err, vlantags.ErrVirtual)
	}
}

// Not knowing what a card does is no reason to trust it with the tags.
func TestACardThatCannotBeAskedCostsXDP(t *testing.T) {
	card := &fakeCard{unasked: errDriver}
	card.onChange = func() { t.Error("the card was changed") }
	if _, err := vlantags.NewWith(dataDir(t), securedir.Options{}, card).
		Keep(t.Context(), port); !errors.Is(
		err,
		errDriver,
	) {
		t.Errorf("error %v, want %v", err, errDriver)
	}
}

// A stop does not wait for the link, the card gets its setting back at once, and another
// port's run does not wait for either.
func TestTheWaitForTheLinkEndsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		card := &fakeCard{
			strips:   true,
			restarts: time.Hour,
			link:     vlantags.Link{Up: true},
			address:  "02:00:00:00:00:01",
		}
		keeper := vlantags.NewWith(dataDir(t), securedir.Options{}, card)
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		start := time.Now()
		waited := make(chan error)
		go func() {
			_, err := keeper.Keep(ctx, port)
			waited <- err
		}()
		synctest.Wait()
		if _, err := keeper.Keep(t.Context(), "eth8"); err != nil || time.Since(start) != 0 {
			t.Errorf("the other port waited %v: %v", time.Since(start), err)
		}
		err := <-waited
		if took := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || took != time.Second || !card.strips {
			t.Errorf("after %v: %v, strips %v", took, err, card.strips)
		}
	})
}

// A killed run leaves the card changed and the file behind.
func TestTheNextStartRestoresTheCard(t *testing.T) {
	const same, other = "02:00:00:00:00:01", "02:00:00:00:00:02"
	for name, tc := range map[string]struct {
		later  *fakeCard
		strips bool
		file   string
	}{
		"same card":             {&fakeCard{address: same}, true, nothing},
		"another card":          {&fakeCard{address: other}, false, nothing},
		"card gone":             {&fakeCard{gone: true}, false, nothing},
		"address unreadable":    {&fakeCard{address: same, unreadable: true}, false, noting("eth7")},
		"tried again next time": {&fakeCard{address: same, refuses: errDriver}, false, noting("eth7")},
	} {
		t.Run(name, func(t *testing.T) {
			dir := dataDir(t)
			killed := vlantags.NewWith(dir, securedir.Options{}, &fakeCard{strips: true, address: same})
			if _, err := killed.Keep(t.Context(), port); err != nil {
				t.Fatal(err)
			}
			vlantags.NewWith(dir, securedir.Options{}, tc.later).Restore()
			if tc.later.strips != tc.strips || noted(t, dir) != tc.file {
				t.Errorf("strips %v, file %q; want %v, %q", tc.later.strips, noted(t, dir), tc.strips, tc.file)
			}
		})
	}
}

// The link's restart is waited out, so that the test does not start on a dead link.
func TestALinkThatRestartsIsWaitedFor(t *testing.T) {
	for name, tc := range map[string]struct {
		card *fakeCard
		want time.Duration
	}{
		"stays up":     {&fakeCard{link: vlantags.Link{Up: true}}, 0},
		"was down":     {&fakeCard{}, 0},
		"returns soon": {&fakeCard{link: vlantags.Link{Up: true}, restarts: 3 * time.Second}, 3250 * time.Millisecond},
	} {
		synctest.Test(t, func(t *testing.T) {
			tc.card.strips, tc.card.address = true, "02:00:00:00:00:01"
			start := time.Now()
			release, err := vlantags.NewWith(dataDir(t), securedir.Options{}, tc.card).Keep(t.Context(), port)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if took := time.Since(start); took != tc.want || !tc.card.link.Up && name != "was down" {
				t.Errorf("%s: %v with link %+v, want %v", name, took, tc.card.link, tc.want)
			}
			release()
		})
	}
}

// The file may name a card that has to be changed back, so nothing is written over one
// that cannot be read, and no other card is changed without a note of it.
func TestARefusedFileStaysAndNoCardChanges(t *testing.T) {
	files := storedfiletest.Refused(t, []byte(noting("eth7")))
	files["no such name"] = []byte(noting(`eth7\u0000x`))
	files["a path"] = []byte(noting("../eth7"))
	for name, content := range files {
		t.Run(name, func(t *testing.T) {
			dir := dataDir(t)
			path := filepath.Join(dir, "vlan-stripping.json")
			storedfiletest.Put(t, path, content)
			card := &fakeCard{address: "02:00:00:00:00:01"}
			keeper := vlantags.NewWith(dir, securedir.Options{}, card)
			keeper.Restore()
			if card.strips {
				t.Error("a card was changed")
			}
			card.strips = true
			if _, err := keeper.Keep(t.Context(), port); !storedfile.Refused(err) || !card.strips {
				t.Errorf("a test: %v, strips %v; want it refused and the card as it was", err, card.strips)
			}
			_, err := keeper.Keep(t.Context(), port)
			if why := vlantags.WhyKept(err); why != packetpath.ReasonVLANFile {
				t.Errorf("the reason for the slower path is %q", why)
			}
			storedfiletest.Unchanged(t, path, content)
		})
	}
}

func TestOnlyInterfaceNamesAreAccepted(t *testing.T) {
	card := &fakeCard{strips: true, address: "02:00:00:00:00:01"}
	card.onChange = func() { t.Error("the card was changed") }
	for _, name := range []string{"", ".", "..", "a/b", "eth0\x00x", "eth 0", "eth0:1", "sixteen-letters-"} {
		if _, err := vlantags.NewWith(dataDir(t), securedir.Options{}, card).Keep(t.Context(), name); err == nil {
			t.Errorf("%q was accepted", name)
		}
	}
}

// Without the file a crash could not be put right, so the card stays as it is.
func TestNoFileNoChange(t *testing.T) {
	card := &fakeCard{strips: true, address: "02:00:00:00:00:01"}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := vlantags.NewWith(missing, securedir.Options{}, card).Keep(t.Context(), port); err == nil {
		t.Error("no error without a data directory")
	}
	if !card.strips {
		t.Error("the card was changed without a note of it")
	}
}

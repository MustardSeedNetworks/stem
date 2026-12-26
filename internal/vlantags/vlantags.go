// SPDX-License-Identifier: BUSL-1.1

// Package vlantags keeps a network card from taking the VLAN tag out of the frames it
// receives while an XDP program must see it. A card that strips tags hands them over
// beside the frame, where XDP cannot read them, so an answer would go out untagged.
//
// The change is written to a file before it is made: a run that is killed leaves the
// card changed, and the next start puts it back.
package vlantags

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

// fileName is the file of changed cards in the data directory. It says what this
// computer's cards were set to, so a backup does not carry it.
const fileName = "vlan-stripping.json"

const maxFileBytes = 1 << 20

// maxNameBytes is the longest interface name: IFNAMSIZ less its NUL.
const maxNameBytes = 15

// Some cards restart their link when the setting changes, or an XDP program comes or goes. It
// has settled once it is up and has not changed for linkSettled; linkReturns is how long
// that may take. An emulated igb needs 1.4 s from the change until its link is up again, and
// 10GBASE-T trains for some seconds longer.
const (
	linkSettled = 250 * time.Millisecond
	linkReturns = LinkWait
	linkPoll    = 50 * time.Millisecond
	// linkForwards is how long a switch may keep a port that came up from its network: twice
	// 15 seconds of listening and learning (IEEE 802.1D), and a margin.
	linkForwards = 40 * time.Second
)

// LinkWait is how long Stem waits for a link between two tests.
const LinkWait = 10 * time.Second

// ErrNoLink is a port that got no link within LinkWait.
var ErrNoLink = errors.New("no link while Stem waited for it between two tests")

// ErrLinkDropped is a link that did not come back from a restart that Stem caused.
var ErrLinkDropped = errors.New("the link did not come back after Stem restarted it")

// ErrRefused is a card that says it changed the setting and did not.
var ErrRefused = errors.New("the setting did not change")

// ErrServiceTags is a card that takes 802.1ad tags out of received frames. That is a
// setting of its own, which Stem does not change.
var ErrServiceTags = errors.New("the card takes 802.1ad tags out of received frames")

// ErrVirtual is an interface without a card, such as a bridge or a container's: there the
// kernel leaves a tag beside the frame, whatever the settings say.
var ErrVirtual = errors.New("a virtual interface has VLAN tags beside the frames")

// errFile is the file of the changed cards, which cannot be used.
var errFile = errors.New("the file of the changed network cards cannot be used")

// WhyKept is why XDP was given up when [Keeper.Keep] failed with err, or nothing could be
// asked to stop the card.
func WhyKept(err error) packetpath.Reason {
	if errors.Is(err, errFile) {
		return packetpath.ReasonVLANFile
	}
	return packetpath.ReasonVLANStripping
}

var errInterfaceName = errors.New("not an interface name")

// Link is the state of an interface's link.
type Link struct {
	Up      bool
	Changes int // how often it went up or down
}

// Card is what the system knows and changes of an interface's card.
type Card interface {
	// Virtual reports whether there is no card behind the interface.
	Virtual(iface string) (bool, error)
	// Strips reports whether the card takes VLAN tags out of received frames. A driver
	// without the setting answers [errors.ErrUnsupported].
	Strips(iface string) (bool, error)
	SetStrips(iface string, strips bool) error
	// StripsServiceTags reports whether it takes 802.1ad tags out.
	StripsServiceTags(iface string) (bool, error)
	Link(iface string) (Link, error)
	// Address is the card's hardware address: another card can come up under the name.
	Address(iface string) (string, error)
}

// Keeper turns tag stripping off for those who need the tags, and back on after the
// last of them. It is safe for concurrent use.
type Keeper struct {
	dataDir string
	trust   securedir.Options
	card    Card

	mu       sync.Mutex // guards ports and restarts
	ports    map[string]*heldPort
	restarts map[string]restart
	file     sync.Mutex // held over a change of the file
}

// heldPort is an interface whose tags are asked for. Its lock is held while its card
// changes, which may take seconds, so that the other cards do not wait for this one.
type heldPort struct {
	mu      sync.Mutex
	holders int // how many need the tags
}

// New is a keeper whose file is in dataDir.
func New(dataDir string, trust securedir.Options) *Keeper {
	return NewWith(dataDir, trust, SystemCard())
}

// SystemCard is this computer's cards.
func SystemCard() Card { return systemCard{} }

// NewWith is New with another card.
func NewWith(dataDir string, trust securedir.Options, card Card) *Keeper {
	return &Keeper{
		dataDir: dataDir, trust: trust, card: card, ports: map[string]*heldPort{},
		restarts: map[string]restart{},
	}
}

func (k *Keeper) port(iface string) *heldPort {
	k.mu.Lock()
	defer k.mu.Unlock()
	port := k.ports[iface]
	if port == nil {
		port = &heldPort{}
		k.ports[iface] = port
	}
	return port
}

// Keep makes iface's card leave VLAN tags in the frames until release is called. It
// waits for a link that restarts over the change, unless ctx ends first. A card that does
// not strip them, or whose driver has no such setting, stays as it is. After an error the
// card is as it was, and may take the tags out.
func (k *Keeper) Keep(ctx context.Context, iface string) (func(), error) {
	if !isInterfaceName(iface) {
		return nil, fmt.Errorf("%q: %w", iface, errInterfaceName)
	}
	virtual, err := k.card.Virtual(iface)
	if err != nil {
		// A container with a network of its own and the host's /sys does not find its interfaces there.
		logging.Warn(
			"XDP is not used: the interface cannot be read in /sys, which must show the network that Stem runs in",
			"event", "vlantags.card_unknown", "interface", iface, "error", err,
		)
		return nil, fmt.Errorf("look for the interface's card: %w", err)
	}
	if virtual {
		return nil, ErrVirtual
	}
	port := k.port(iface)
	port.mu.Lock()
	defer port.mu.Unlock()
	if port.holders == 0 {
		var stopped bool
		if stopped, err = k.keepFirst(ctx, iface); err != nil {
			return nil, err
		}
		if !stopped {
			return func() {}, nil
		}
	}
	port.holders++
	return sync.OnceFunc(func() {
		port.mu.Lock()
		defer port.mu.Unlock()
		if port.holders--; port.holders == 0 {
			k.restore(iface)
		}
	}), nil
}

// keepFirst reports whether the card had to be stopped. The caller holds the port's lock.
func (k *Keeper) keepFirst(ctx context.Context, iface string) (bool, error) {
	stops, err := k.strips(iface)
	if err != nil {
		return false, err
	}
	if stops {
		if err = k.stop(ctx, iface); err != nil {
			return false, err
		}
	}
	if err = k.leavesServiceTags(iface); err != nil {
		if stops {
			k.restore(iface)
		}
		return false, err
	}
	return stops, nil
}

func isInterfaceName(name string) bool {
	return name != "" && len(name) <= maxNameBytes && name != "." && name != ".." &&
		!strings.ContainsFunc(name, func(r rune) bool {
			return r == '/' || r == ':' || unicode.IsSpace(r) || unicode.IsControl(r)
		})
}

// strips takes a driver without the setting for one that leaves the tags alone. Any other
// failure leaves open what the card does.
func (k *Keeper) strips(iface string) (bool, error) {
	strips, err := k.card.Strips(iface)
	if err == nil || errors.Is(err, errors.ErrUnsupported) {
		return strips && err == nil, nil
	}
	logging.Warn("it is unknown whether the card takes VLAN tags out of received frames",
		"event", "vlantags.unknown", "interface", iface, "error", err)
	return false, err
}

// leavesServiceTags is asked after the change: some drivers turn both off together.
func (k *Keeper) leavesServiceTags(iface string) error {
	serviceTags, err := k.card.StripsServiceTags(iface)
	if err == nil && serviceTags {
		err = ErrServiceTags
	}
	if err != nil {
		logging.Warn("the card may take 802.1ad tags out of received frames",
			"event", "vlantags.service_tags", "interface", iface, "error", err)
	}
	return err
}

// stop turns stripping off. The file comes first.
func (k *Keeper) stop(ctx context.Context, iface string) error {
	address, err := k.card.Address(iface)
	if err != nil {
		return fmt.Errorf("read the card's address: %w", err)
	}
	if err = k.edit(func(changed map[string]string) { changed[iface] = address }); err != nil {
		logging.Error("the card keeps taking VLAN tags out of received frames: its setting cannot be noted",
			"event", "vlantags.unwritable", "interface", iface, "file", k.path(), "error", err)
		return err
	}
	if err = k.change(ctx, iface); err != nil {
		logging.Warn("the card keeps taking VLAN tags out of received frames",
			"event", "vlantags.refused", "interface", iface, "error", err)
		k.restore(iface)
		return err
	}
	logging.Info("the card now leaves VLAN tags in received frames",
		"event", "vlantags.stripping_off", "interface", iface)
	return nil
}

func (k *Keeper) change(ctx context.Context, iface string) error {
	var err error
	k.Restart(iface, func() { err = k.card.SetStrips(iface, false) })
	if err != nil {
		return err
	}
	strips, err := k.card.Strips(iface)
	if err != nil {
		return err
	}
	if strips {
		return ErrRefused
	}
	return k.WaitForLink(ctx, iface, nil)
}

// Restore puts back every card that an earlier run left changed.
func (k *Keeper) Restore() {
	k.file.Lock()
	changed, err := k.read()
	k.file.Unlock()
	if err != nil {
		logging.Error("the file of changed network cards cannot be read",
			"event", "vlantags.unreadable", "file", fileName, "error", err)
		return
	}
	for iface := range changed {
		port := k.port(iface)
		port.mu.Lock()
		k.restore(iface)
		port.mu.Unlock()
	}
}

// restore turns stripping back on where the file says it was on, on the same card. What
// cannot be restored stays in the file for the next start. The caller holds the port's
// lock.
func (k *Keeper) restore(iface string) {
	k.file.Lock()
	changed, err := k.read()
	k.file.Unlock()
	if err != nil {
		logging.Error("the network card's setting cannot be restored",
			"event", "vlantags.unreadable", "interface", iface, "error", err)
		return
	}
	address, noted := changed[iface]
	if !noted {
		return
	}
	now, err := k.card.Address(iface)
	switch {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		logging.Error("the network card's setting stays changed until the next start: its address cannot be read",
			"event", "vlantags.address_unreadable", "interface", iface, "error", err)
		return
	case err != nil || now != address:
		logging.Info("the card whose setting changed is gone, so nothing is restored",
			"event", "vlantags.card_gone", "interface", iface)
	case k.stripsAgain(iface): // It refused the change, or somebody else undid it.
	default:
		k.Restart(iface, func() { err = k.card.SetStrips(iface, true) })
		if err != nil {
			logging.Error("the network card's setting cannot be restored",
				"event", "vlantags.restore_failed", "interface", iface, "error", err)
			return
		}
		logging.Info("the card takes VLAN tags out of received frames again",
			"event", "vlantags.stripping_on", "interface", iface)
	}
	if err = k.edit(func(changed map[string]string) { delete(changed, iface) }); err != nil {
		logging.Error("the file of changed network cards cannot be written",
			"event", "vlantags.unwritable", "interface", iface, "error", err)
	}
}

func (k *Keeper) stripsAgain(iface string) bool {
	strips, err := k.card.Strips(iface)
	return err == nil && strips
}

// edit changes what the file says.
func (k *Keeper) edit(change func(changed map[string]string)) error {
	k.file.Lock()
	defer k.file.Unlock()
	changed, err := k.read()
	if err != nil {
		return err
	}
	change(changed)
	return k.write(changed)
}

func (k *Keeper) path() string { return filepath.Join(k.dataDir, fileName) }

func fileKind() storedfile.Kind { return storedfile.First(maxFileBytes) }

// cardFile holds the changed cards' addresses by interface.
type cardFile struct {
	Cards map[string]string `json:"cards"`
}

// Check refuses names that no interface has: one could lead out of the system's folder of
// interfaces.
func (f cardFile) Check() error {
	for iface := range f.Cards {
		if !isInterfaceName(iface) {
			return fmt.Errorf("%q: %w", iface, errInterfaceName)
		}
	}
	return nil
}

func (k *Keeper) write(changed map[string]string) error {
	if err := storedfile.Write(fileKind(), k.path(), cardFile{Cards: changed}, k.trust); err != nil {
		return fmt.Errorf("%w: %w", errFile, err)
	}
	return nil
}

// read is the changed cards' addresses by interface. A file that cannot be read is an
// error: it may name a card that has to be changed back.
func (k *Keeper) read() (map[string]string, error) {
	content, err := storedfile.Read[cardFile](fileKind(), k.path(), k.trust)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errFile, err)
	}
	if content.Cards == nil {
		return map[string]string{}, nil
	}
	return content.Cards, nil
}

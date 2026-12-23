// SPDX-License-Identifier: BUSL-1.1

// Package linkspeed is how fast an interface's link is: what its driver reports
// and, where that says nothing or the path is slower, what the operator entered.
// Tests pace against it, so nothing here is ever guessed.
package linkspeed

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// FileName is the entered speeds' file in the data directory.
const FileName = "link-speeds.json"

const (
	maxFileBytes = 1 << 20

	// The speeds that can be entered: 1 Mbps to 800 Gbps.
	minMbps = 1
	maxMbps = 800_000
)

// Source is where a speed comes from.
type Source string

// Who can say how fast a link is.
const (
	Reported Source = "reported" // by the driver of a physical port
	Virtual  Source = "virtual"  // by the driver of a virtual card, which makes it up
	Entered  Source = "entered"  // by the operator
)

// Limit is why a link carries less than its driver reports.
type Limit string

// What makes a link carry less.
const (
	HalfDuplex Limit = "halfDuplex" // frames come back over the link they went out on
	BondMember Limit = "bondMember" // one stream uses one member of a bond
)

// HalfDuplexShare is how much of a half duplex link's speed counts.
const HalfDuplexShare = 0.5

// Link is what the system says of an interface's link: the zero value is nothing.
type Link struct {
	// Down is that nothing is connected, or that the interface is off: no speed holds.
	Down    bool
	Mbps    float64 // what it carries each way at the same time
	Virtual bool
	Limit   Limit
	// TagBytes is what VLAN tags add to each frame on the wire.
	TagBytes int
	// Card is the hardware address: another card can come up under the same name.
	Card string
}

// port is what the driver says of the port itself, before half duplex halves it.
func (l Link) port() float64 {
	if l.Limit == HalfDuplex {
		return l.Mbps / HalfDuplexShare
	}
	return l.Mbps
}

// Speed is the speed a test paces against. The zero value is an unknown one.
type Speed struct {
	Mbps     float64 `json:"mbps"`
	Source   Source  `json:"source"             jsonschema:"enum=reported,enum=virtual,enum=entered"`
	Limit    Limit   `json:"limit,omitempty"    jsonschema:"enum=halfDuplex,enum=bondMember"`
	TagBytes int     `json:"tagBytes,omitempty"`
	// PortMbps is what the port reports, when the operator entered less.
	PortMbps float64 `json:"portMbps,omitempty"`
}

// frameOverheadBytes is the preamble, the start of frame delimiter and the gap.
const frameOverheadBytes = 20

// MbpsFor is what the link carries of frames of frameSize bytes, their preamble and gap
// included, once the VLAN tags have had their part.
func (s Speed) MbpsFor(frameSize float64) float64 {
	wire := frameSize + frameOverheadBytes
	return s.Mbps * wire / (wire + float64(s.TagBytes))
}

// Why says what makes the link carry less than its driver reports, or "".
func (s Speed) Why() string {
	var why string
	switch s.Limit {
	case HalfDuplex:
		why = " The link is half duplex: the frames come back over it too, so half its speed counts."
	case BondMember:
		why = " The interface is a bond, and a test uses one member, so its slowest active member's speed counts."
	}
	if s.TagBytes > 0 {
		why += fmt.Sprintf(" Each frame also carries %d bytes of VLAN tag.", s.TagBytes)
	}
	return why
}

// Entry is a speed that the operator entered, what the link carried then, 0 for unknown,
// and which card had it.
type Entry struct {
	Mbps     float64 `json:"mbps"`
	Reported float64 `json:"reported"`
	Card     string  `json:"card"`
}

// holds reports whether the entry was made for link as it is now.
func (e Entry) holds(link Link) bool {
	return e.Mbps > 0 && e.Card == link.Card && e.Reported == link.Mbps &&
		(link.Mbps == 0 || e.Mbps < link.Mbps)
}

// Of is the speed to use for link. An entry fills in for a driver that says nothing, or
// lowers what it says for a path slower than the link. It never raises it, and it holds
// only for the card it was made for, while the driver says what it did at the time. A
// link that is down has no speed, whoever gives one.
func Of(link Link, entry Entry) Speed {
	switch {
	case link.Down:
		return Speed{}
	case entry.holds(link):
		return Speed{Mbps: entry.Mbps, Source: Entered, TagBytes: link.TagBytes, PortMbps: link.port()}
	case link.Mbps <= 0:
		return Speed{}
	case link.Virtual:
		return Speed{Mbps: link.Mbps, Source: Virtual, Limit: link.Limit, TagBytes: link.TagBytes}
	default:
		return Speed{Mbps: link.Mbps, Source: Reported, Limit: link.Limit, TagBytes: link.TagBytes}
	}
}

// ErrOutOfRange is an entry no link has.
var ErrOutOfRange = fmt.Errorf("the speed must be from %d to %d Mbps", minMbps, maxMbps)

// Store keeps the entered speeds of one data directory, by interface. It is safe
// for concurrent use.
type Store struct {
	dataDir string
	trust   securedir.Options

	mu sync.Mutex
}

// NewStore is the store in dataDir.
func NewStore(dataDir string, trust securedir.Options) *Store {
	return &Store{dataDir: dataDir, trust: trust}
}

// All is every entry.
func (s *Store) All() (map[string]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

// Enter records an entry for iface; one of 0 Mbps forgets it.
func (s *Store) Enter(iface string, entry Entry) error {
	if entry.Mbps != 0 && !inRange(entry.Mbps) {
		return ErrOutOfRange
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	speeds, err := s.read()
	if err != nil {
		return err
	}
	speeds = maps.Clone(speeds)
	if speeds == nil {
		speeds = map[string]Entry{}
	}
	speeds[iface] = entry
	if entry.Mbps == 0 {
		delete(speeds, iface)
	}
	data, err := json.Marshal(speeds)
	if err != nil {
		return fmt.Errorf("save the link speeds: %w", err)
	}
	dir, err := securedir.Canonical(s.dataDir, s.trust)
	if err != nil {
		return fmt.Errorf("open the data directory: %w", err)
	}
	if err = securedir.WriteFile(filepath.Join(dir, FileName), data, s.trust); err != nil {
		return fmt.Errorf("save the link speeds: %w", err)
	}
	return nil
}

// inRange refuses NaN too.
func inRange(mbps float64) bool { return mbps >= minMbps && mbps <= maxMbps }

func (s *Store) read() (map[string]Entry, error) {
	dir, err := securedir.Canonical(s.dataDir, s.trust)
	if err != nil {
		return nil, fmt.Errorf("open the data directory: %w", err)
	}
	file, err := securedir.OpenFile(filepath.Join(dir, FileName), os.O_RDONLY, s.trust)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Entry{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the link speeds: %w", err)
	}
	defer func() { _ = file.Close() }()
	var speeds map[string]Entry
	err = json.NewDecoder(io.LimitReader(file, maxFileBytes)).Decode(&speeds)
	for iface, entry := range speeds {
		if !inRange(entry.Mbps) {
			err = errors.Join(err, fmt.Errorf("%s: %w", iface, ErrOutOfRange))
		}
	}
	if err != nil {
		logging.Warn("the file of entered link speeds is damaged and counts as empty",
			"event", "linkspeed.damaged", "file", FileName, "error", err)
		return map[string]Entry{}, nil
	}
	return speeds, nil
}

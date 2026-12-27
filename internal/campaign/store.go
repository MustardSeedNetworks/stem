// SPDX-License-Identifier: BUSL-1.1

package campaign

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

const (
	// DirName is the campaigns' directory under the data directory.
	DirName = "campaigns"

	// Limit is how many campaigns are kept; one more removes the oldest.
	Limit = 100

	// MaxFileBytes bounds one campaign's file, written and read.
	MaxFileBytes = 2 << 20

	// MaxPlanBytes bounds a campaign's plan. The rest of MaxFileBytes is for
	// what the devices come to, so a campaign that could start can be kept.
	MaxPlanBytes = MaxFileBytes / 2

	// MaxScheduled is how many campaigns can wait for their start time. They
	// are never removed to make room, so there has to be a limit.
	MaxScheduled = Limit / 2

	fileSuffix = ".json"
)

// ErrNotFound reports a campaign the store does not hold.
var ErrNotFound = errors.New("no such campaign")

// idPattern is what may name a file in the directory.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,128}$`)

// IsFile reports whether name, inside [DirName], is what a campaign is stored
// as.
func IsFile(name string) bool {
	id, isCampaign := strings.CutSuffix(name, fileSuffix)
	return isCampaign && idPattern.MatchString(id)
}

// Store is the campaigns of one data directory. It is safe for concurrent use.
type Store struct {
	dir   string
	trust securedir.Options

	mu        sync.Mutex
	campaigns []stored // newest first
	unread    int
}

func fileKind() storedfile.Kind { return storedfile.First(MaxFileBytes) }

// Unread is how many files in the directory were left out when it was opened: a later
// version of Stem wrote them, or they are damaged. They stay as they are.
func (s *Store) Unread() int { return s.unread }

// Dir is the directory the campaigns are kept in.
func (s *Store) Dir() string { return s.dir }

// stored is a campaign as its file holds it. Sequence counts up with each new
// campaign and says which is newer: a clock can be set back.
type stored struct {
	Campaign

	Sequence uint64 `json:"sequence"`
}

// Open reads the campaigns kept in dir, creating it if need be. One that was
// running when Stem stopped is ended as interrupted. The Store it returns
// always works: with an error it starts from what could be read.
func Open(dir string, trust securedir.Options) (*Store, error) {
	s := &Store{dir: dir, trust: trust}
	canonical, err := securedir.Canonical(dir, trust)
	if err != nil {
		return s, fmt.Errorf("campaign directory: %w", err)
	}
	s.dir = canonical
	if err = securedir.Ensure(s.dir, trust); err != nil {
		return s, fmt.Errorf("campaign directory: %w", err)
	}
	files, err := os.ReadDir(s.dir)
	if err != nil {
		return s, fmt.Errorf("list the campaigns: %w", err)
	}
	var problems []error
	for _, file := range files {
		if !IsFile(file.Name()) {
			continue
		}
		c, readErr := s.read(strings.TrimSuffix(file.Name(), fileSuffix))
		if readErr != nil {
			problems = append(problems, readErr)
			s.unread++
			continue
		}
		cutOff := c.Status == Running
		if err = c.settle(); err != nil {
			problems = append(problems, fmt.Errorf("campaign %s: %w", c.ID, err))
			s.unread++
			continue
		}
		if cutOff {
			problems = append(problems, s.write(c))
		}
		s.campaigns = append(s.campaigns, c)
	}
	slices.SortStableFunc(s.campaigns, newestFirst)
	problems = append(problems, s.trimLocked())
	return s, errors.Join(problems...)
}

func newestFirst(a, b stored) int {
	return cmp.Or(cmp.Compare(b.Sequence, a.Sequence), b.StartAt.Compare(a.StartAt), cmp.Compare(b.ID, a.ID))
}

// Put stores c, new or changed. A change can be read back even when it could not
// be written, which is the error. A new one that could not be stored is not kept.
func (s *Store) Put(c Campaign) error {
	if !idPattern.MatchString(c.ID) {
		return fmt.Errorf("campaign ID %q cannot name a file", c.ID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.indexLocked(c.ID)
	isNew := at < 0
	if isNew {
		next := uint64(1)
		if len(s.campaigns) > 0 {
			next = s.campaigns[0].Sequence + 1
		}
		s.campaigns = slices.Insert(s.campaigns, 0, stored{Sequence: next})
		at = 0
	}
	s.campaigns[at].Campaign = c.Clone()
	err := errors.Join(s.write(s.campaigns[at]), s.trimLocked())
	if err != nil && isNew {
		s.campaigns = slices.Delete(s.campaigns, 0, 1)
		return errors.Join(err, s.removeFile(c.ID))
	}
	return err
}

// Keep writes c, a campaign the store holds, to its file. What can be read stays as it
// is until [Store.Show].
func (s *Store) Keep(c Campaign) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.indexLocked(c.ID)
	if at < 0 {
		return ErrNotFound
	}
	return s.write(stored{Campaign: c, Sequence: s.campaigns[at].Sequence})
}

// Show lets c be read, whether or not it could be kept. One that was deleted meanwhile
// stays deleted.
func (s *Store) Show(c Campaign) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at := s.indexLocked(c.ID); at >= 0 {
		s.campaigns[at].Campaign = c.Clone()
	}
}

// List returns every campaign's summary, newest first.
func (s *Store) List() []Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	summaries := make([]Summary, len(s.campaigns))
	for i, c := range s.campaigns {
		summaries[i] = c.Summary
	}
	return summaries
}

// Get returns one campaign, or [ErrNotFound].
func (s *Store) Get(id string) (Campaign, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.indexLocked(id)
	if at < 0 {
		return Campaign{}, ErrNotFound
	}
	return s.campaigns[at].Campaign.Clone(), nil
}

// Delete removes one campaign, or returns [ErrNotFound]. One whose file cannot be
// removed is kept, since it would be back after a restart.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.indexLocked(id)
	if at < 0 {
		return ErrNotFound
	}
	if err := s.removeFile(id); err != nil {
		return err
	}
	s.campaigns = slices.Delete(s.campaigns, at, at+1)
	return nil
}

func (s *Store) trimLocked() error {
	var problems []error
	for at := len(s.campaigns) - 1; at >= 0 && len(s.campaigns) > Limit; at-- {
		oldest := s.campaigns[at]
		if oldest.Status == Running || oldest.Status == Scheduled {
			continue
		}
		s.campaigns = slices.Delete(s.campaigns, at, at+1)
		problems = append(problems, s.removeFile(oldest.ID))
	}
	return errors.Join(problems...)
}

func (s *Store) removeFile(id string) error {
	if err := os.Remove(s.path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove campaign %s: %w", id, err)
	}
	return nil
}

func (s *Store) indexLocked(id string) int {
	return slices.IndexFunc(s.campaigns, func(c stored) bool { return c.ID == id })
}

// path is only ever given an ID that matched idPattern.
func (s *Store) path(id string) string { return filepath.Join(s.dir, id+fileSuffix) }

func (s *Store) write(c stored) error {
	if err := storedfile.Write(fileKind(), s.path(c.ID), c, s.trust); err != nil {
		return fmt.Errorf("write campaign %s: %w", c.ID, err)
	}
	return nil
}

func (s *Store) read(id string) (stored, error) {
	c, err := storedfile.Read[stored](fileKind(), s.path(id), s.trust)
	if err != nil {
		return stored{}, fmt.Errorf("read campaign %s: %w", id, err)
	}
	return c, c.check(id)
}

func (c stored) check(id string) error {
	if c.ID != id {
		return fmt.Errorf("the file of campaign %s holds campaign %q", id, c.ID)
	}
	// A restored file has not been through the device list, its names are printed
	// in reports, and one that has yet to start sends traffic to its addresses.
	for _, d := range c.Devices {
		if err := device.Check(device.Target{Name: d.Name, Address: d.Address, Port: d.Port}); err != nil {
			return fmt.Errorf("campaign %s: %w", id, err)
		}
	}
	return nil
}

// ReadFile is the status of the campaign that data holds. It refuses what a [Store] leaves
// out. name is that of the file in the directory.
func ReadFile(name string, data []byte) (Status, error) {
	c, err := storedfile.Decode[stored](fileKind(), name, data)
	if err != nil {
		return "", err
	}
	return c.Status, c.check(strings.TrimSuffix(name, fileSuffix))
}

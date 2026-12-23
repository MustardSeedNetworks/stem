// SPDX-License-Identifier: BUSL-1.1

package campaign

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"
)

const (
	// DirName is the campaigns' directory under the data directory.
	DirName = "campaigns"

	// Limit is how many campaigns are kept; one more removes the oldest.
	Limit = 100

	// MaxFileBytes bounds what is read back for one campaign: a plan as large
	// as a request may be, and the devices.
	MaxFileBytes = 2 << 20

	fileSuffix = ".json"

	reasonRestart = "Stem stopped while the campaign was running"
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
	campaigns []Campaign // newest first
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
			continue
		}
		if c.Status == Running {
			c.End(Interrupted, reasonRestart, time.Time{})
			problems = append(problems, s.write(c))
		}
		s.campaigns = append(s.campaigns, c)
	}
	slices.SortStableFunc(s.campaigns, newestFirst)
	problems = append(problems, s.trimLocked())
	return s, errors.Join(problems...)
}

func newestFirst(a, b Campaign) int {
	return cmp.Or(b.StartAt.Compare(a.StartAt), cmp.Compare(b.ID, a.ID))
}

// Put stores c, new or changed. The change can be read back even when it could
// not be written, which is the error.
func (s *Store) Put(c Campaign) error {
	if !idPattern.MatchString(c.ID) {
		return fmt.Errorf("campaign ID %q cannot name a file", c.ID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if at := s.indexLocked(c.ID); at >= 0 {
		s.campaigns[at] = c.Clone()
	} else {
		s.campaigns = append(s.campaigns, c.Clone())
		slices.SortStableFunc(s.campaigns, newestFirst)
	}
	return errors.Join(s.write(c), s.trimLocked())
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
	return s.campaigns[at].Clone(), nil
}

// Delete removes one campaign, or returns [ErrNotFound].
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.indexLocked(id)
	if at < 0 {
		return ErrNotFound
	}
	s.campaigns = slices.Delete(s.campaigns, at, at+1)
	return s.removeFile(id)
}

func (s *Store) trimLocked() error {
	var problems []error
	for len(s.campaigns) > Limit {
		oldest := s.campaigns[len(s.campaigns)-1]
		s.campaigns = s.campaigns[:len(s.campaigns)-1]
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
	return slices.IndexFunc(s.campaigns, func(c Campaign) bool { return c.ID == id })
}

// path is only ever given an ID that matched idPattern.
func (s *Store) path(id string) string { return filepath.Join(s.dir, id+fileSuffix) }

func (s *Store) write(c Campaign) error {
	data, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("encode campaign %s: %w", c.ID, err)
	}
	if err = securedir.WriteFile(s.path(c.ID), data, s.trust); err != nil {
		return fmt.Errorf("write campaign %s: %w", c.ID, err)
	}
	return nil
}

func (s *Store) read(id string) (Campaign, error) {
	file, err := securedir.OpenFile(s.path(id), os.O_RDONLY, s.trust)
	if err != nil {
		return Campaign{}, fmt.Errorf("open campaign %s: %w", id, err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, MaxFileBytes+1))
	if err != nil {
		return Campaign{}, fmt.Errorf("read campaign %s: %w", id, err)
	}
	if len(data) > MaxFileBytes {
		return Campaign{}, fmt.Errorf("campaign %s is larger than %d bytes", id, MaxFileBytes)
	}
	var c Campaign
	if err = json.Unmarshal(data, &c); err != nil {
		return Campaign{}, fmt.Errorf("decode campaign %s: %w", id, err)
	}
	if c.ID != id {
		return Campaign{}, fmt.Errorf("the file of campaign %s holds campaign %q", id, c.ID)
	}
	return c, nil
}

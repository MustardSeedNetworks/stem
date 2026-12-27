// SPDX-License-Identifier: BUSL-1.1

// Package runstore keeps the runs that have ended, one JSON file each in a
// private directory, so a result outlives the daemon that measured it and is
// the same in every browser. The newest [Limit] are kept.
//
// The store holds a run's result as the bytes the daemon encoded and never
// looks inside them: what a result means belongs to the caller.
package runstore

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

const (
	// DirName is the run history's directory under the data directory.
	DirName = "runs"

	// Limit is how many runs are kept; recording one more removes the oldest.
	Limit = 500

	fileSuffix = ".json"

	// MaxFileBytes bounds what is read back for one run. A real record is a
	// few kilobytes per test.
	MaxFileBytes = 16 << 20
)

// ErrNotFound reports a run the store does not hold.
var ErrNotFound = errors.New("no such run")

// idPattern is what may name a file in the directory.
var idPattern = regexp.MustCompile(`^[a-z0-9-]{1,128}$`)

// IsFile reports whether name, inside [DirName], is what a run is stored as.
func IsFile(name string) bool {
	id, isRun := strings.CutSuffix(name, fileSuffix)
	return isRun && idPattern.MatchString(id)
}

// Run is the summary of one run: everything but its measurements.
type Run struct {
	ID       string `json:"id"`
	TestType string `json:"testType"`
	Module   string `json:"module"`
	Status   string `json:"status"`
	// Verdict is absent for a run that concluded nothing, such as a reflector.
	Verdict string `json:"verdict,omitempty"`
	Error   string `json:"error,omitempty"`
	// Failure is Error by its code, for a cause that has one.
	Failure     *i18n.Failure `json:"failure,omitempty"`
	StartedAt   time.Time     `json:"startedAt"`
	CompletedAt time.Time     `json:"completedAt"`
	DurationMs  int64         `json:"duration"`
	Interface   string        `json:"interface,omitempty"`
	Peer        string        `json:"peer,omitempty"`
	PeerPort    uint16        `json:"peerPort,omitempty"`
	// DeviceID is the device that was saved at the peer when the run started.
	DeviceID string `json:"deviceId,omitempty"`
	// Fingerprint is the certificate that each test required of the reflector before it
	// started. Without it, nothing proves which reflector answered.
	Fingerprint string `json:"fingerprint,omitempty"`
	// LinkSpeed is the speed of the link that the run paced against, and whether
	// the driver reported it or the operator entered it; absent for a reflector.
	LinkSpeed linkspeed.Speed `json:"linkSpeed,omitzero"`
	// StartedBy is the account that started the run, absent for a reflector
	// the daemon started by itself.
	StartedBy string `json:"startedBy,omitempty"`
	// APIToken is the name of the API token that request came with, if one did,
	// and APITokenID its ID: a name can be used again once its token is gone.
	APIToken    string `json:"apiToken,omitempty"`
	APITokenID  string `json:"apiTokenId,omitempty"`
	StemVersion string `json:"stemVersion"`
	StemCommit  string `json:"stemCommit"`
}

// Record is a run and its result.
type Record struct {
	Run

	Result json.RawMessage `json:"result,omitempty"`
}

type entry struct {
	run Run
	// unsaved is the whole record until it is on disk, and for good when it
	// could not be written.
	unsaved *Record
}

// Store is the runs of one data directory. It is safe for concurrent use.
type Store struct {
	dir   string
	trust securedir.Options

	mu      sync.Mutex
	entries []entry // newest first
	unread  int
}

func fileKind() storedfile.Kind { return storedfile.First(MaxFileBytes) }

// Unread is how many files in the directory were left out when it was opened: a later
// version of Stem wrote them, or they are damaged. They stay as they are.
func (s *Store) Unread() int { return s.unread }

// Dir is the directory the runs are kept in.
func (s *Store) Dir() string { return s.dir }

// Open reads the runs kept in dir, creating it if need be. The Store it
// returns always works: with an error it starts from what could be read, and a
// run it cannot write stays readable until the daemon stops. That way a
// damaged history costs the history and not the instrument.
func Open(dir string, trust securedir.Options) (*Store, error) {
	s := &Store{dir: dir, trust: trust}
	canonical, err := securedir.Canonical(dir, trust)
	if err != nil {
		return s, fmt.Errorf("run history directory: %w", err)
	}
	s.dir = canonical
	if err = securedir.Ensure(s.dir, trust); err != nil {
		return s, fmt.Errorf("run history directory: %w", err)
	}
	files, err := os.ReadDir(s.dir)
	if err != nil {
		return s, fmt.Errorf("list the run history: %w", err)
	}
	var problems []error
	for _, file := range files {
		if !IsFile(file.Name()) {
			continue
		}
		record, readErr := s.read(strings.TrimSuffix(file.Name(), fileSuffix))
		if readErr != nil {
			problems = append(problems, readErr)
			s.unread++
			continue
		}
		s.entries = append(s.entries, entry{run: record.Run})
	}
	slices.SortStableFunc(s.entries, newestFirst)
	problems = append(problems, s.trimLocked())
	return s, errors.Join(problems...)
}

func newestFirst(a, b entry) int {
	return cmp.Or(b.run.CompletedAt.Compare(a.run.CompletedAt), cmp.Compare(b.run.ID, a.run.ID))
}

// Add makes record readable at once and returns the function that writes it to
// disk, so a caller holding a lock need not wait for the disk under it. The
// write also removes the runs beyond [Limit].
func (s *Store) Add(record Record) (func() error, error) {
	if !idPattern.MatchString(record.ID) {
		return nil, fmt.Errorf("run ID %q cannot name a stored run", record.ID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.indexLocked(record.ID) >= 0 {
		return nil, fmt.Errorf("run %s is already stored", record.ID)
	}
	s.entries = append(s.entries, entry{run: record.Run, unsaved: &record})
	slices.SortStableFunc(s.entries, newestFirst)
	return func() error { return s.save(record) }, nil
}

// save holds the lock across the write, so a run deleted or trimmed meanwhile
// cannot come back as a file nothing lists.
func (s *Store) save(record Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	trimErr := s.trimLocked()
	at := s.indexLocked(record.ID)
	if at < 0 {
		return trimErr
	}
	if err := storedfile.Write(fileKind(), s.path(record.ID), record, s.trust); err != nil {
		return errors.Join(fmt.Errorf("write run %s: %w", record.ID, err), trimErr)
	}
	s.entries[at].unsaved = nil
	return trimErr
}

// List returns every run's summary, newest first.
func (s *Store) List() []Run {
	s.mu.Lock()
	defer s.mu.Unlock()
	runs := make([]Run, len(s.entries))
	for i, e := range s.entries {
		runs[i] = e.run
	}
	return runs
}

// Get returns one run with its result, or [ErrNotFound].
func (s *Store) Get(id string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.indexLocked(id)
	if at < 0 {
		return Record{}, ErrNotFound
	}
	if unsaved := s.entries[at].unsaved; unsaved != nil {
		return *unsaved, nil
	}
	return s.read(id)
}

// Delete removes one run, or returns [ErrNotFound].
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
	s.entries = slices.Delete(s.entries, at, at+1)
	return nil
}

// Clear removes every run. Runs whose file could not be removed stay listed.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.removeFromLocked(0)
}

func (s *Store) trimLocked() error {
	return s.removeFromLocked(min(Limit, len(s.entries)))
}

// removeFromLocked removes the runs from index first on, oldest last.
func (s *Store) removeFromLocked(first int) error {
	var problems []error
	kept := s.entries[:first:first]
	for _, e := range s.entries[first:] {
		if err := s.removeFile(e.run.ID); err != nil {
			problems = append(problems, err)
			kept = append(kept, e)
		}
	}
	s.entries = kept
	return errors.Join(problems...)
}

func (s *Store) removeFile(id string) error {
	if err := os.Remove(s.path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove run %s: %w", id, err)
	}
	return nil
}

func (s *Store) indexLocked(id string) int {
	return slices.IndexFunc(s.entries, func(e entry) bool { return e.run.ID == id })
}

// path is only ever given an ID that matched idPattern.
func (s *Store) path(id string) string { return filepath.Join(s.dir, id+fileSuffix) }

func (s *Store) read(id string) (Record, error) {
	record, err := storedfile.Read[Record](fileKind(), s.path(id), s.trust)
	if err != nil {
		return Record{}, fmt.Errorf("read run %s: %w", id, err)
	}
	return record, record.checkID(id)
}

func (r Record) checkID(id string) error {
	if r.ID != id {
		return fmt.Errorf("the file of run %s holds run %q", id, r.ID)
	}
	return nil
}

// CheckFile refuses what a [Store] leaves out. name is that of the file in the directory.
func CheckFile(name string, data []byte) error {
	record, err := storedfile.Decode[Record](fileKind(), name, data)
	if err != nil {
		return err
	}
	return record.checkID(strings.TrimSuffix(name, fileSuffix))
}

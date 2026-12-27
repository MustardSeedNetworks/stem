// SPDX-License-Identifier: BUSL-1.1

package pairing

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/fileformat"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

const (
	dirName      = "session"
	pairingFile  = "pairing.json"
	restoredFile = "restored"
	// MaxFileBytes bounds the file of a pairing, on either side.
	MaxFileBytes = 64 << 10
	// validity is long because nothing checks it: the test master pins this
	// exact certificate, and the pairing ends when it is replaced.
	validity = 100 * 365 * 24 * time.Hour
)

// The files of a pairing, relative to the data directory, for a backup. A restore
// that writes [File] also writes [RestoredFile] with [RestoredMark], and
// making a new code removes it.
const (
	File         = dirName + "/" + pairingFile
	RestoredFile = dirName + "/" + restoredFile
)

type restoredMark struct {
	Restored bool `json:"restored"`
}

// RestoredMark is what [RestoredFile] holds.
func RestoredMark() ([]byte, error) {
	return storedfile.Encode(fileKind(), restoredMark{Restored: true})
}

// CheckFile refuses what a [Store] refuses of [File] or of a file in [DevicesDir]. The
// error says nothing of what a damaged one holds.
func CheckFile(name string, data []byte) error {
	if name == File {
		_, err := storedfile.Decode[savedPairing](fileKind(), name, data)
		return err
	}
	_, err := storedfile.Decode[savedDevice](fileKind(), name, data)
	return err
}

// InDir reports whether name, relative to the data directory, is where pairings are
// kept.
func InDir(name string) bool { return strings.HasPrefix(name, dirName+"/") }

// ErrNotPaired means there is no pairing: it was never made, or was removed.
var ErrNotPaired = errors.New("this computer is not paired")

// errDamaged says nothing of the file, which holds a key or a secret.
var errDamaged = fmt.Errorf("%w: the saved pairing is damaged: pair again", fileformat.ErrUnreadable)

// Pairing is the reflector's half: the certificate of its session listener and
// what it needs to recognize the secret, which it does not keep.
type Pairing struct {
	Certificate tls.Certificate
	Fingerprint string
	Created     time.Time
	// MaxMbps is the most a session may ask for; 0 is no limit but the line.
	MaxMbps float64
	// Restored means the pairing came out of a backup, so another reflector may
	// answer to the same code.
	Restored bool

	secretHash [sha256.Size]byte
}

// Matches reports whether secret is this pairing's, in constant time.
func (p *Pairing) Matches(secret Secret) bool {
	got := secret.hash()
	return subtle.ConstantTimeCompare(got[:], p.secretHash[:]) == 1
}

// Store keeps a computer's half of its pairings, readable by the service account
// alone.
type Store struct {
	dataDir string
	trust   securedir.Options

	// devicesMu keeps two devices from being paired with one reflector at once.
	devicesMu sync.Mutex
}

// NewStore keeps pairings under dataDir. trust is who may own them.
func NewStore(dataDir string, trust securedir.Options) *Store {
	return &Store{dataDir: dataDir, trust: trust}
}

type savedPairing struct {
	Certificate []byte    `json:"certificate"` // PEM
	Key         []byte    `json:"key"`         // PEM
	SecretHash  []byte    `json:"secretHash"`
	Created     time.Time `json:"created"`
	MaxMbps     float64   `json:"maxMbps,omitempty"`
}

// Create makes a new certificate and secret, replacing any pairing there was,
// and returns the code to give to a test master. address is where the test
// master reaches the session listener, and maxMbps the most a session may ask for,
// or 0. The secret is in the code and nowhere
// else.
func (s *Store) Create(address string, maxMbps float64) (*Pairing, Code, error) {
	code := Code{Address: address}
	if _, err := rand.Read(code.Secret.value[:]); err != nil {
		return nil, Code{}, fmt.Errorf("make the pairing secret: %w", err)
	}
	certificate, key, err := newCertificate()
	if err != nil {
		return nil, Code{}, err
	}
	hash := code.Secret.hash()
	saved := savedPairing{
		Certificate: certificate, Key: key, SecretHash: hash[:], Created: time.Now().UTC(), MaxMbps: maxMbps,
	}
	pairing, err := saved.open()
	if err != nil {
		return nil, Code{}, err
	}
	code.Fingerprint = pairing.Fingerprint
	if _, err = code.Encode(); err != nil {
		return nil, Code{}, err
	}
	if err = errors.Join(replace(s, pairingFile, saved), s.remove(restoredFile)); err != nil {
		return nil, Code{}, err
	}
	return pairing, code, nil
}

// Load is the reflector's pairing, or [ErrNotPaired].
func (s *Store) Load() (*Pairing, error) {
	saved, err := read[savedPairing](s, pairingFile)
	if err != nil {
		return nil, err
	}
	pairing, err := saved.open()
	if err != nil {
		return nil, err
	}
	marked, err := read[restoredMark](s, restoredFile)
	if err != nil && !errors.Is(err, ErrNotPaired) {
		return nil, err
	}
	pairing.Restored = marked.Restored
	return pairing, nil
}

// Remove ends the reflector's pairing. Every copy of its code stops working.
func (s *Store) Remove() error { return s.remove(pairingFile) }

// Check refuses a pairing that no reflector could serve.
func (s savedPairing) Check() error {
	_, err := s.open()
	return err
}

func (s savedPairing) open() (*Pairing, error) {
	if s.MaxMbps < 0 || math.IsNaN(s.MaxMbps) {
		return nil, errors.New("the saved pairing is damaged: replace the pairing code")
	}
	certificate, err := tls.X509KeyPair(s.Certificate, s.Key)
	if err != nil {
		return nil, fmt.Errorf("read the session certificate: %w", err)
	}
	pairing := Pairing{
		Certificate: certificate,
		Fingerprint: httpserver.Fingerprint(certificate.Certificate[0]),
		Created:     s.Created,
		MaxMbps:     s.MaxMbps,
	}
	if copy(pairing.secretHash[:], s.SecretHash) != sha256.Size {
		return nil, errors.New("the saved pairing is damaged: replace the pairing code")
	}
	return &pairing, nil
}

func newCertificate() ([]byte, []byte, error) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("make the session key: %w", err)
	}
	const serialBits = 128
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), serialBits))
	if err != nil {
		return nil, nil, fmt.Errorf("make the session certificate: %w", err)
	}
	now := time.Now()
	template := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Stem reflector session"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(validity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	certificate, err := x509.CreateCertificate(rand.Reader, &template, &template, &private.PublicKey, private)
	if err != nil {
		return nil, nil, fmt.Errorf("make the session certificate: %w", err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return nil, nil, fmt.Errorf("make the session certificate: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), nil
}

func fileKind() storedfile.Kind { return storedfile.FirstSecret(MaxFileBytes) }

// replace writes a pairing that a person makes. One that cannot be read is kept beside it.
func replace[T any](s *Store, name string, state T) error {
	dataDir, err := securedir.Canonical(s.dataDir, s.trust)
	if err != nil {
		return fmt.Errorf("open the data directory: %w", err)
	}
	file := filepath.Join(dataDir, dirName, filepath.FromSlash(name))
	for _, dir := range slices.Compact([]string{filepath.Join(dataDir, dirName), filepath.Dir(file)}) {
		if err = securedir.Ensure(dir, s.trust); err != nil {
			return fmt.Errorf("make the session directory: %w", err)
		}
	}
	if err = storedfile.Replace(fileKind(), file, state, s.trust); err != nil {
		return fmt.Errorf("save the pairing: %w", err)
	}
	return nil
}

// read says nothing of what a damaged file holds, which is a key or a secret.
func read[T any](s *Store, name string) (T, error) {
	file := filepath.Join(s.dataDir, dirName, filepath.FromSlash(name))
	state, err := storedfile.Read[T](fileKind(), file, s.trust)
	switch {
	case err == nil:
		return state, nil
	case errors.Is(err, fs.ErrNotExist):
		return state, ErrNotPaired
	case storedfile.Damaged(err):
		return state, errDamaged
	default:
		return state, fmt.Errorf("read the pairing: %w", err)
	}
}

func (s *Store) remove(name string) error {
	dataDir, err := securedir.Canonical(s.dataDir, s.trust)
	if err != nil {
		return fmt.Errorf("open the data directory: %w", err)
	}
	err = os.Remove(filepath.Join(dataDir, dirName, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the pairing: %w", err)
	}
	return nil
}

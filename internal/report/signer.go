// SPDX-License-Identifier: BUSL-1.1

package report

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/digitorus/pdfsign"
)

// KeyRelPath is the signing key and its certificate, relative to the data
// directory.
const KeyRelPath = keyDir + "/signing.pem"

const (
	keyDir      = "report"
	maxKeyBytes = 64 << 10
	serialBits  = 127

	pemKeyType  = "PRIVATE KEY"
	pemCertType = "CERTIFICATE"

	// signerName is the certificate's subject, which a PDF reader shows as the
	// signer. It names no host: reports go to other organizations.
	signerName = "The Stem report signing key"
)

// Signer signs reports with the key this installation made for itself.
type Signer struct {
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
}

// OpenSigner reads the signing key under dataDir, and makes one if there is
// none, which it reports. A key that is there but cannot be used is an error, never replaced:
// customers know this Stem by the key's fingerprint. The caller holds the
// data directory's instance lock.
func OpenSigner(dataDir string, trust securedir.Options) (*Signer, bool, error) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, false, fmt.Errorf("resolve the data directory: %w", err)
	}
	if abs, err = securedir.Canonical(abs, trust); err != nil {
		return nil, false, fmt.Errorf("resolve the data directory: %w", err)
	}
	path := filepath.Join(abs, filepath.FromSlash(KeyRelPath))
	data, err := readKeyFile(path, trust)
	if err == nil {
		signer, parseErr := parseSigner(path, data)
		return signer, false, parseErr
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, fmt.Errorf("read the report signing key: %w", err)
	}
	signer, data, err := newSigner()
	if err != nil {
		return nil, false, fmt.Errorf("make the report signing key: %w", err)
	}
	if err = securedir.Ensure(filepath.Dir(path), trust); err != nil {
		return nil, false, fmt.Errorf("make the report key directory: %w", err)
	}
	if err = securedir.WriteFile(path, data, trust); err != nil {
		return nil, false, fmt.Errorf("save the report signing key: %w", err)
	}
	return signer, true, nil
}

func readKeyFile(path string, trust securedir.Options) ([]byte, error) {
	file, err := securedir.OpenFile(path, os.O_RDONLY, trust)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return io.ReadAll(io.LimitReader(file, maxKeyBytes))
}

func newSigner() (*Signer, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), serialBits))
	if err != nil {
		return nil, nil, err
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: signerName},
		// The key does not expire, and a host whose clock is wrong must not make
		// a certificate that starts in the future. RFC 5280 section 4.1.2.5 gives
		// this end date for "no expiry".
		NotBefore:             time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		BasicConstraintsValid: true,
		// Document signing, RFC 9336.
		UnknownExtKeyUsage: []asn1.ObjectIdentifier{{1, 3, 6, 1, 5, 5, 7, 3, 36}},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	data := pem.EncodeToMemory(&pem.Block{Type: pemKeyType, Bytes: private})
	data = append(data, pem.EncodeToMemory(&pem.Block{Type: pemCertType, Bytes: der})...)
	return &Signer{key: key, cert: cert}, data, nil
}

// CheckKey refuses the content of a key file that [OpenSigner] would refuse.
func CheckKey(data []byte) error {
	_, err := decodeSigner(data)
	return err
}

func parseSigner(path string, data []byte) (*Signer, error) {
	signer, err := decodeSigner(data)
	if err != nil {
		return nil, fmt.Errorf("the report signing key %s cannot be used: %w", path, err)
	}
	return signer, nil
}

func decodeSigner(data []byte) (*Signer, error) {
	keyBlock, rest := pem.Decode(data)
	if keyBlock == nil || keyBlock.Type != pemKeyType {
		return nil, errors.New("it holds no private key")
	}
	certBlock, _ := pem.Decode(rest)
	if certBlock == nil || certBlock.Type != pemCertType {
		return nil, errors.New("it holds no certificate")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("it holds a %T, not an ECDSA key", parsed)
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, err
	}
	if !key.PublicKey.Equal(cert.PublicKey) {
		return nil, errors.New("the certificate belongs to another key")
	}
	return &Signer{key: key, cert: cert}, nil
}

// Fingerprint identifies the signing key: the SHA-256 of its certificate, as a
// PDF reader shows it.
func (s *Signer) Fingerprint() string { return fingerprint(s.cert) }

func fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	return strings.ReplaceAll(fmt.Sprintf("% X", sum[:]), " ", ":")
}

// Sign signs an unsigned PDF. A PDF reader shows reason beside the signature.
// It uses no network: the signature carries this host's clock, not a trusted
// timestamp.
func (s *Signer) Sign(pdf []byte, reason string) ([]byte, error) {
	doc, err := pdfsign.Open(bytes.NewReader(pdf), int64(len(pdf)))
	if err != nil {
		return nil, fmt.Errorf("open the report to sign it: %w", err)
	}
	doc.Sign(s.key, s.cert).
		SignerName(signerName).
		Reason(reason).
		Digest(crypto.SHA256).
		Format(pdfsign.PAdES_B).
		Type(pdfsign.CertificationSignature).
		Permission(pdfsign.NoChanges)
	var signed bytes.Buffer
	if _, err = doc.Write(&signed); err != nil {
		return nil, fmt.Errorf("sign the report: %w", err)
	}
	return signed.Bytes(), nil
}

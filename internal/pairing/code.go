// SPDX-License-Identifier: BUSL-1.1

// Package pairing is what a test master and a reflector share so that the
// reflector acts for that test master alone (ADR-0017): a certificate that
// identifies the reflector's session listener and a secret that identifies the
// test master. Both are made together and replaced together.
package pairing

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
)

// CodePrefix is how every pairing code starts.
const CodePrefix = "stem-pair-1."

const (
	secretSize   = 32
	checksumSize = 4
	// maxAddress bounds a host name (RFC 1035) and its port.
	maxAddress = 253 + len(":65535")

	redacted = "[pairing secret]"
)

// Errors a pasted code can have. None carries any of the code.
var (
	ErrNotACode   = errors.New("this is not a Stem pairing code")
	ErrIncomplete = errors.New("the pairing code is incomplete or has a mistake in it")
)

// Secret identifies the test master. It prints as a placeholder, whatever
// prints it; [Secret.Reveal] is the only way to the value.
type Secret struct{ value [secretSize]byte }

func (Secret) String() string { return redacted }

// GoString keeps %#v from printing the value.
func (Secret) GoString() string { return redacted }

// LogValue keeps a structured log from printing the value.
func (Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalJSON keeps a response or a support bundle from carrying the value.
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }

func (s Secret) hash() [sha256.Size]byte { return sha256.Sum256(s.value[:]) }

// Code is everything a test master needs to use a reflector. The operator
// copies it once, as the string [Code.Encode] gives.
type Code struct {
	// Address is the reflector's session listener, host:port.
	Address string
	// Fingerprint is the session certificate's, in roots' form.
	Fingerprint string
	Secret      Secret
}

// Encode is the code as the operator copies it. It holds the secret, so it is
// shown once and never logged.
func (c Code) Encode() (string, error) {
	pin, err := parseFingerprint(c.Fingerprint)
	if err != nil {
		return "", err
	}
	if err = checkAddress(c.Address); err != nil {
		return "", err
	}
	body := make([]byte, 0, len(pin)+secretSize+len(c.Address)+checksumSize)
	body = append(body, pin...)
	body = append(body, c.Secret.value[:]...)
	body = append(body, c.Address...)
	body = append(body, checksum(body)...)
	return CodePrefix + base64.RawURLEncoding.EncodeToString(body), nil
}

// Decode reads a pasted code. Line breaks and spaces, which a copy can pick up,
// are ignored.
func Decode(pasted string) (Code, error) {
	compact := strings.Join(strings.Fields(pasted), "")
	encoded, ok := strings.CutPrefix(compact, CodePrefix)
	if !ok {
		return Code{}, ErrNotACode
	}
	body, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(body) <= sha256.Size+secretSize+checksumSize ||
		len(body) > sha256.Size+secretSize+maxAddress+checksumSize {
		return Code{}, ErrIncomplete
	}
	body, sum := body[:len(body)-checksumSize], body[len(body)-checksumSize:]
	if !bytes.Equal(checksum(body), sum) {
		return Code{}, ErrIncomplete
	}
	code := Code{
		Fingerprint: formatFingerprint(body[:sha256.Size]),
		Address:     string(body[sha256.Size+secretSize:]),
	}
	copy(code.Secret.value[:], body[sha256.Size:])
	if err = checkAddress(code.Address); err != nil {
		return Code{}, ErrIncomplete
	}
	return code, nil
}

// checksum catches a mistake in copying. It protects nothing: the secret does.
func checksum(body []byte) []byte {
	sum := sha256.Sum256(body)
	return sum[:checksumSize]
}

func checkAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || port == "" || len(address) > maxAddress {
		return errors.New("the reflector's address is not host:port")
	}
	for _, r := range address {
		if r <= ' ' || r > '~' {
			return errors.New("the reflector's address has a character that no address has")
		}
	}
	return nil
}

// parseFingerprint and formatFingerprint convert between roots' printed form,
// colon-separated upper-case pairs, and the digest itself.
func parseFingerprint(fingerprint string) ([]byte, error) {
	digest, err := hex.DecodeString(strings.ReplaceAll(fingerprint, ":", ""))
	if err != nil || len(digest) != sha256.Size || formatFingerprint(digest) != fingerprint {
		return nil, errors.New("the certificate fingerprint is malformed")
	}
	return digest, nil
}

func formatFingerprint(digest []byte) string {
	pairs := make([]string, len(digest))
	for i, b := range digest {
		pairs[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(pairs, ":")
}

// Reveal is the secret itself, for the one message that proves a test master
// to its reflector, inside TLS.
func (s Secret) Reveal() []byte { return s.value[:] }

// SecretFrom is the secret a test master sent. A value of the wrong length is a
// secret that matches nothing.
func SecretFrom(sent []byte) Secret {
	var s Secret
	if len(sent) == secretSize {
		copy(s.value[:], sent)
	}
	return s
}

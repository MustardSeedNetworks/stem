// SPDX-License-Identifier: BUSL-1.1

package report

import (
	"bytes"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/digitorus/pdfsign"
)

var (
	// ErrNotReport means no signature by a Stem can be read from the file.
	ErrNotReport = errors.New("the file is damaged, or is not a report signed by a Stem")

	// ErrChanged means the file is not what the Stem signed.
	ErrChanged = errors.New("the file has changed since it was signed")
)

// Signature is what a valid signature on a report says.
type Signature struct {
	// Fingerprint identifies the key that signed the report. Anyone can make a
	// key, so it means something only when it matches the Stem's own.
	Fingerprint string
	// SignedAt is the time on the signing host's clock.
	SignedAt time.Time
}

// Verify checks that pdf is byte for byte what a Stem signed.
func Verify(pdf []byte) (Signature, error) {
	doc, err := pdfsign.Open(bytes.NewReader(pdf), int64(len(pdf)))
	if err != nil {
		return Signature{}, fmt.Errorf("%w: %w", ErrNotReport, err)
	}
	// Every key is self-signed, so no chain is asked for, and nothing is
	// fetched: the certificate names no revocation service.
	check := doc.Verify().TrustSelfSigned(true).ExternalChecks(false)
	signatures := check.Signatures()
	if err = check.Err(); err != nil {
		return Signature{}, fmt.Errorf("%w: %w", ErrNotReport, err)
	}
	if len(signatures) != 1 {
		return Signature{}, fmt.Errorf("%w: it holds %d signatures", ErrNotReport, len(signatures))
	}
	signature := signatures[0]
	if signature.SignerName != signerName {
		return Signature{}, ErrNotReport
	}
	if !check.Valid() || !signature.Valid || signature.Certificate == nil {
		return Signature{}, ErrChanged
	}
	cert := signature.Certificate
	// The library trusts a self-signed certificate as it finds it, so a changed
	// one would pass under another fingerprint.
	if err = cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		return Signature{}, fmt.Errorf("%w: %w", ErrChanged, err)
	}
	if err = checkEnvelope(doc, pdf, cert); err != nil {
		return Signature{}, fmt.Errorf("%w: %w", ErrChanged, err)
	}
	return Signature{Fingerprint: fingerprint(cert), SignedAt: signature.SigningTime}, nil
}

// checkEnvelope checks the one part of the file a PDF signature cannot cover:
// the signature itself. PDF readers ignore changes to the zeros that pad it and
// to some of the fields around it, so it must be exactly what Sign writes.
func checkEnvelope(doc *pdfsign.Document, pdf []byte, cert *x509.Certificate) error {
	for signature, err := range doc.Signatures() {
		if err != nil {
			return err
		}
		contents, covered := signature.Contents(), signature.ByteRange()
		const parts = 4
		if len(covered) != parts || covered[0] != 0 || covered[2]+covered[3] != int64(len(pdf)) {
			return errors.New("the signature does not cover the whole file")
		}
		written := pdf[covered[1]:covered[2]]
		if !bytes.Equal(written, []byte("<"+hex.EncodeToString(contents)+">")) {
			return errors.New("the signature is not written as a Stem writes it")
		}
		want, rebuildErr := rebuildEnvelope(contents, cert)
		if rebuildErr != nil {
			return rebuildErr
		}
		padding, exact := bytes.CutPrefix(contents, want)
		if !exact || len(bytes.Trim(padding, "\x00")) > 0 {
			return errors.New("the signature holds more than a Stem writes")
		}
	}
	return nil
}

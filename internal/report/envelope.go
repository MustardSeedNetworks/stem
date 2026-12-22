// SPDX-License-Identifier: BUSL-1.1

package report

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
)

// The CMS SignedData of RFC 5652 section 5, as Sign writes it.
type (
	envelope struct {
		ContentType asn1.ObjectIdentifier
		Content     signedData `asn1:"explicit,tag:0"`
	}

	signedData struct {
		Version          int
		DigestAlgorithms []pkix.AlgorithmIdentifier `asn1:"set"`
		ContentInfo      contentInfo
		Certificates     asn1.RawValue
		Signers          []signerInfo `asn1:"set"`
	}

	contentInfo struct {
		ContentType asn1.ObjectIdentifier
	}

	signerInfo struct {
		Version            int
		Certificate        issuerAndSerial
		DigestAlgorithm    pkix.AlgorithmIdentifier
		Attributes         asn1.RawValue
		SignatureAlgorithm pkix.AlgorithmIdentifier
		Signature          []byte
	}

	issuerAndSerial struct {
		Issuer asn1.RawValue
		Serial *big.Int
	}
)

// rebuildEnvelope encodes the envelope Sign would have written, taking from
// contents only the parts the cryptographic check covers: the signature and
// the attributes it signs. Everything else is fixed, or comes from cert, whose
// own signature Verify checks.
func rebuildEnvelope(contents []byte, cert *x509.Certificate) ([]byte, error) {
	var read envelope
	if _, err := asn1.Unmarshal(contents, &read); err != nil {
		return nil, err
	}
	if len(read.Content.Signers) != 1 {
		return nil, asn1.StructuralError{Msg: "not one signer"}
	}
	signer := read.Content.Signers[0]
	contextSpecific := func(content []byte) asn1.RawValue {
		return asn1.RawValue{Class: asn1.ClassContextSpecific, IsCompound: true, Bytes: content}
	}
	sha256 := pkix.AlgorithmIdentifier{Algorithm: asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}}
	issuer := issuerAndSerial{Issuer: asn1.RawValue{FullBytes: cert.RawIssuer}, Serial: cert.SerialNumber}
	rebuilt := signerInfo{
		Version:            1,
		Certificate:        issuer,
		DigestAlgorithm:    sha256,
		Attributes:         contextSpecific(signer.Attributes.Bytes),
		SignatureAlgorithm: pkix.AlgorithmIdentifier{Algorithm: asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 2}},
		Signature:          signer.Signature,
	}
	return asn1.Marshal(envelope{
		ContentType: asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2},
		Content: signedData{
			Version:          1,
			DigestAlgorithms: []pkix.AlgorithmIdentifier{sha256},
			ContentInfo:      contentInfo{ContentType: asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 1}},
			Certificates:     contextSpecific(cert.Raw),
			Signers:          []signerInfo{rebuilt},
		},
	})
}

// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/MustardSeedNetworks/foundation/pkg/httpserver"
	"github.com/MustardSeedNetworks/foundation/pkg/truststore"

	"github.com/MustardSeedNetworks/stem/internal/api"
)

// trustStore is the OS trust store as install-ca uses it, and root's record of
// what it trusted. A test replaces install and uninstall, which need root and
// change the host, and points the record at a directory of its own.
type trustStore struct {
	install   func(context.Context, io.Writer, truststore.CAOptions) error
	uninstall func(context.Context, io.Writer, truststore.CAOptions) error
	record    truststore.Record
}

// hostTrustStore is the real trust store with root's record in foundation's
// root-only directory. On Windows the record is not under %ProgramData%\stem,
// which the service account can modify, so it could rename the record's
// parent; securedir refuses such a directory.
func hostTrustStore() trustStore {
	return trustStore{
		install:   truststore.InstallCA,
		uninstall: truststore.UninstallCA,
		record: truststore.Record{Dir: truststore.RecordDir(httpserver.ServiceDirNames{
			Darwin: "Stem", Linux: "stem", Windows: `Mustard Seed Networks\Stem`,
		})},
	}
}

// trustRecorded trusts the certificate the locator finds and records its
// bytes in root's record. The certificate trusted before is untrusted first,
// by root's recorded bytes, so a replaced pair (an expiry, the name-constrained
// regeneration) does not leave the old root trusted, and no file the service
// can write decides what is removed.
func (t trustStore) trustRecorded(ctx context.Context, w io.Writer, opts truststore.CAOptions) error {
	loc, err := opts.Locator.Find()
	if err != nil {
		// InstallCA reports a missing or refused certificate in full.
		return t.install(ctx, w, opts)
	}
	current, err := readCertificate(loc.CertPath)
	if err != nil {
		return err
	}
	scratch, err := os.MkdirTemp("", "stem-ca-")
	if err != nil {
		return fmt.Errorf("create a private scratch directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()

	certPath, err := writeScratchCert(scratch, "trust", current)
	if err != nil {
		return err
	}
	cert, err := truststore.ValidateCertFile(certPath)
	if err != nil {
		return fmt.Errorf("%s is not a certificate install-ca can trust: %w", loc.CertPath, err)
	}
	if err = httpserver.CheckTrustAnchor(cert, opts.Cert); err != nil {
		return fmt.Errorf("refusing to trust %s: %w\nNext step: restart the stem service so it replaces "+
			"the certificate, then run `stem install-ca` again", loc.CertPath, err)
	}
	// Fail closed: a previous trust that cannot be removed, or a record that
	// is not stem's own, stops here with the old record kept, so no root is
	// left trusted without a record to remove it by.
	if err = t.untrustRecorded(ctx, w, opts, scratch); err != nil {
		return fmt.Errorf("the certificate trusted before was not removed, so nothing was changed: %w\n"+
			"Next step: remove stem's certificate from the trust store by hand, delete %s, "+
			"then run `stem install-ca` again", err, t.record.Dir)
	}
	// Recorded before it is trusted: a record of a certificate that never got
	// trusted costs an uninstall nothing; a trust with no record is a root
	// nothing will remove.
	if err = t.record.Write(current); err != nil {
		return fmt.Errorf("root's record of the certificate could not be written, so it was not trusted: %w", err)
	}
	return t.install(ctx, w, withCertFile(opts, certPath))
}

// uninstallRecorded removes the trust root's record holds, then the record. A
// host trusted before the record existed has none; its current certificate
// is removed instead, by exact bytes.
func (t trustStore) uninstallRecorded(ctx context.Context, w io.Writer, opts truststore.CAOptions) error {
	_, _, found, err := t.record.Read(acceptStem)
	if err != nil {
		return fmt.Errorf("the trust record in %s is not stem's, so nothing was removed: %w", t.record.Dir, err)
	}
	if !found {
		return t.uninstall(ctx, w, opts)
	}
	scratch, err := os.MkdirTemp("", "stem-ca-")
	if err != nil {
		return fmt.Errorf("create a private scratch directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	if err = t.untrustRecorded(ctx, w, opts, scratch); err != nil {
		return err
	}
	return t.record.Remove()
}

// untrustRecorded removes the trust for the certificate the record holds, if
// acceptStem accepts it as stem's own; nothing is removed on the say-so of a
// record that is anything else.
func (t trustStore) untrustRecorded(ctx context.Context, w io.Writer, opts truststore.CAOptions, scratch string) error {
	recorded, _, found, err := t.record.Read(acceptStem)
	if err != nil || !found {
		return err
	}
	certPath, err := writeScratchCert(scratch, "previous", recorded)
	if err != nil {
		return err
	}
	return t.uninstall(ctx, w, withCertFile(opts, certPath))
}

// acceptStem is root's test that a recorded certificate is stem's own before
// it removes the trust for it: the daemon's common name and the shape
// foundation generates. It does not compare names with this host's, so a
// record made under an earlier hostname is still removed.
func acceptStem(cert *x509.Certificate) error {
	return httpserver.CheckSelfSignedShape(cert, api.CertOptions().CommonName)
}

func withCertFile(opts truststore.CAOptions, path string) truststore.CAOptions {
	opts.Locator.CertFile = path
	return opts
}

// readCertificate reads the certificate the locator found, through a root on
// its directory.
func readCertificate(path string) ([]byte, error) {
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("open the certificate directory: %w", err)
	}
	defer func() { _ = dir.Close() }()
	data, err := dir.ReadFile(filepath.Base(path))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return data, nil
}

// writeScratchCert puts a certificate in its own subdirectory of root's
// private scratch directory, for truststore to read by path.
func writeScratchCert(scratch, name string, certPEM []byte) (string, error) {
	dir := filepath.Join(scratch, name)
	if err := os.Mkdir(dir, scratchDirMode); err != nil {
		return "", fmt.Errorf("create scratch directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("open scratch directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	if err = root.WriteFile(httpserver.DefaultCertFileName, certPEM, scratchFileMode); err != nil {
		return "", fmt.Errorf("write scratch certificate: %w", err)
	}
	return filepath.Join(dir, httpserver.DefaultCertFileName), nil
}

// Scratch copies are root's alone.
const (
	scratchDirMode  = 0o700
	scratchFileMode = 0o600
)

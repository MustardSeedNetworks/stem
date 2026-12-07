// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/httpserver"
	"github.com/MustardSeedNetworks/foundation/pkg/truststore"

	"github.com/MustardSeedNetworks/stem/internal/api"
)

// fakeTrust records the certificate bytes each trust store call named.
type fakeTrust struct {
	installed, removed [][]byte
	failUninstall      bool
}

func (f *fakeTrust) store(t *testing.T, recordDir string) trustStore {
	t.Helper()
	read := func(opts truststore.CAOptions) []byte {
		data, err := os.ReadFile(opts.Locator.CertFile)
		if err != nil {
			t.Fatalf("trust store call named %q: %v", opts.Locator.CertFile, err)
		}
		return data
	}
	return trustStore{
		install: func(_ context.Context, _ io.Writer, opts truststore.CAOptions) error {
			f.installed = append(f.installed, read(opts))
			return nil
		},
		uninstall: func(_ context.Context, _ io.Writer, opts truststore.CAOptions) error {
			if f.failUninstall {
				return errors.New("trust store refused")
			}
			f.removed = append(f.removed, read(opts))
			return nil
		},
		record: truststore.Record{Dir: recordDir},
	}
}

// writeStemCert writes the certificate the daemon generates on this host into
// dir and returns its PEM.
func writeStemCert(t *testing.T, dir string) []byte {
	t.Helper()
	pair, err := httpserver.SelfSignedCertificate(api.CertOptions())
	if err != nil {
		t.Fatalf("generate certificate: %v", err)
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]})
	if err = os.WriteFile(filepath.Join(dir, httpserver.DefaultCertFileName), data, 0o600); err != nil {
		t.Fatalf("write certificate: %v", err)
	}
	return data
}

// recordDir is a record directory for one test, through no link (macOS's
// /var is one, which securedir rightly refuses).
func recordDir(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(base, "trust")
}

func runWith(t *testing.T, store trustStore, certDir string, args ...string) error {
	t.Helper()
	var stdout, stderr bytes.Buffer
	all := append([]string{"--cert", filepath.Join(certDir, httpserver.DefaultCertFileName)}, args...)
	return runInstallCA(all, httpserver.Locator{}, store, &stdout, &stderr)
}

// The trust store holds the bytes that were trusted, and the daemon replaces
// its pair. Removal and a re-trust must name what was trusted, by root's
// record, not what is served now.
func TestInstallCARemovesWhatItTrusted(t *testing.T) {
	uninstall := []string{"--uninstall"}
	tests := []struct {
		name        string
		replace     bool // the daemon replaces its pair between the two runs
		second      []string
		wantRemoved int
		wantRecord  bool // a record remains after the second run
	}{
		{"uninstall after the pair was replaced removes the trusted one", true, uninstall, 1, false},
		{"uninstall of an unchanged pair removes it", false, uninstall, 1, false},
		{"re-trust after the pair was replaced removes the old one first", true, nil, 1, true},
		{"re-trust of an unchanged pair replaces its own trust", false, nil, 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			first, fake, store := trustThenRun(t, tt.replace, tt.second)

			if len(fake.removed) != tt.wantRemoved {
				t.Fatalf("removed %d certificates, want %d", len(fake.removed), tt.wantRemoved)
			}
			for _, removed := range fake.removed {
				if !bytes.Equal(removed, first) {
					t.Error("removed a certificate other than the one trusted first")
				}
			}
			_, _, found, err := store.record.Read(acceptStem)
			if err != nil || found != tt.wantRecord {
				t.Errorf("record found = %v (%v), want %v", found, err, tt.wantRecord)
			}
		})
	}
}

// A previous trust that cannot be removed stops the install with the old
// record kept, so no root is left trusted without a record to remove it by.
func TestInstallCAFailsClosedWhenTheOldTrustStays(t *testing.T) {
	certDir, recordDir := privateCertDir(t), recordDir(t)
	first := writeStemCert(t, certDir)
	fake := &fakeTrust{}
	store := fake.store(t, recordDir)
	if err := runWith(t, store, certDir); err != nil {
		t.Fatalf("first install-ca: %v", err)
	}
	writeStemCert(t, certDir)
	fake.failUninstall = true
	fake.installed = nil

	if err := runWith(t, store, certDir); err == nil {
		t.Fatal("install-ca succeeded although the old trust could not be removed")
	}
	if len(fake.installed) != 0 {
		t.Error("the new certificate was trusted while the old one stayed trusted")
	}
	recorded, _, _, err := store.record.Read(acceptStem)
	if err != nil || !bytes.Equal(recorded, first) {
		t.Errorf("the record no longer names the certificate still trusted (%v)", err)
	}
}

// Only the certificate stem generates for this host is made a trusted root.
func TestInstallCARefusesAForeignCertificate(t *testing.T) {
	certDir, recordDir := privateCertDir(t), recordDir(t)
	writeSelfSignedCert(t, certDir) // a CA, but not stem's: no name constraints
	fake := &fakeTrust{}
	if err := runWith(t, fake.store(t, recordDir), certDir); err == nil {
		t.Fatal("install-ca trusted a certificate stem did not generate")
	}
	if len(fake.installed) != 0 {
		t.Error("the trust store was called")
	}
	if _, err := os.Stat(recordDir); err == nil {
		t.Error("a record was written for a certificate that was refused")
	}
}

// trustThenRun trusts the daemon's certificate, optionally replaces the pair,
// then runs install-ca again with second, recording only the second run's
// removals. It returns the first certificate's PEM.
func trustThenRun(t *testing.T, replace bool, second []string) ([]byte, *fakeTrust, trustStore) {
	t.Helper()
	certDir := privateCertDir(t)
	first := writeStemCert(t, certDir)
	fake := &fakeTrust{}
	store := fake.store(t, recordDir(t))
	if err := runWith(t, store, certDir); err != nil {
		t.Fatalf("first install-ca: %v", err)
	}
	if replace {
		writeStemCert(t, certDir)
	}
	fake.removed = nil
	if err := runWith(t, store, certDir, second...); err != nil {
		t.Fatalf("second install-ca %v: %v", second, err)
	}
	return first, fake, store
}

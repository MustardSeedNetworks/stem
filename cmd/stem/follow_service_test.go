// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
)

func TestFollowServiceEveryCommandIsDecided(t *testing.T) {
	alone := []string{
		subReflect, "web", "help", "tutorial", "glossary", "list-tests", "version",
		updateCommandName, reportCommandName, interfaceCommandName,
	}
	commands := regexp.MustCompile(`(?m)^    ([a-z][a-z-]*) {2,}`).FindAllStringSubmatch(usageText, -1)
	if len(commands) < 15 {
		t.Fatalf("found %d commands in the usage text", len(commands))
	}
	for _, command := range commands {
		name := command[1]
		if got, want := worksOnTheService([]string{name, "status"}), !slices.Contains(alone, name); got != want {
			t.Errorf("worksOnTheService(%q) = %v, want %v", name, got, want)
		}
		if worksOnTheService([]string{name, "--help"}) {
			t.Errorf("%s --help asks for the service's settings", name)
		}
	}
	if !worksOnTheService([]string{interfaceCommandName, speedAction, "Ethernet", "1000"}) {
		t.Error("interface speed asks a daemon that it does not look for where the service is")
	}
	if worksOnTheService([]string{serviceCommandName, "run"}) || worksOnTheService(nil) {
		t.Error("the service itself, or no command, follows the service")
	}
}

func TestFollowService(t *testing.T) {
	const packaged = ""
	root := t.TempDir()
	moved, movedCerts, own := filepath.Join(root, "moved"), filepath.Join(root, "keys"), filepath.Join(root, "own")
	for name, tt := range map[string]struct {
		command         string
		data, certs     string
		settings        []string
		wantData, wantC string
	}{
		"moved":                    {"backup", "", "", []string{"STEM_DATA_DIR=" + moved}, moved, filepath.Join(moved, "certs")},
		"moved with certificates":  {"license", "", "", []string{"STEM_DATA_DIR=" + moved, "STEM_TLS_CERTS_DIR=" + movedCerts}, moved, movedCerts},
		"only the certificates":    {"install-ca", "", "", []string{"STEM_TLS_CERTS_DIR=" + movedCerts}, packaged, movedCerts},
		"the caller names another": {"setup", own, "", []string{"STEM_DATA_DIR=" + moved}, own, ""},
		"the caller's certificate": {"install-ca", "", own, []string{"STEM_DATA_DIR=" + moved}, moved, own},
		"not moved":                {"status", "", "", nil, packaged, ""},
		"another command":          {"web", "", "", []string{"STEM_DATA_DIR=" + moved}, packaged, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(dataDirEnv, tt.data)
			t.Setenv(certsDirEnv, tt.certs)
			t.Setenv(certFileEnv, "")
			t.Setenv(keyFileEnv, "")
			settings := func(service string) ([]string, error) {
				if service != daemonconn.WindowsServiceName {
					t.Errorf("asked for %q", service)
				}
				return tt.settings, nil
			}
			if err := followService([]string{tt.command}, settings, t.Output()); err != nil {
				t.Fatal(err)
			}
			want := tt.wantData
			if want == packaged {
				want = daemonconn.PackagedDataDir()
			}
			if got := daemonconn.ServiceDataDir(); got != want {
				t.Errorf("data directory = %q, want %q", got, want)
			}
			if got := api.CertLocator().Resolve().Dir; tt.wantC != "" && got != tt.wantC {
				t.Errorf("certificate directory = %q, want %q", got, tt.wantC)
			}
		})
	}
}

func TestFollowServiceTakesBothCertificateFilesOrNeither(t *testing.T) {
	pair := []string{"STEM_DATA_DIR=/moved", "STEM_TLS_CERT=/site.crt", "STEM_TLS_KEY=/site.key"}
	for name, tt := range map[string]struct {
		cert, key, certs  string
		settings          []string
		wantCert, wantKey string
	}{
		"the service's":                        {"", "", "", pair, "/site.crt", "/site.key"},
		"the caller's":                         {"/own.crt", "/own.key", "", pair, "/own.crt", "/own.key"},
		"the caller names one of them":         {"/own.crt", "", "", pair, "/own.crt", ""},
		"the caller names a directory":         {"", "", "/own", pair, "", ""},
		"the service has one, which is unused": {"", "", "", pair[:2], "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(dataDirEnv, "")
			t.Setenv(certsDirEnv, tt.certs)
			t.Setenv(certFileEnv, tt.cert)
			t.Setenv(keyFileEnv, tt.key)
			settings := func(string) ([]string, error) { return tt.settings, nil }
			if err := followService([]string{"install-ca"}, settings, t.Output()); err != nil {
				t.Fatal(err)
			}
			if cert, key := os.Getenv(certFileEnv), os.Getenv(keyFileEnv); cert != tt.wantCert || key != tt.wantKey {
				t.Errorf("certificate %q and key %q, want %q and %q", cert, key, tt.wantCert, tt.wantKey)
			}
		})
	}
}

func TestFollowServiceThatCannotBeAsked(t *testing.T) {
	broken := errors.New("wrong type")
	ask := func(string) ([]string, error) { return nil, broken }
	for command, code := range map[string]int{"backup": exitError, "setup": exitError, "status": statusError} {
		t.Setenv(dataDirEnv, "")
		err := followService([]string{command}, ask, t.Output())
		if !errors.Is(err, broken) || exitCodeOf(err) != code {
			t.Errorf("%s: %v (exit %d), want it refused with %d", command, err, exitCodeOf(err), code)
		}
	}
	for _, args := range [][]string{{"service", "uninstall"}, {"support-bundle"}} {
		var stderr bytes.Buffer
		err := followService(args, ask, &stderr)
		if err != nil || !bytes.Contains(stderr.Bytes(), []byte("wrong type")) {
			t.Errorf("%v: %v, printed %q; want it to go on with a warning", args, err, &stderr)
		}
	}
	t.Setenv(dataDirEnv, t.TempDir())
	if err := followService([]string{"backup"}, ask, t.Output()); err != nil {
		t.Errorf("a caller who names the directory: %v", err)
	}
}

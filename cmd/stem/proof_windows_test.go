//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/instance"
	"github.com/MustardSeedNetworks/roots/pkg/release"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/update"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

// proofRelease offers newer as the release tag, and older as v98.0.0 to go back to.
type proofRelease struct{ tag, older, newer string }

func (p proofRelease) Latest(context.Context) (string, error) { return p.tag, nil }

func (p proofRelease) Open(context.Context, string, string) (io.ReadCloser, error) {
	return nil, errors.New("not used")
}

func (p proofRelease) Fetch(_ context.Context, _ release.Source, tag, asset, dir string) (string, error) {
	msi := p.newer
	if tag == "v98.0.0" {
		msi = p.older
	}
	if strings.HasSuffix(asset, ".zip") { // Stem updates an MSI install from the zip (D-STEM-185)
		msi = strings.TrimSuffix(msi, ".msi") + ".zip"
	}
	data, err := os.ReadFile(msi)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	return filepath.Join(dir, asset), root.WriteFile(asset, data, 0o600)
}

func (p proofRelease) Verify(string, string, string) error { return nil }

func proofFolder(t *testing.T, id *windows.KNOWNFOLDERID) string {
	t.Helper()
	dir, err := windows.KnownFolderPath(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func proofRun(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(context.WithoutCancel(t.Context()), name, args...).CombinedOutput()
	if err != nil {
		t.Errorf("%s %q: %v: %s", name, args, err, out)
	}
	return string(out)
}

func proofSecure(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	proofRun(t, "icacls.exe", dir, "/inheritance:r",
		"/grant", "*S-1-5-18:(OI)(CI)F", "/grant", "*S-1-5-32-544:(OI)(CI)F")
	proofRun(t, "icacls.exe", dir, "/setowner", "*S-1-5-32-544", "/T")
}

// proofCertificate writes c.pem and k.pem into dir.
func proofCertificate(t *testing.T, dir string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "own"}, DNSNames: []string{"own.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, private.Public(), private)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	for name, block := range map[string]*pem.Block{
		"c.pem": {Type: "CERTIFICATE", Bytes: der}, "k.pem": {Type: "PRIVATE KEY", Bytes: keyDER},
	} {
		if err = os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// proofTree names every file below dir, with its content's size and time.
func proofTree(t *testing.T, dir string) []string {
	t.Helper()
	var all []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		all = append(all, path+" "+info.ModTime().Format(time.RFC3339Nano))
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return all
}

// A real update, with the certificate and the data directory set for the service
// alone: dist/older.msi is this build as 98.0.0 and dist/newer.msi as 99.0.0.
func TestProofServiceSettings(t *testing.T) {
	older, olderErr := filepath.Abs("../../dist/older.msi")
	newer, newerErr := filepath.Abs("../../dist/newer.msi")
	if olderErr != nil || newerErr != nil {
		t.Fatal(olderErr, newerErr)
	}
	if _, err := os.Stat(newer); err != nil {
		t.Skip("no packages")
	}
	if err := securedir.OwnFilesAsAdministrators(); err != nil { // as main does
		t.Fatal(err)
	}
	p := proofProduct(t)
	p.older, p.newer = older, newer
	p.exe = filepath.Join(
		proofFolder(t, windows.FOLDERID_ProgramFiles), "Stem", p.product.Name+".exe",
	)
	proofRun(t, "msiexec.exe", "/i", older, "/qn", "/norestart", "FIREWALL=0", "TRUSTCERT=0")
	p.waitForFirstStart(t)
	p.control(t, "Stop-Service")
	p.giveItsOwnPlace(t)
	p.control(t, "Start-Service")
	p.runs(t, "before", "98.0.0")
	packaged := proofTree(t, p.packaged)

	// The package says 99.0.0, so an update that wants 99.0.1 is undone.
	if err := p.install(t, "v99.0.1"); !errors.Is(err, update.ErrRolledBack) {
		t.Errorf("an update that has to be undone = %v", err)
	}
	p.runs(t, "undone, service was running", "98.0.0")

	p.control(t, "Stop-Service")
	if err := p.install(t, "v99.0.1"); !errors.Is(err, update.ErrRolledBack) {
		t.Errorf("an update that has to be undone, with the service stopped = %v", err)
	}
	p.is(t, "undone, service was stopped", "Stopped")
	p.control(t, "Start-Service")
	p.runs(t, "undone, service was stopped", "98.0.0")

	p.control(t, "Stop-Service")
	p.scheduled(t, "stopped")
	p.is(t, "scheduled, service was stopped", "Stopped")
	p.control(t, "Start-Service")
	p.runs(t, "scheduled, service was stopped", "98.0.0")

	p.control(t, "Set-Service -StartupType Disabled -Name")
	p.scheduled(t, "disabled")
	if err := p.install(t, "v99.0.0"); !errors.Is(err, update.ErrServiceDisabled) {
		t.Errorf("the update with the service disabled: %v", err)
	}
	p.runs(t, "refused, service was disabled", "98.0.0")
	p.control(t, "Stop-Service")
	proofRun(t, "sc.exe", "config", p.product.WindowsService, "start=", "auto") // as the message says

	if err := p.install(t, "v99.0.0"); err != nil {
		t.Errorf("the update with the service stopped: %v", err)
	}
	p.is(t, "updated, service was stopped", "Running")
	p.runs(t, "updated, service was stopped", "99.0.0")
	// The package registers the service anew and starts it, before the update gives it
	// its settings back.
	t.Logf("the package's own directory:\nbefore %q\nafter  %q", packaged, proofTree(t, p.packaged))
}

func (p *proofed) control(t *testing.T, verb string) {
	t.Helper()
	proofRun(t, "powershell.exe", "-NoProfile", "-Command", verb+" "+p.product.WindowsService)
}

func (p *proofed) is(t *testing.T, when, want string) {
	t.Helper()
	got := strings.TrimSpace(proofRun(t, "powershell.exe", "-NoProfile", "-Command", "(Get-Service "+p.product.WindowsService+").Status"))
	t.Logf("%s: the service is %s", when, got)
	if got != want {
		t.Errorf("%s: the service is %s, want %s", when, got, want)
	}
}

func (p *proofed) marker() string { return filepath.Join(p.moved, "marker.txt") }

// giveItsOwnPlace sets a certificate and a data directory for the service alone.
func (p *proofed) giveItsOwnPlace(t *testing.T) {
	t.Helper()
	root := filepath.Join(proofFolder(t, windows.FOLDERID_ProgramData), "OwnPlace")
	certs := filepath.Join(root, "certs")
	proofSecure(t, root)
	proofSecure(t, certs)
	p.moved = p.data(root)
	if p.moved != p.packaged {
		proofSecure(t, p.moved)
	}
	proofCertificate(t, certs)
	if err := os.WriteFile(p.marker(), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p.prepare != nil {
		p.prepare(t, p.moved)
	}
	proofRun(t, "icacls.exe", root, "/setowner", "*S-1-5-32-544", "/T")
	registered, err := registry.OpenKey(
		registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+p.product.WindowsService, registry.SET_VALUE,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer registered.Close()
	own := p.environment(p.moved, filepath.Join(certs, "c.pem"), filepath.Join(certs, "k.pem"))
	if err = registered.SetStringsValue("Environment", own); err != nil {
		t.Fatal(err)
	}
}

// runs checks which version runs, and that it runs on the service's own directory.
func (p *proofed) runs(t *testing.T, when, version string) {
	t.Helper()
	dir := p.lockDir(p.moved)
	// The pin fails: only what the service recorded counts.
	health := update.ServiceHealth(dir, func() (string, error) { return "", errors.New("no certificate recorded") })
	says := health(t.Context(), version)
	for end := time.Now().Add(90 * time.Second); says != nil && time.Now().Before(end); time.Sleep(time.Second) {
		says = health(t.Context(), version)
	}
	holder, _, _ := instance.Probe(dir)
	kept, readErr := os.ReadFile(p.marker())
	t.Logf("%s: %s runs in %s (%v), certificate %.23s..., marker %q",
		when, version, p.moved, says, holder.Certificate, kept)
	if says != nil || readErr != nil || !strings.Contains(proofRun(t, p.exe, "version"), version) {
		t.Errorf("%s: %v, %v", when, says, readErr)
	}
}

// install runs the product's own update command on the package newer, which it is
// told is the release tag.
func (p *proofed) install(t *testing.T, tag string) error { return p.update(t, tag, update.Args{}) }

// scheduled is the daily task's run in automatic mode, which has to do nothing.
func (p *proofed) scheduled(t *testing.T, when string) {
	t.Helper()
	path := filepath.Join(p.moved, "update-status.json")
	before, _ := os.ReadFile(path)
	if err := update.SaveSettings(p.moved, update.Settings{Mode: update.ModeAutomatic}); err != nil {
		t.Fatal(err)
	}
	if err := p.update(t, "v99.0.0", update.Args{Scheduled: true}); err != nil {
		t.Errorf("scheduled, service %s: %v", when, err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Errorf("scheduled, service %s: the status is now %s", when, after)
	}
}

func (p *proofed) update(t *testing.T, tag string, args update.Args) error {
	t.Helper()
	var out bytes.Buffer
	cli, err := p.cli(&out, "98.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(cli.DataDir, p.moved) || cli.Blocked != nil {
		t.Fatalf("the update works on %s (%v), want %s", cli.DataDir, cli.Blocked, p.moved)
	}
	cli.SetupComplete = func() (bool, error) { return true, nil }
	extend := cli.Extend
	cli.Extend = func(ctx context.Context, u *update.Updater) func() error {
		method, detectErr := update.Detect(ctx, update.ExecRunner, p.product, "windows", p.exe, "98.0.0")
		if detectErr != nil {
			t.Fatal(detectErr)
		}
		if method.Name() != "msi" {
			t.Errorf("the update runs with method %s, want msi", method.Name())
		}
		u.Method, u.Health = method, cli.DaemonHealth
		u.Source, u.Verifier = proofRelease{tag, p.older, p.newer}, proofRelease{tag, p.older, p.newer}
		if extend != nil {
			return extend(ctx, u)
		}
		return func() error { return nil }
	}
	err = cli.Run(t.Context(), args)
	status, _ := os.ReadFile(filepath.Join(p.moved, "update-status.json"))
	t.Logf("update to %s with method msi: %v\n%s\n%s", tag, err, out.String(), status)
	return err
}

// waitForFirstStart waits until the service that the package started has made
// its files.
func (p *proofed) waitForFirstStart(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
		holder, held, err := instance.Probe(p.lockDir(p.packaged))
		if err == nil && held && holder.Certificate != "" {
			return
		}
	}
	t.Error("the installed service recorded no certificate")
}

type proofed struct {
	older, newer, exe string
	moved             string // the service's own data directory
	product           update.Product
	packaged          string // the data directory of a plain install
	data              func(root string) string
	prepare           func(t *testing.T, data string)
	environment       func(data, cert, key string) []string
	lockDir           func(data string) string
	cli               func(out io.Writer, running string) (update.CLI, error)
}

func proofProduct(t *testing.T) *proofed {
	t.Helper()
	return &proofed{
		product:  updatepolicy.Product(),
		packaged: filepath.Join(proofFolder(t, windows.FOLDERID_ProgramData), "stem"),
		data:     func(root string) string { return filepath.Join(root, "data") },
		environment: func(data, cert, key string) []string {
			return []string{"STEM_DATA_DIR=" + data, "STEM_TLS_CERT=" + cert, "STEM_TLS_KEY=" + key}
		},
		lockDir: func(data string) string { return data },
		cli: func(out io.Writer, running string) (update.CLI, error) {
			if err := checkServiceDataDir([]string{updateCommandName}); err != nil { // as main does
				return update.CLI{}, err
			}
			cli, err := updateCLI(out)
			cli.Running = running
			return cli, err
		},
	}
}

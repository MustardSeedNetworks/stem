// SPDX-License-Identifier: BUSL-1.1

package support_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

// Each sentinel is planted in a place the bundle reads or could be tempted to
// read; none may appear anywhere in the decompressed archive.
func sentinels() map[string]string {
	return map[string]string{
		"password hash":   "SENTINEL-PASSWORD-HASH-7f3a",
		"administrator":   "SENTINEL-ADMIN-NAME-91bc",
		"descriptor":      "SENTINEL-DAEMON-TOKEN-22de",
		"licence file":    "MSN1.SENTINELLICENSEPAYLOAD.SENTINELLICENSESIG",
		"first-run token": "SENTINEL-SETUP-TOKEN-5a5a",
		"recovery token":  "SENTINEL-RECOVERY-TOKEN-6b6b",
		"private key":     "SENTINEL-PRIVATE-KEY-BYTES-0c0c",
		"environment":     "SENTINEL-JWT-SECRET-1d1d",
		"env password":    "SENTINEL-ENV-PASSWORD-2e2e",
		"pairing key":     "SENTINEL-PAIRING-KEY-7c7c",
		"pairing secret":  "SENTINEL-PAIRING-SECRET-8d8d",
		"device secret":   "SENTINEL-DEVICE-SECRET-9e9e",
		"update source":   "SENTINEL-MIRROR-PASSWORD-3e3e",
		"log value":       "SENTINEL-ONLY-IN-THE-LOG-4f4f",
	}
}

func bundleDataDir(t *testing.T) string {
	t.Helper()
	s := sentinels()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"auth/credentials.sealed": "MSNCRED sealed " + s["administrator"] + " " + s["password hash"],
		"auth/credential.key":     `{"version":1,"current":{"key":"` + s["private key"] + `"}}`,
		"reflector.json":          `{"interface":"eth0","profile":"netally"}`,
		"update.json":             `{"automatic":true,"source":"https://deploy:` + s["update source"] + `@mirror.example/stem"}`,
		"cli/daemon.json":         `{"url":"https://127.0.0.1:8444","token":"` + s["descriptor"] + `","tlsFingerprint":"AB:CD"}`,
		".license":                s["licence file"] + "\n",
		"setup/setup-code":        s["first-run token"],
		"recovery/recovery-token": s["recovery token"],
		"certs/server.crt":        "-----BEGIN CERTIFICATE-----\nPUBLIC\n-----END CERTIFICATE-----\n",
		"certs/server.key":        "-----BEGIN PRIVATE KEY-----\n" + s["private key"] + "\n-----END PRIVATE KEY-----\n",
		"session/pairing.json":    `{"key":"` + s["pairing key"] + `"}`,
		"session/reflector.json":  `{"secret":"` + s["pairing secret"] + `"}`,

		"session/devices/OSLO1.json": `{"secret":"` + s["device secret"] + `"}`,
		"stem.db":                    "a file that is not on the allow-list",
	})
	return dir
}

func unpack(t *testing.T, archive []byte) map[string]string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for tr := tar.NewReader(gz); ; {
		header, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			return files
		}
		if nextErr != nil {
			t.Fatal(nextErr)
		}
		body, readErr := io.ReadAll(tr)
		if readErr != nil {
			t.Fatal(readErr)
		}
		files[header.Name] = string(body)
	}
}

func TestBundleCarriesNoCredential(t *testing.T) {
	s := sentinels()
	dir := bundleDataDir(t)
	log := strings.Join([]string{
		`{"level":"info","message":"started","component":"api"}`,
		`{"level":"warn","message":"retry","password":"` + s["log value"] + `"}`,
		"token=" + s["descriptor"],
		"Authorization: Bearer " + s["descriptor"],
		"jwt secret is " + s["environment"] + ", the account's " + s["env password"],
		"licence " + s["licence file"],
		"device " + s["device secret"],
		"setup " + s["first-run token"] + " recovery " + s["recovery token"],
		"mirror https://deploy:" + s["update source"] + "@mirror.example/stem",
	}, "\n")
	status := `{"state":"running","detail":"` + s["descriptor"] + `"}`

	var archive bytes.Buffer
	err := support.WriteBundle(support.BundleOptions{
		DataDir: dir,
		Log:     []byte(log),
		Status:  []byte(status),
		Environment: []string{
			"STEM_JWT_SECRET=" + s["environment"], "STEM_AUTH_PASSWORD=" + s["env password"],
			"STEM_LOG_LEVEL=debug", "HOME=/root",
		},
		Now: restoreTime(),
	}, &archive)
	if err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}

	files := unpack(t, archive.Bytes())
	var everything strings.Builder
	for name, body := range files {
		everything.WriteString(name + "\n" + body + "\n")
	}
	for what, sentinel := range s {
		if strings.Contains(everything.String(), sentinel) {
			t.Errorf("the bundle carries the %s (%q)", what, sentinel)
		}
	}

	for _, want := range []string{
		"manifest.json", "environment.txt", "status.json", "logs/stem.log",
		"state/reflector.json", "state/update.json", "state/cli/daemon.json",
	} {
		if _, ok := files[want]; !ok {
			t.Errorf("the bundle lacks %s; has %v", want, keys(files))
		}
	}
	for name := range files {
		unlisted := []string{"setup", "recovery", "license", "certs", "session", "stem.db", "auth"}
		if slices.ContainsFunc(unlisted, func(part string) bool { return strings.Contains(name, part) }) {
			t.Errorf("the bundle carries a file that is not on the allow-list: %s", name)
		}
	}

	requireManifestLists(t, files["manifest.json"], "auth/credentials.sealed", "auth/credential.key")
	if !strings.Contains(files["state/reflector.json"], "netally") {
		t.Error("a settings file with no credential in it was altered")
	}
	if !strings.Contains(files["logs/stem.log"], `"message":"started"`) {
		t.Error("the log lost an ordinary line")
	}
	if got := files["environment.txt"]; !strings.Contains(got, "STEM_LOG_LEVEL=debug") ||
		!strings.Contains(got, "STEM_JWT_SECRET (set)") || !strings.Contains(got, "STEM_AUTH_PASSWORD (set)") ||
		strings.Contains(got, "HOME") {
		t.Errorf("environment.txt = %q", got)
	}
}

// Whatever wrote a device's secret to the log, and however, the bundle does not
// carry it. The words around it name no credential, so only its value or shape can
// give it away to the scrubber.
func TestBundleCarriesNoDeviceSecretInAnyForm(t *testing.T) {
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	dir := realTempDir(t)
	_, code, err := pairing.NewStore(realTempDir(t), trust).Create("192.0.2.10:3842", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = pairing.NewStore(dir, trust).SaveDevice("OSLO1", code); err != nil {
		t.Fatal(err)
	}
	encoded, err := code.Encode()
	if err != nil {
		t.Fatal(err)
	}
	forms := secretForms(code.Secret.Reveal())
	forms["pairing code"] = encoded
	for name, form := range forms {
		t.Run(name, func(t *testing.T) { requireScrubbed(t, dir, form) })
	}
}

// The same holds for the setup code and the recovery token while they are valid,
// also when somebody typed one without its dashes.
func TestBundleCarriesNoOneTimeCodeInAnyForm(t *testing.T) {
	dir := t.TempDir()
	codes := map[string]string{
		"setup/setup-code": "ABCDE-FGHJK-23456-MNPQR", "recovery/recovery-token": "STUVW-XYZ23-45678-9ABCD",
	}
	files := map[string]string{}
	for name, code := range codes {
		files[name] = code + "\n"
	}
	writeTree(t, dir, files)
	for file, code := range codes {
		forms := secretForms([]byte(code))
		forms["no dashes"] = strings.ReplaceAll(code, "-", "")
		for name, form := range forms {
			t.Run(file+" "+name, func(t *testing.T) { requireScrubbed(t, dir, form) })
		}
	}
}

func TestBundleSaysWhichCodeItCouldNotRead(t *testing.T) {
	unreadable := unreadableIn(t, map[string]string{"setup/setup-code/a-directory-in-its-place": ""})
	if len(unreadable) != 1 || !strings.Contains(unreadable[0], "setup-code") {
		t.Errorf("unreadable = %q", unreadable)
	}
}

// One damaged pairing is named, without its content, and the intact one is not.
func TestBundleSaysWhichPairingItCouldNotRead(t *testing.T) {
	const secret = "damaged-pairing-secret"
	unreadable := unreadableIn(t, map[string]string{
		"session/devices/OSLO1.json":  `{"secret":"` + secret,
		"session/devices/BERGEN.json": `{"secret":"intact-pairing-secret"}`,
	})
	if len(unreadable) != 1 || !strings.HasPrefix(unreadable[0], "session/devices/OSLO1.json: ") {
		t.Errorf("unreadable = %q", unreadable)
	}
	if strings.Contains(strings.Join(unreadable, "\n"), secret) {
		t.Errorf("SECURITY: the manifest carries the damaged pairing: %q", unreadable)
	}
}

// unreadableIn returns what the manifest of a bundle of files says it could not read.
func unreadableIn(t *testing.T, files map[string]string) []string {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, files)
	var archive bytes.Buffer
	if err := support.WriteBundle(support.BundleOptions{DataDir: dir, Now: restoreTime()}, &archive); err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Unreadable []string `json:"unreadable"`
	}
	if err := json.Unmarshal([]byte(unpack(t, archive.Bytes())["manifest.json"]), &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest.Unreadable
}

// The harmless lines of a log and the fields of a status stay as they are.
func TestBundleKeepsWhatIsNoCredential(t *testing.T) {
	log := strings.Join([]string{
		"commit aaebd8f2c1d3e4f5061728394a5b6c7d8e9f0a1b", "mac aa:bb:cc:dd:ee:ff",
		"run 8f6f8712-bdd4-4ad7-a5b7-91f4d543dcd1", "frames=1518 rate=99.5 peer=192.0.2.10:3842",
	}, "\n")
	const status = `{"state":"running","version":"0.90.0","port":8444,"reachable":true}`
	var archive bytes.Buffer
	if err := support.WriteBundle(support.BundleOptions{
		DataDir: bundleDataDir(t), Log: []byte(log), Status: []byte(status), Now: restoreTime(),
	}, &archive); err != nil {
		t.Fatal(err)
	}
	files := unpack(t, archive.Bytes())
	if got := files["logs/stem.log"]; got != log {
		t.Errorf("the log became %q", got)
	}
	var got, want map[string]any
	if err := json.Unmarshal([]byte(files["status.json"]), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(status), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("status.json became %s", files["status.json"])
	}
}

// secretForms are the ways a log line can hold a secret without naming it.
func secretForms(raw []byte) map[string]string {
	return map[string]string{
		"bytes":              string(raw),
		"quoted":             fmt.Sprintf("%q", raw),
		"base64":             base64.StdEncoding.EncodeToString(raw),
		"base64, no padding": base64.RawStdEncoding.EncodeToString(raw),
		"base64url":          base64.RawURLEncoding.EncodeToString(raw),
		"base64url, padded":  base64.URLEncoding.EncodeToString(raw),
		"hex":                hex.EncodeToString(raw),
		"upper-case hex":     fmt.Sprintf("%X", raw),
		"numbers":            fmt.Sprintf("%d", raw),
		"JSON numbers":       strings.ReplaceAll(fmt.Sprintf("%d", raw), " ", ","),
	}
}

// requireScrubbed makes a bundle whose log and status hold form, and an API token
// in the log, and fails if either is in it.
func requireScrubbed(t *testing.T, dir, form string) {
	t.Helper()
	const apiToken = apitoken.Prefix + "0123456789abcdefABCDEF"
	text := "seen " + form + " here"
	var archive bytes.Buffer
	if err := support.WriteBundle(support.BundleOptions{
		DataDir: dir, Log: []byte(text + "\nand " + apiToken), Status: []byte(text), Now: restoreTime(),
	}, &archive); err != nil {
		t.Fatal(err)
	}
	files := unpack(t, archive.Bytes())
	for file, body := range files {
		if strings.Contains(body, strings.Trim(form, `"[]=`)) || strings.Contains(body, apiToken) {
			t.Errorf("SECURITY: %s: %q", file, body)
		}
	}
	if log := files["logs/stem.log"]; !strings.HasPrefix(log, "seen ") {
		t.Errorf("the log lost its other words: %q", log)
	}
}

// A credential that a log line cut short, or that sits in JSON inside JSON, is
// still found.
func TestBundleFindsACredentialInDamagedText(t *testing.T) {
	const token = apitoken.Prefix + "0123456789abcdef"
	const code = pairing.CodePrefix + "AbCdEf-gh_0123456789"
	for name, line := range map[string]string{
		"a token cut short":              token[:len(token)-9],
		"a pairing code cut short":       code[:len(code)-9],
		"a pairing code in escaped JSON": `{"message":"sent {\"value\":\"` + code + `\"} to 192.0.2.1"}`,
		"a token in twice-escaped JSON":  `{"message":"{\\\"value\\\":\\\"` + token + `\\\"}"}`,
	} {
		t.Run(name, func(t *testing.T) {
			var archive bytes.Buffer
			if err := support.WriteBundle(support.BundleOptions{
				DataDir: realTempDir(t), Log: []byte("first\n" + line + "\nlast\n"), Now: restoreTime(),
			}, &archive); err != nil {
				t.Fatal(err)
			}
			log := unpack(t, archive.Bytes())["logs/stem.log"]
			if strings.Contains(log, "0123") || strings.Contains(log, "AbCd") {
				t.Errorf("SECURITY: %q", log)
			}
			if !strings.HasPrefix(log, "first\n") || !strings.HasSuffix(log, "\nlast\n") {
				t.Errorf("the log lost other lines: %q", log)
			}
		})
	}
}

func TestBundleManifestInventoriesWithoutReading(t *testing.T) {
	dir := bundleDataDir(t)

	var archive bytes.Buffer
	if err := support.WriteBundle(support.BundleOptions{DataDir: dir, Now: restoreTime()}, &archive); err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}
	var summary struct {
		CollectedAt  string   `json:"collectedAt"`
		Certificates []string `json:"certificates"`
		StateFiles   []struct {
			Name string `json:"name"`
		} `json:"stateFiles"`
		PairedDevices int               `json:"pairedDevices"`
		Version       map[string]string `json:"version"`
	}
	if err := json.Unmarshal([]byte(unpack(t, archive.Bytes())["manifest.json"]), &summary); err != nil {
		t.Fatal(err)
	}

	if summary.CollectedAt != "2026-11-21T09:00:00Z" {
		t.Errorf("collectedAt = %q", summary.CollectedAt)
	}
	if summary.PairedDevices != 1 {
		t.Errorf("pairedDevices = %d, want 1", summary.PairedDevices)
	}
	if strings.Join(summary.Certificates, ",") != "server.crt,server.key" {
		t.Errorf("certificates = %v", summary.Certificates)
	}
	var inventoried []string
	for _, entry := range summary.StateFiles {
		inventoried = append(inventoried, entry.Name)
	}
	if !strings.Contains(strings.Join(inventoried, ","), "setup/setup-code") {
		t.Errorf("the inventory does not list the first-run token by name: %v", inventoried)
	}
	if summary.Version["version"] == "" {
		t.Error("the manifest carries no version")
	}
}

func TestBundleSurvivesAnUnreadableDataDirectory(t *testing.T) {
	var archive bytes.Buffer
	missing := filepath.Join(t.TempDir(), "missing")
	if err := support.WriteBundle(support.BundleOptions{DataDir: missing, Now: restoreTime()}, &archive); err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}
	if got := unpack(t, archive.Bytes())["manifest.json"]; !strings.Contains(got, "unreadable") {
		t.Errorf("the manifest does not say the data directory was unreadable: %s", got)
	}
}

func TestBundleDoesNotCarryAFileThatIsNotJSON(t *testing.T) {
	s := sentinels()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"reflector.json": "password=" + s["password hash"]})

	var archive bytes.Buffer
	if err := support.WriteBundle(support.BundleOptions{DataDir: dir, Now: restoreTime()}, &archive); err != nil {
		t.Fatalf("WriteBundle: %v", err)
	}
	files := unpack(t, archive.Bytes())
	if _, carried := files["state/reflector.json"]; carried {
		t.Error("a settings file that does not parse was carried")
	}
	if got := files["manifest.json"]; strings.Contains(got, s["password hash"]) ||
		!strings.Contains(got, "reflector.json") {
		t.Errorf("manifest = %s", got)
	}
	_ = os.Remove(dir)
}

func requireManifestLists(t *testing.T, manifest string, names ...string) {
	t.Helper()
	for _, name := range names {
		if !strings.Contains(manifest, name) {
			t.Errorf("the manifest does not list %s by name and size", name)
		}
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

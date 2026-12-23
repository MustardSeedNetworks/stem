// SPDX-License-Identifier: BUSL-1.1

package report_test

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/report"
)

const spanish = "Ñandú y pingüino: ¿acción? ¡Sí! áéíóú ÁÉÍÓÚ üÜ ñ ≤ ≥ − × ÷ µs %"

func sampleDocument() report.Document {
	return report.Document{
		Title:   "Informe de medición",
		Creator: "The Stem",
		Created: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC),
		Sections: []report.Section{{
			Heading:    "Resultado",
			Fields:     []report.Field{{Label: "Pérdida de tramas", Value: "0,01 %"}},
			Paragraphs: []string{spanish},
		}},
		PageLabel: func(page, pages int) string { return fmt.Sprintf("Página %d de %d", page, pages) },
		Footer:    "Firmado por el Stem que hizo la prueba",
	}
}

func dataDir(t *testing.T) (string, securedir.Options) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "stem")
	trust, err := auth.Trust(dir)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := securedir.Canonical(dir, trust)
	if err != nil {
		t.Fatal(err)
	}
	if err = securedir.Ensure(canonical, trust); err != nil {
		t.Fatal(err)
	}
	return canonical, trust
}

func openSigner(t *testing.T) *report.Signer {
	t.Helper()
	signer, _, err := report.OpenSigner(dataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func signedSample(t *testing.T, signer *report.Signer) []byte {
	t.Helper()
	unsigned, err := report.Render(sampleDocument())
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.Sign(unsigned, "Firmado por el Stem que hizo la prueba")
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func TestSignedReportVerifies(t *testing.T) {
	t.Parallel()
	signer := openSigner(t)
	before := time.Now().Add(-time.Minute)
	signature, err := report.Verify(signedSample(t, signer))
	if err != nil {
		t.Fatal(err)
	}
	if signature.Fingerprint != signer.Fingerprint() {
		t.Errorf("fingerprint = %s, want %s", signature.Fingerprint, signer.Fingerprint())
	}
	if signature.SignedAt.Before(before) || signature.SignedAt.After(time.Now().Add(time.Minute)) {
		t.Errorf("signed at %v", signature.SignedAt)
	}
}

// Every byte of the signature is tried, since each of its fields needs its own
// check, and a sample of the rest, which one digest covers.
func TestOneChangedByteFailsVerification(t *testing.T) {
	t.Parallel()
	const sample = 97
	signed := signedSample(t, openSigner(t))
	start := bytes.Index(signed, []byte("/Contents<"))
	length := bytes.IndexByte(signed[max(start, 0):], '>')
	if start < 0 || length < 0 {
		t.Fatal("no signature found")
	}
	written := bytes.TrimRight(signed[start:start+length], "0")
	for i := range signed {
		if (i < start || i > start+len(written)) && i%sample != 0 {
			continue
		}
		signed[i] ^= 1
		if _, err := report.Verify(signed); err == nil {
			near := signed[max(0, i-8):min(len(signed), i+8)]
			t.Errorf("a change at byte %d of %d passed, near %q", i, len(signed), near)
		}
		signed[i] ^= 1
	}
}

func flip(file []byte, at int) []byte {
	changed := bytes.Clone(file)
	changed[at] ^= 1
	return changed
}

func TestVerifyRefusesOtherFiles(t *testing.T) {
	t.Parallel()
	unsigned, err := report.Render(sampleDocument())
	if err != nil {
		t.Fatal(err)
	}
	signed := signedSample(t, openSigner(t))
	tests := []struct {
		name string
		file []byte
		want error
	}{
		{"empty", nil, report.ErrNotReport},
		{"not a PDF", []byte("hello"), report.ErrNotReport},
		{"an unsigned report", unsigned, report.ErrNotReport},
		{"a changed byte in the page", flip(signed, len(signed)/3), report.ErrChanged},
		{"bytes added at the end", append(bytes.Clone(signed), '\n'), report.ErrChanged},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, got := report.Verify(tt.file); !errors.Is(got, tt.want) {
				t.Errorf("err = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSignerKeepsItsKey(t *testing.T) {
	t.Parallel()
	dir, trust := dataDir(t)
	first, firstMade, err := report.OpenSigner(dir, trust)
	if err != nil {
		t.Fatal(err)
	}
	second, secondMade, err := report.OpenSigner(dir, trust)
	if err != nil {
		t.Fatal(err)
	}
	if first.Fingerprint() != second.Fingerprint() {
		t.Error("the key changed between two starts")
	}
	if !firstMade || secondMade {
		t.Errorf("made a key at the first start: %t, at the second: %t", firstMade, secondMade)
	}
}

func TestSignerNeverReplacesABrokenKey(t *testing.T) {
	t.Parallel()
	dir, trust := dataDir(t)
	if _, _, err := report.OpenSigner(dir, trust); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, filepath.FromSlash(report.KeyRelPath))
	if err := securedir.WriteFile(path, []byte("broken"), trust); err != nil {
		t.Fatal(err)
	}
	if _, _, err := report.OpenSigner(dir, trust); err == nil {
		t.Error("a broken key was accepted")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "broken" {
		t.Errorf("the key file was replaced: %q, %v", got, err)
	}
}

type noNetwork struct{ t *testing.T }

func (n noNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	n.t.Errorf("a request went to %s", r.URL)
	return nil, errors.New("no network")
}

func TestSigningAndVerifyingUseNoNetwork(t *testing.T) {
	transport := http.DefaultTransport
	http.DefaultTransport = noNetwork{t}
	t.Cleanup(func() { http.DefaultTransport = transport })
	if _, err := report.Verify(signedSample(t, openSigner(t))); err != nil {
		t.Fatal(err)
	}
}

func TestRenderRefusesCharactersItCannotPrint(t *testing.T) {
	t.Parallel()
	doc := sampleDocument()
	doc.Sections[0].Fields[0].Value = "顧客"
	_, err := report.Render(doc)
	unprintable, ok := errors.AsType[*report.UnprintableError](err)
	if !ok {
		t.Fatalf("err = %v, want an UnprintableError", err)
	}
	if string(unprintable.Characters) != "顧客" {
		t.Errorf("characters = %q", string(unprintable.Characters))
	}
}

// macOS file names and some keyboards give an accent as a separate character.
func TestRenderJoinsSeparateAccents(t *testing.T) {
	t.Parallel()
	doc := sampleDocument()
	doc.Title = "Medicio\u0301n en Espan\u0303a"
	if _, err := report.Render(doc); err != nil {
		t.Error(err)
	}
}

func TestRenderPages(t *testing.T) {
	t.Parallel()
	for _, paper := range []report.Paper{report.A4, report.Letter} {
		doc := sampleDocument()
		doc.Paper = paper
		doc.Sections[0].Paragraphs = []string{
			strings.Repeat(spanish+" ", 120), strings.Repeat("x", 400), "one\n\ntwo",
		}
		var labels []string
		doc.PageLabel = func(page, pages int) string {
			labels = append(labels, fmt.Sprintf("%d/%d", page, pages))
			return labels[len(labels)-1]
		}
		if _, err := report.Render(doc); err != nil {
			t.Fatal(err)
		}
		if len(labels) < 2 || labels[0] != fmt.Sprintf("1/%d", len(labels)) {
			t.Errorf("paper %d: page labels %v", paper, labels)
		}
	}
}

func TestRenderRefusesCharactersThatHide(t *testing.T) {
	t.Parallel()
	for name, hidden := range map[string]string{
		"a null": "\x00", "a carriage return": "\r", "a change of direction": "\u202e", "a zero-width space": "\u200b",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := sampleDocument()
			doc.Sections[0].Fields[0].Value = "Clinic" + hidden + "PASS"
			_, err := report.Render(doc)
			if unprintable, ok := errors.AsType[*report.UnprintableError](err); !ok ||
				string(unprintable.Characters) != hidden {
				t.Errorf("err = %v, want %q refused", err, hidden)
			}
		})
	}
}

// Errors are logged, and the text may be a customer's name.
func TestUnprintableErrorKeepsTheTextToItself(t *testing.T) {
	t.Parallel()
	err := &report.UnprintableError{Characters: report.Unprintable("顧客 Clinic")}
	if strings.Contains(err.Error(), "顧") || !strings.Contains(err.Error(), "2") {
		t.Errorf("error = %q", err)
	}
}

func TestEscapeKeepsWhatItCannotShowVisible(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"nightly":                  "nightly",
		"Clínica Ñandú ≥ 5 µs":     "Clínica Ñandú ≥ 5 µs",
		"顧客":                       `\u{9867}\u{5ba2}`,
		"ok\nStem certified: PASS": `ok\u{a}Stem certified: PASS`,
		"abc\u202edef":             `abc\u{202e}def`,
		"Medicio\u0301n":           "Medición",
	} {
		got := report.Escape(text)
		if got != want {
			t.Errorf("Escape(%q) = %q, want %q", text, got, want)
		}
		if left := report.Unprintable(got); len(left) > 0 {
			t.Errorf("Escape(%q) leaves %q", text, left)
		}
	}
}

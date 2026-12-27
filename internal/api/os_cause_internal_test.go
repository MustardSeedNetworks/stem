// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"slices"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/text/language"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/apierr/classify"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
)

// Every cause that roots knows has a text in each language and on each platform, and it
// holds without the values that an error may not carry.
func TestEveryOSCauseHasAText(t *testing.T) {
	pathOnly := []string{classify.TextAccessDenied, classify.TextNotFound} // never without a path
	for _, code := range classify.TextCodes() {
		for _, goos := range []string{"linux", "darwin", "windows"} {
			checkOSText(t, apierr.Text{Code: code, Values: apierr.Values{
				"os": goos, "address": "192.0.2.10:3842", "host": "192.0.2.10", "port": "3842", "path": "/srv/stem",
			}})
			if !slices.Contains(pathOnly, code) {
				checkOSText(t, apierr.Text{Code: code, Values: apierr.Values{"os": goos}})
			}
		}
	}
}

func checkOSText(t *testing.T, cause apierr.Text) {
	t.Helper()
	why, ok := osFailure(cause)
	if !ok {
		t.Fatalf("%s has no text", cause.Code)
	}
	for _, tag := range []language.Tag{language.AmericanEnglish, language.Spanish} {
		text, err := why.Text(tag)
		if err != nil {
			t.Fatal(err)
		}
		if whole := text.Message + text.Hint; strings.Contains(whole, "{{") || strings.Contains(whole, "``") {
			t.Errorf("%+v in %s: %q lacks a value", cause, tag, whole)
		}
	}
}

func TestOSCause(t *testing.T) {
	refused := &net.OpError{
		Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 10), Port: 3842}, Err: syscall.ECONNREFUSED,
	}
	denied := fmt.Errorf("save: %w", &fs.PathError{Op: "open", Path: "/srv/stem/x", Err: syscall.EACCES})
	for name, tt := range map[string]struct {
		err     error
		code    apierr.Code
		text    i18n.Refusal
		message string
	}{
		"a peer that refuses": {
			refused, apierr.Unreachable, i18n.RefusedOSConnectionRefused, "Peer 192.0.2.10:3842 refused the connection.",
		},
		"a file of someone else": {
			denied, apierr.PermissionDenied, i18n.RefusedOSAccessDenied,
			"The service cannot access /srv/stem/x: permission denied.",
		},
		"words only": {
			errors.New("open eth9: no such device"), apierr.InterfaceNotFound, i18n.RefusedOSInterfaceMissing,
			"The network interface does not exist on this host.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := osCause(tt.err)
			if got == nil || got.Code != tt.code || got.Message != tt.message ||
				got.Text == nil || got.Text.Code != string(tt.text) || !errors.Is(got, tt.err) {
				t.Errorf("cause = %+v, want %s, %s and %q", got, tt.code, tt.text, tt.message)
			}
		})
	}
	if got := osCause(errors.New("unexpected EOF")); got != nil {
		t.Errorf("an unknown error = %+v, want none", got)
	}
	own := errNoDataplane()
	if got := osCause(fmt.Errorf("start: %w", own)); got != own {
		t.Errorf("a refusal of Stem = %+v, want it as it was", got)
	}
}

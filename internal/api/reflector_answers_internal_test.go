// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
	reflectorConfig "github.com/MustardSeedNetworks/stem/internal/reflector/config"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
)

// A test is refused only when no frame of it can be answered.
func TestAReflectorThatCannotAnswerIsNotTested(t *testing.T) {
	direct := framePath{
		iface:     "eth1",
		from:      net.HardwareAddr{0, 0x11, 0x22, 3, 4, 5},
		peer:      net.IPv4(192, 0, 2, 10),
		port:      3842,
		inNetwork: true,
	}
	routed := direct
	routed.inNetwork = false
	for name, tc := range map[string]struct {
		run  ReflectorConfig
		path framePath
		want string // "" lets the test run
		hint string
	}{
		"NetAlly":                      {ReflectorConfig{Profile: "netally"}, direct, "NetAlly profile", "profile MSN"},
		"NetAlly behind a router":      {ReflectorConfig{Profile: "netally"}, routed, "NetAlly profile", "profile MSN"},
		"another product's filter":     {custom("probeot", 0, ""), direct, "signature filter", "profile MSN"},
		"answers some tests":           {custom("y1564", 0, ""), direct, "", ""},
		"MSN":                          {ReflectorConfig{Profile: "msn"}, direct, "", ""},
		"custom":                       {custom("custom", 0, ""), direct, "", ""},
		"another port":                 {custom("custom", 4000, ""), direct, "UDP port 4000", "On the Devices page, change the device's port to 4000"},
		"another port, and a router":   {custom("custom", 4000, ""), routed, "", ""},
		"the same port":                {custom("custom", 3842, ""), direct, "", ""},
		"another vendor":               {custom("custom", 0, "00:c0:17"), direct, "begins with 00:c0:17, and that of eth1", "Choose an interface"},
		"another vendor, and a router": {custom("custom", 0, "00:c0:17"), routed, "", ""},
		"the same vendor":              {custom("custom", 0, "00:11:22"), direct, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			state := runningState(tc.run)
			state.Address = "192.0.2.10"
			err := answersNothing(state, tc.path)
			if tc.want == "" {
				if err != nil {
					t.Errorf("refused: %v", err)
				}
				return
			}
			got := failed(pairedFailure(err, "192.0.2.10:3842"))
			if !strings.Contains(got.Message, tc.want) || !strings.Contains(got.Hint, tc.hint) {
				t.Errorf("got %+v, want %q and %q", got, tc.want, tc.hint)
			}
		})
	}
	port := answersNothing(refsession.State{Running: true, Address: "192.0.2.10", Port: 4000}, direct)
	if port == nil || !strings.HasSuffix(port.Error(), `answers_port, answers "4000", sent "3842"`) {
		t.Errorf("the log says %v", port)
	}
	for name, state := range map[string]refsession.State{
		"an earlier version":       {Running: true},
		"a filter nobody knows":    {Running: true, Profile: "later", Filter: "later"},
		"its address translated":   {Running: true, Address: "10.0.0.5", Port: 4000, OUI: "00:c0:17"},
		"no address told":          {Running: true, Port: 4000, OUI: "00:c0:17"},
		"a prefix that is not one": {Running: true, Address: "192.0.2.10", OUI: "<b>"},
	} {
		if err := answersNothing(state, direct); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}
}

func custom(filter string, port int, oui string) ReflectorConfig {
	return ReflectorConfig{
		Profile: reflectorConfig.ProfileCustom, SignatureFilter: []string{filter}, PortFilter: port, OUIFilter: oui,
	}
}

func TestAPathIsDirectInTheInterfacesOwnNetwork(t *testing.T) {
	loopback := loopbackInterface(t)
	for peer, want := range map[string]bool{"127.0.0.2": true, "192.0.2.10": false, "": false} {
		if got := pathTo(loopback, peer, 3842); got.inNetwork != want || got.port != 3842 {
			t.Errorf("to %q: %+v, want it in the network: %t", peer, got, want)
		}
	}
	if got := pathTo("no-such-interface", "127.0.0.1", 3842); got.inNetwork {
		t.Error("an interface that is not there has a network")
	}
}

// A reflector that ran for one vendor's cards must not keep that filter when it is next
// started without one.
func TestACustomProfileWithoutAVendorAnswersEveryOne(t *testing.T) {
	update := reflectorStartConfig(custom("custom", 0, ""))
	if update.FilterOUI == nil || *update.FilterOUI {
		t.Errorf("vendor filter = %v, want it turned off", update.FilterOUI)
	}
}

// A paired session answers broadcast frames on every profile, but only on the
// reflector's port.
func TestABroadcastTestNeedsOnlyThePort(t *testing.T) {
	s := newTestServer(t)
	loopback := loopbackInterface(t)
	code := pairing.Code{Address: "127.0.0.1:3842"}
	for name, tc := range map[string]struct {
		run      ReflectorConfig
		testType string
		refused  bool
	}{
		"broadcast, NetAlly":      {ReflectorConfig{Profile: "netally"}, certify.TestRFC2889Broadcast, false},
		"forwarding, NetAlly":     {ReflectorConfig{Profile: "netally"}, certify.TestRFC2889Forwarding, true},
		"broadcast, another port": {custom("custom", 4000, ""), certify.TestRFC2889Broadcast, true},
	} {
		s.checkReflector = func(context.Context, string, pairing.Code) (refsession.State, error) {
			state := runningState(tc.run)
			state.Address = "127.0.0.1"
			return state, nil
		}
		_, err := s.reflectorReady(t.Context(), loopback, 0, code, 3842, tc.testType)
		if _, refused := errors.AsType[*unansweredError](err); refused != tc.refused || !refused && err != nil {
			t.Errorf("%s: %v, want it refused: %t", name, err, tc.refused)
		}
	}
}

// Saving the custom profile without a vendor filter must not leave the old one to a
// start at boot.
func TestSavingAProfileReplacesTheVendorFilter(t *testing.T) {
	s := newTestServer(t)
	for _, vendor := range []string{"00:11:22", ""} {
		cfg := ReflectorConfig{Profile: reflectorConfig.ProfileCustom, OUIFilter: vendor}
		_, update, invalid := s.buildReflectorConfigUpdate(&cfg)
		if invalid != nil {
			t.Fatal(invalid)
		}
		s.commitReflectorConfigUpdate(&cfg)
		if update.FilterOUI == nil || *update.FilterOUI != (vendor != "") || s.reflectorConfig.OUIFilter != vendor {
			t.Errorf("with vendor %q: update %+v, saved %q", vendor, update, s.reflectorConfig.OUIFilter)
		}
	}
}

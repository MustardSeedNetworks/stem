// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"bytes"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	reflectorConfig "github.com/MustardSeedNetworks/stem/internal/reflector/config"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// unansweredError is a paired reflector whose settings leave every frame of a test
// unanswered.
type unansweredError struct{ failure i18n.Failure }

func (e *unansweredError) Error() string {
	var said strings.Builder
	said.WriteString("the reflector would answer no frame of the test: " + string(e.failure.Code))
	for _, name := range slices.Sorted(maps.Keys(e.failure.Values)) {
		// The reflector says some of them itself.
		fmt.Fprintf(&said, ", %s %q", name, fmt.Sprint(e.failure.Values[name]))
	}
	return said.String()
}

// framePath is where a test's frames leave this computer and where they go.
type framePath struct {
	iface string
	from  net.HardwareAddr
	peer  net.IP
	port  uint16
	// inNetwork is whether the peer is in one of the interface's own networks.
	inNetwork bool
}

// reaches is whether the frames come to a reflector in state as they were sent. A
// router on the way puts in its own hardware address, and one that translates addresses
// may change the port, also when it is in the interface's own network.
func (p framePath) reaches(state refsession.State) bool {
	return p.inNetwork && p.peer != nil && p.peer.Equal(net.ParseIP(state.Address))
}

// pathTo is the path from iface to port at peer.
func pathTo(iface, peer string, port uint16) framePath {
	path := framePath{iface: iface, peer: net.ParseIP(peer), port: port}
	link, err := net.InterfaceByName(iface)
	if err != nil {
		return path
	}
	path.from = link.HardwareAddr
	networks, err := link.Addrs()
	path.inNetwork = err == nil && slices.ContainsFunc(networks, func(network net.Addr) bool {
		own, ok := network.(*net.IPNet)
		return ok && own.Contains(path.peer)
	})
	return path
}

// answersNothing is why a reflector in state answers no test frame that takes path. It
// is nil unless that is certain: a filter that answers some tests lets every one run,
// and so does a reflector that does not say how it is set.
func answersNothing(state refsession.State, path framePath) error {
	switch {
	case reflectorConfig.AnswersNoStemTest(state.Filter):
		if state.Profile == reflectorConfig.ProfileNetAlly {
			return &unansweredError{i18n.AnswersNetAlly.Failure()}
		}
		return &unansweredError{i18n.AnswersOthers.Failure()}
	case path.reaches(state) && state.Port != 0 && state.Port != path.port:
		return &unansweredError{i18n.AnswersOnPort(state.Port, path.port)}
	case path.reaches(state) && otherVendor(state.OUI, path.from):
		return &unansweredError{i18n.AnswersOnlyVendor(state.OUI, path.iface)}
	default:
		return nil
	}
}

// otherVendor is whether address is known not to begin with oui.
func otherVendor(oui string, address net.HardwareAddr) bool {
	wanted, err := (&reflectorConfig.Config{Filtering: reflectorConfig.FilterConfig{OUI: oui}}).ParseOUI()
	return oui != "" && err == nil && len(address) > 0 && !bytes.HasPrefix(address, wanted[:])
}

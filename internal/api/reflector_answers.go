// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"bytes"
	"fmt"
	"net"
	"slices"

	reflectorConfig "github.com/MustardSeedNetworks/stem/internal/reflector/config"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// unansweredError is a paired reflector whose settings leave every frame of a test
// unanswered, in words for the operator.
type unansweredError struct{ failure runFailure }

func (e *unansweredError) Error() string { return e.failure.Message }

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
	const setMSN = "On the reflector's Reflector page, stop it, choose the profile MSN and start it. " +
		"Then run the test again."
	var failure runFailure
	switch {
	case reflectorConfig.AnswersNoStemTest(state.Filter):
		failure = runFailure{Message: "The reflector's signature filter does not answer Stem's tests.", Hint: setMSN}
		if state.Profile == reflectorConfig.ProfileNetAlly {
			failure.Message = "The reflector is on the NetAlly profile, which does not answer Stem's tests."
		}
	case path.reaches(state) && state.Port != 0 && state.Port != path.port:
		failure = runFailure{
			Message: fmt.Sprintf(
				"The reflector answers on UDP port %d, and this test sends to port %d.", state.Port, path.port),
			Hint: fmt.Sprintf(
				"On the Devices page, change the device's port to %d, then run the test again.", state.Port),
		}
	case path.reaches(state) && otherVendor(state.OUI, path.from):
		failure = runFailure{
			Message: fmt.Sprintf(
				"The reflector answers only network cards whose address begins with %s, and that of %s does not.",
				state.OUI, path.iface),
			Hint: "Choose an interface with such an address, or change the reflector. " + setMSN,
		}
	default:
		return nil
	}
	return &unansweredError{failure}
}

// otherVendor is whether address is known not to begin with oui.
func otherVendor(oui string, address net.HardwareAddr) bool {
	wanted, err := (&reflectorConfig.Config{Filtering: reflectorConfig.FilterConfig{OUI: oui}}).ParseOUI()
	return oui != "" && err == nil && len(address) > 0 && !bytes.HasPrefix(address, wanted[:])
}

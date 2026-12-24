//go:build cgo && linux

package dataplane

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"time"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

const (
	arpQuestions    = 3
	arpAnswerWait   = 300 * time.Millisecond
	arpBodyLength   = 28
	shortestSent    = 60 // without the FCS
	vlanIDMask      = 0x0fff
	priorityShift   = 13
	arpSenderMAC    = 8
	arpSenderIP     = 14
	arpTargetIP     = 24
	macLength       = 6
	largestReceived = 2048
)

// findPeer finds out where cfg's frames go. Those of a VLAN go where the port's
// interface in it sends them. Without one, only an address in the VLAN itself can be
// asked for, from the address that the operator gave this computer there.
func findPeer(cfg *Config) (resolvedPeer, error) {
	if !cfg.VLAN.Tagged() {
		return resolvePeer(cfg.Interface, cfg.Peer, cfg.PeerPort)
	}
	if cfg.VLAN.Source != "" {
		return askOnVLAN(cfg)
	}
	iface, err := netif.VLANInterface(cfg.Interface, cfg.VLAN.ID)
	if err != nil {
		return resolvedPeer{}, fmt.Errorf("VLAN %d of %q: %w", cfg.VLAN.ID, cfg.Interface, err)
	}
	if iface == "" {
		return resolvedPeer{}, fmt.Errorf("%q has no interface on VLAN %d, and no address for it was given",
			cfg.Interface, cfg.VLAN.ID)
	}
	return resolvePeer(iface, cfg.Peer, cfg.PeerPort)
}

func askOnVLAN(cfg *Config) (resolvedPeer, error) {
	source, err := netip.ParseAddr(cfg.VLAN.Source)
	if err != nil || !source.Is4() {
		return resolvedPeer{}, fmt.Errorf("%q is no IPv4 address", cfg.VLAN.Source)
	}
	remoteIP, err := resolveIPv4(cfg.Peer)
	if err != nil {
		return resolvedPeer{}, err
	}
	port, err := net.InterfaceByName(cfg.Interface)
	if err != nil {
		return resolvedPeer{}, fmt.Errorf("find interface %q: %w", cfg.Interface, err)
	}
	line, err := openARP(port, cfg.VLAN)
	if err != nil {
		return resolvedPeer{}, err
	}
	defer unix.Close(line.fd)

	peer := resolvedPeer{
		localIP: source.As4(), remoteIP: [4]byte(remoteIP.To4()),
		sourcePort: defaultSourcePort, remotePort: cfg.PeerPort,
	}
	if !cfg.VLAN.SourceIsFree() {
		if err = line.checkFree(peer.localIP); err != nil {
			return resolvedPeer{}, fmt.Errorf("use %s on VLAN %d of %q: %w", source, cfg.VLAN.ID, cfg.Interface, err)
		}
	}
	if peer.remoteMAC, err = line.findMAC(peer.localIP, peer.remoteIP); err != nil {
		return resolvedPeer{}, fmt.Errorf("resolve %s on VLAN %d of %q: %w", remoteIP, cfg.VLAN.ID, cfg.Interface, err)
	}
	return peer, nil
}

// arpLine asks ARP questions on a VLAN of a port.
type arpLine struct {
	fd   int
	port *net.Interface
	vlan modtypes.VLAN
}

// checkFree asks whether another device has the address, without naming it as this
// computer's own: that would redirect the other device's traffic (RFC 5227). It waits
// less than the RFC does, as a test uses the address only for a while. An answer to its own
// question counts whatever tags it has, as in findMAC.
func (l arpLine) checkFree(address [4]byte) error {
	user, taken, err := l.ask([4]byte{}, address, func(message arpMessage) bool {
		answer := message.operation == arpReply && message.targetIP == [4]byte{} &&
			bytes.Equal(message.targetMAC[:], l.port.HardwareAddr)
		return (answer || message.on(l.vlan.ID)) && message.senderIP == address &&
			!bytes.Equal(message.senderMAC[:], l.port.HardwareAddr)
	})
	if err == nil && taken {
		return &AddressTakenError{Address: netip.AddrFrom4(address), User: user[:]}
	}
	return err
}

// findMAC asks for the hardware address of target. The answer counts whatever tags it has:
// a path that changes them changes those of the test frames too, and the test shows that.
func (l arpLine) findMAC(source, target [4]byte) ([macLength]byte, error) {
	mac, answered, err := l.ask(source, target, func(message arpMessage) bool {
		return message.operation == arpReply && message.senderIP == target && message.targetIP == source &&
			bytes.Equal(message.targetMAC[:], l.port.HardwareAddr)
	})
	if err == nil && !answered {
		return mac, ErrNoNeighbor
	}
	return mac, err
}

// ask repeats a question until a message is the wanted one, and returns its sender.
func (l arpLine) ask(source, target [4]byte, wanted func(arpMessage) bool) ([macLength]byte, bool, error) {
	question := arpQuestion(l.port.HardwareAddr, l.vlan, source, target)
	for range arpQuestions {
		if err := unix.Sendto(l.fd, question, 0, &unix.SockaddrLinklayer{Ifindex: l.port.Index}); err != nil {
			return [macLength]byte{}, false, fmt.Errorf("send an ARP request: %w", err)
		}
		mac, found, err := awaitARP(l.fd, wanted)
		if err != nil {
			return mac, false, fmt.Errorf("read ARP messages: %w", err)
		}
		if found {
			return mac, true, nil
		}
	}
	return [macLength]byte{}, false, nil
}

// openARP opens a socket that sees every frame of the port with its tag. A card may drop
// the frames of a VLAN that the system does not know, unless the port takes everything.
func openARP(port *net.Interface, vlan modtypes.VLAN) (arpLine, error) {
	if len(port.HardwareAddr) != macLength || port.Index < 0 || port.Index > math.MaxInt32 {
		return arpLine{}, fmt.Errorf("%q is no Ethernet port", port.Name)
	}
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return arpLine{}, fmt.Errorf("open a packet socket: %w", err)
	}
	membership := unix.PacketMreq{Ifindex: int32(port.Index), Type: unix.PACKET_MR_PROMISC}
	if err = unix.SetsockoptPacketMreq(fd, unix.SOL_PACKET, unix.PACKET_ADD_MEMBERSHIP, &membership); err != nil {
		_ = unix.Close(fd)
		return arpLine{}, fmt.Errorf("%w: %w", ErrNotPromiscuous, err)
	}
	timeout := unix.NsecToTimeval(arpAnswerWait.Nanoseconds())
	err = errors.Join(
		unix.SetsockoptInt(fd, unix.SOL_PACKET, unix.PACKET_AUXDATA, 1),
		unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &timeout),
		unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: networkOrder(unix.ETH_P_ALL), Ifindex: port.Index}),
	)
	if err != nil {
		_ = unix.Close(fd)
		return arpLine{}, fmt.Errorf("prepare a packet socket: %w", err)
	}
	return arpLine{fd: fd, port: port, vlan: vlan}, nil
}

func networkOrder(value uint16) uint16 {
	return binary.NativeEndian.Uint16(binary.BigEndian.AppendUint16(nil, value))
}

func arpQuestion(mac net.HardwareAddr, vlan modtypes.VLAN, source, target [4]byte) []byte {
	frame := bytes.Repeat([]byte{0xff}, macLength)
	frame = append(frame, mac...)
	frame = binary.BigEndian.AppendUint16(frame, unix.ETH_P_8021Q)
	frame = binary.BigEndian.AppendUint16(frame, uint16(vlan.Priority)<<priorityShift|vlan.ID)
	frame = binary.BigEndian.AppendUint16(frame, unix.ETH_P_ARP)
	frame = append(frame, arpHead(arpRequest)...)
	frame = append(frame, mac...)
	frame = append(frame, source[:]...)
	frame = append(frame, make([]byte, macLength)...)
	frame = append(frame, target[:]...)
	return append(frame, make([]byte, shortestSent-len(frame))...)
}

const (
	arpRequest = 1
	arpReply   = 2
)

// arpHead begins an ARP message that is about Ethernet and IPv4 addresses.
func arpHead(operation byte) []byte {
	return []byte{0, 1, 0x08, 0, macLength, net.IPv4len, 0, operation}
}

// awaitARP reads until the wanted message comes, or the wait is over.
func awaitARP(fd int, wanted func(arpMessage) bool) ([macLength]byte, bool, error) {
	frame := make([]byte, largestReceived)
	control := make([]byte, unix.CmsgSpace(binary.Size(unix.TpacketAuxdata{})))
	for deadline := time.Now().Add(arpAnswerWait); time.Now().Before(deadline); {
		length, controlLength, _, from, err := unix.Recvmsg(fd, frame, control, 0)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return [macLength]byte{}, false, err
		}
		if sender, known := from.(*unix.SockaddrLinklayer); known && sender.Pkttype == unix.PACKET_OUTGOING {
			continue
		}
		message, valid := parseARP(frame[:length])
		message.tag, message.tagged = tagBeside(control[:controlLength])
		if valid && wanted(message) {
			return message.senderMAC, true, nil
		}
	}
	return [macLength]byte{}, false, nil
}

// tagBeside is the tag that the kernel took out of a frame and handed over beside it.
func tagBeside(control []byte) (uint16, bool) {
	messages, err := unix.ParseSocketControlMessage(control)
	if err != nil {
		return 0, false
	}
	for _, message := range messages {
		if message.Header.Level != unix.SOL_PACKET || message.Header.Type != unix.PACKET_AUXDATA {
			continue
		}
		var beside unix.TpacketAuxdata
		if _, err = binary.Decode(message.Data, binary.NativeEndian, &beside); err != nil {
			return 0, false
		}
		return beside.Vlan_tci, beside.Status&unix.TP_STATUS_VLAN_VALID != 0
	}
	return 0, false
}

type arpMessage struct {
	operation            byte
	senderMAC, targetMAC [macLength]byte
	senderIP, targetIP   [4]byte
	// tag is the outer one, and inner says that there was another.
	tag           uint16
	tagged, inner bool
}

// on says whether it was sent on a VLAN and nothing was added to it on the way.
func (m arpMessage) on(id uint16) bool { return m.tagged && !m.inner && m.tag&vlanIDMask == id }

// parseARP reads the ARP message in a frame without its outer tag.
func parseARP(frame []byte) (arpMessage, bool) {
	const headerLength = 2*macLength + 2
	inner := false
	if len(frame) >= headerLength {
		kind := binary.BigEndian.Uint16(frame[headerLength-2:])
		inner = kind == unix.ETH_P_8021Q || kind == unix.ETH_P_8021AD
	}
	if inner {
		frame = frame[modtypes.TagBytes:] // The addresses in the header are not read.
	}
	if len(frame) < headerLength+arpBodyLength ||
		binary.BigEndian.Uint16(frame[headerLength-2:]) != unix.ETH_P_ARP {
		return arpMessage{}, false
	}
	body := frame[headerLength:]
	operation := body[arpSenderMAC-1]
	return arpMessage{
		operation: operation, inner: inner,
		senderMAC: [macLength]byte(body[arpSenderMAC:]), targetMAC: [macLength]byte(body[arpSenderIP+net.IPv4len:]),
		senderIP: [4]byte(body[arpSenderIP:]), targetIP: [4]byte(body[arpTargetIP:]),
	}, bytes.Equal(body[:arpSenderMAC], arpHead(operation))
}

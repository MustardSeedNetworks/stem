package packetpath

import "slices"

// same says whether frames took the same way through this computer. Why XDP was not
// reached, and on how many queues it was, make no other way.
func (p PacketPath) same(other PacketPath) bool {
	return p.Path == other.Path && p.attach() == other.attach() && p.ZeroCopy == other.ZeroCopy
}

func (p PacketPath) attach() Attach {
	if p.XDPAttach == nil {
		return ""
	}
	return *p.XDPAttach
}

// Differ says whether the paths, those that are known, are not all the same. The delays
// and highest rates of tests on different paths cannot be compared.
func Differ(paths []*PacketPath) bool {
	known := slices.DeleteFunc(slices.Clone(paths), func(p *PacketPath) bool { return p == nil })
	return slices.ContainsFunc(known, func(p *PacketPath) bool { return !p.same(*known[0]) })
}

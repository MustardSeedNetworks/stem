//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"encoding/json"
	"errors"
	"os/exec"
	"strconv"
	"testing"
)

const nearMaster, nearReflector = "stmmid0", "stmmid1"

// linkThroughMiddle joins the test master and a reflector by two more ports, which pass
// each frame on. What `onTheWayOut` names is done to the test's frames on their way to the
// reflector, and to no other: this computer's own services send some on every port.
func linkThroughMiddle(t *testing.T, onTheWayOut ...string) *Context {
	t.Helper()
	for _, pair := range [][3]string{
		{vethMaster, masterMAC, nearMaster}, {vethReflector, reflectorMAC, nearReflector},
	} {
		ip(t, "link", "add", pair[0], "address", pair[1], "type", "veth", "peer", "name", pair[2])
		t.Cleanup(func() { _ = exec.Command("ip", "link", "del", pair[0]).Run() })
		turnOffIPv6(t, pair[0], pair[2])
		ip(t, "link", "set", pair[0], "up")
		ip(t, "link", "set", pair[2], "up")
	}
	ip(t, "addr", "add", masterIP+"/24", "dev", vethMaster)
	passOn := func(from, to, priority string, match ...string) {
		args := append([]string{"filter", "add", "dev", from, "parent", "ffff:", "prio", priority}, match...)
		run(t, "tc", append(args, "action", "mirred", "egress", "redirect", "dev", to)...)
	}
	for _, port := range []string{nearMaster, nearReflector} {
		run(t, "tc", "qdisc", "add", "dev", port, "handle", "ffff:", "ingress")
	}
	passOn(nearMaster, nearReflector, "1", append([]string{
		"protocol", "ip", "u32", "match", "ip", "protocol", "17", "0xff",
		"match", "ip", "dport", strconv.Itoa(reflectorPort), "0xffff",
	}, onTheWayOut...)...)
	passOn(nearMaster, nearReflector, "2", "matchall")
	passOn(nearReflector, nearMaster, "1", "matchall")
	startReflector(t, false)
	return newLinkMaster(t)
}

// droppedOnTheWayOut is how many frames the rules of linkThroughMiddle dropped.
func droppedOnTheWayOut(t *testing.T) uint64 {
	t.Helper()
	out, err := exec.Command("tc", "-s", "-j", "filter", "show", "dev", nearMaster, "ingress").Output()
	if err != nil {
		t.Fatalf("read the rules' counters: %v", err)
	}
	var filters []struct {
		Options struct {
			Actions []struct {
				Kind  string `json:"kind"`
				Stats *struct {
					Drops uint64 `json:"drops"`
				} `json:"stats"`
			} `json:"actions"`
		} `json:"options"`
	}
	if err = json.Unmarshal(out, &filters); err != nil {
		t.Fatalf("read the rules' counters: %v\n%s", err, out)
	}
	for _, filter := range filters {
		for _, action := range filter.Options.Actions {
			if action.Kind == "gact" && action.Stats != nil {
				return action.Stats.Drops
			}
		}
	}
	t.Fatalf("no rule that drops frames has a counter:\n%s", out)
	return 0
}

// integrityTrial has no warm-up, so that every frame of the test counts in its result.
func integrityTrial(t *testing.T, master *Context) (*IntegrityResult, error) {
	t.Helper()
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	if err := master.Configure(&cfg); err != nil {
		t.Fatalf("configure test master: %v", err)
	}
	return master.RunIntegrityTrial(&IntegrityConfig{FrameSize: 512, RatePct: 0.1, DurationSec: 2})
}

func TestIntegrityTrialTellsChangesFromLoss(t *testing.T) {
	requireRoot(t)
	const dropping = "one in ten dropped"
	for name, c := range map[string]struct {
		onTheWay []string
		wants    func(*IntegrityResult) bool
	}{
		"nothing done": {nil, func(r *IntegrityResult) bool {
			return r.FramesChanged == 0 && r.BitsWrong == 0 && r.FramesMissing <= r.FramesSent/100
		}},
		// A byte of the pattern, counted from the IP header
		"a byte turned over": {
			[]string{"action", "pedit", "munge", "offset", "120", "u8", "invert", "pipe"},
			func(r *IntegrityResult) bool {
				return r.FramesChanged == r.FramesArrived && r.FramesUnreadable == 0 &&
					r.BitsWrong == 8*r.FramesArrived && r.FramesMissing <= r.FramesSent/100
			},
		},
		dropping: {
			[]string{"action", "gact", "pipe", "random", "determ", "drop", "10"},
			func(r *IntegrityResult) bool {
				return r.FramesChanged == 0 && r.BitsWrong == 0 && r.LossOrigin == LossOnTheWay &&
					r.FramesLost+1 >= r.FramesSent/10 && r.FramesLost <= r.FramesSent/8
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := integrityTrial(t, linkThroughMiddle(t, c.onTheWay...))
			if err != nil {
				t.Fatal(err)
			}
			if name == dropping {
				if dropped := droppedOnTheWayOut(t); dropped > r.FramesMissing {
					t.Fatalf("the rule dropped %d frames, and only %d of the test are missing: "+
						"other frames were on the link", dropped, r.FramesMissing)
				}
			}
			if !c.wants(r) {
				t.Errorf("not what was done on the way: %+v", *r)
			}
			if r.ChecksumErrors != nil {
				t.Errorf("%d checksum errors on a port without a card, want none known", *r.ChecksumErrors)
			}
		})
	}
}

func TestIntegrityTrialNeedsAnAnswer(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	if r, err := integrityTrial(t, newLinkMaster(t)); !errors.Is(err, ErrNoFramesReturned) {
		t.Fatalf("a trial against a silent peer = %+v, %v; want %v", r, err, ErrNoFramesReturned)
	}
}

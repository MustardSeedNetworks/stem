//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// inNamespace runs do in the named network namespace, on a thread that ends with it.
func inNamespace(t *testing.T, name string, do func()) <-chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // Never unlocked, so that no other goroutine gets this thread.
		file, err := os.Open("/run/netns/" + name)
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		if err = unix.Setns(int(file.Fd()), unix.CLONE_NEWNET); err != nil {
			t.Errorf("enter the namespace: %v", err)
			return
		}
		do()
	}()
	return done
}

// closedPort is a computer whose firewall lets nothing new in on its port. An empty namespace
// is the test's own.
type closedPort struct{ namespace, port string }

func (c closedPort) run(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	if c.namespace != "" {
		args = append([]string{"ip", "netns", "exec", c.namespace}, args...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

const firewallTable = "stem_two_way_test"

func (c closedPort) close(t *testing.T, answer string) {
	t.Helper()
	c.run(t, `table inet `+firewallTable+` {
	chain input {
		type filter hook input priority 0; policy accept;
		iifname != "`+c.port+`" accept
		ct state established,related accept
		meta l4proto udp counter `+answer+`
	}
}
`, "nft", "-f", "-")
	t.Cleanup(func() { c.run(t, "", "nft", "delete", "table", "inet", firewallTable) })
}

// stopped is how many frames the firewall kept from the computer's own programs.
func (c closedPort) stopped(t *testing.T) int {
	t.Helper()
	rules := c.run(t, "", "nft", "list", "table", "inet", firewallTable)
	found := regexp.MustCompile(`counter packets (\d+)`).FindStringSubmatch(rules)
	if found == nil {
		t.Fatalf("no counter in %s", rules)
	}
	count, _ := strconv.Atoi(found[1])
	return count
}

// refusals is how many ICMP "unreachable" messages the computer has sent.
func (c closedPort) refusals(t *testing.T) int {
	t.Helper()
	var names []string
	for line := range strings.Lines(c.run(t, "", "cat", "/proc/net/snmp")) {
		fields := strings.Fields(line)
		if fields[0] != "Icmp:" {
			continue
		}
		if names == nil {
			names = fields
			continue
		}
		for i, name := range names {
			if name == "OutDestUnreachs" {
				count, _ := strconv.Atoi(fields[i])
				return count
			}
		}
	}
	t.Fatal("the kernel does not count its ICMP messages")
	return 0
}

// Neither computer has to open a port for the test's frames: Stem reads them before the firewall
// does. Tested with what ufw (drop) and firewalld (reject) do with a port that nobody opened.
func TestATwoWayTrialNeedsNoOpenPort(t *testing.T) {
	requireRoot(t)
	const namespace = "stmtwoway"
	ip(t, "netns", "add", namespace)
	t.Cleanup(func() { _ = exec.Command("ip", "netns", "del", namespace).Run() })
	addVethPair(t, 1)
	ip(t, "link", "set", vethReflector, "netns", namespace)
	ends := map[string]closedPort{"the test master": {"", vethMaster}, "the reflector": {namespace, vethReflector}}
	reflector := ends["the reflector"]
	reflector.run(t, "", "ip", "addr", "add", reflectorIP+"/24", "dev", vethReflector)
	reflector.run(t, "", "ip", "link", "set", vethReflector, "up")
	reflector.run(t, "", "ip", "neigh", "replace", masterIP, "lladdr", masterMAC, "dev", vethReflector, "nud", "permanent")

	for firewall, answer := range map[string]string{
		"none": "accept", "ufw": "drop", "firewalld": "reject with icmpx type admin-prohibited",
	} {
		t.Run(firewall, func(t *testing.T) {
			before := map[string]int{}
			for name, end := range ends {
				end.close(t, answer)
				before[name] = end.refusals(t)
			}
			opened := make(chan struct{}, 1)
			var down twoWayResult
			farEnd := inNamespace(t, namespace, func() {
				far, err := OpenFarEnd(testFarEndConfig())
				if err != nil {
					down.err = err
					return
				}
				opened <- struct{}{}
				down.outcome, down.err = far.Run(t.Context(), twoWayTrial(1, 10))
				closeFarEnd(t, far)
			})
			select {
			case <-opened:
			case <-farEnd:
				t.Fatalf("the far end did not open: %v", down.err)
			}
			up, err := twoWayMaster(t).RunTwoWayTrial(twoWayKey(), twoWayTrial(1, 10))
			<-farEnd
			if err != nil || down.err != nil {
				t.Fatalf("the test master: %v, the far end: %v", err, down.err)
			}
			for way, frames := range map[string]struct{ from, to *TwoWayOutcome }{
				"up": {up, down.outcome}, "down": {down.outcome, up},
			} {
				lost := int64(frames.from.Sent) - int64(frames.to.Received) - int64(*frames.to.Dropped)
				t.Logf("%s: sent %d, received %d, dropped %d", way, frames.from.Sent, frames.to.Received, *frames.to.Dropped)
				if frames.from.Sent == 0 || lost > 0 || !frames.to.Overlapped {
					t.Errorf("%s: %d frames lost: %+v, %+v", way, lost, *frames.from, *frames.to)
				}
			}
			for name, end := range ends {
				refused, stopped := end.refusals(t)-before[name], end.stopped(t)
				t.Logf("%s: its firewall saw %d frames and sent %d refusals", name, stopped, refused)
				if stopped == 0 {
					t.Errorf("no frame came to the firewall of %s, so this proves nothing", name)
				}
				if firewall != "firewalld" && refused > 0 {
					t.Errorf("%s sent %d refusals", name, refused)
				}
			}
		})
	}
}

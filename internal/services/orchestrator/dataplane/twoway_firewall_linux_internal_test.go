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

// onEndingThread runs do on a thread that ends with it, so that do may change the thread. The
// main thread never ends, and /proc/net shows the whole process that thread's namespace, so
// after a change there every later address lookup would read the wrong table (stem#2813).
func onEndingThread(do func()) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // Stays locked after do, so that no other goroutine gets this thread.
		if unix.Gettid() == unix.Getpid() {
			<-onEndingThread(do) // The main thread is held here, so this is another one.
			runtime.UnlockOSThread()
			return
		}
		do()
	}()
	return done
}

// inNamespace runs do in the named network namespace.
func inNamespace(t *testing.T, name string, do func()) <-chan struct{} {
	t.Helper()
	return onEndingThread(func() {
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
	})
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

// firewalledEnds are a test master and, in a namespace of its own, a reflector.
func firewalledEnds(t *testing.T) (closedPort, closedPort) {
	t.Helper()
	reflector := closedPort{"stmtwoway", vethReflector}
	ip(t, "netns", "add", reflector.namespace)
	t.Cleanup(func() { _ = exec.Command("ip", "netns", "del", reflector.namespace).Run() })
	addVethPair(t, 1)
	ip(t, "link", "set", vethReflector, "netns", reflector.namespace)
	for _, args := range [][]string{
		{"ip", "addr", "add", reflectorIP + "/24", "dev", vethReflector},
		{"ip", "link", "set", vethReflector, "up"},
		{"ip", "neigh", "replace", masterIP, "lladdr", masterMAC, "dev", vethReflector, "nud", "permanent"},
	} {
		reflector.run(t, "", args...)
	}
	return closedPort{"", vethMaster}, reflector
}

// trialAcross runs a trial between this namespace and the reflector's.
func trialAcross(t *testing.T, namespace string) (*TwoWayOutcome, *TwoWayOutcome) {
	t.Helper()
	opened := make(chan struct{}, 1)
	var down twoWayResult
	farEnd := inNamespace(t, namespace, func() {
		far, err := OpenFarEnd(testFarEndConfig())
		if err != nil {
			down.err = err
			return
		}
		defer closeFarEnd(t, far)
		opened <- struct{}{}
		down.outcome, down.err = far.Run(t.Context(), twoWayTrial(1, 10))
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
	return up, down.outcome
}

func everyFrameArrived(t *testing.T, way string, from, to *TwoWayOutcome) {
	t.Helper()
	if to.Dropped == nil {
		t.Fatalf("%s: a packet socket has no count of what it dropped", way)
	}
	t.Logf("%s: sent %d, received %d, dropped %d by this computer", way, from.Sent, to.Received, *to.Dropped)
	if from.Sent == 0 || to.Received+*to.Dropped < from.Sent || !to.Overlapped {
		t.Errorf("%s: %+v sent, %+v received", way, *from, *to)
	}
}

// Neither computer has to open a port for the test's frames: Stem reads them before the firewall
// does. Tested with what ufw (drop) and firewalld (reject) do with a port that nobody opened.
func TestATwoWayTrialNeedsNoOpenPort(t *testing.T) {
	requireRoot(t)
	master, reflector := firewalledEnds(t)
	for firewall, answer := range map[string]string{
		"none": "accept", "ufw": "drop", "firewalld": "reject with icmpx type admin-prohibited",
	} {
		t.Run(firewall, func(t *testing.T) {
			master.close(t, answer)
			reflector.close(t, answer)
			before := [2]int{master.refusals(t), reflector.refusals(t)}
			up, down := trialAcross(t, reflector.namespace)
			everyFrameArrived(t, "up", up, down)
			everyFrameArrived(t, "down", down, up)
			for i, end := range []closedPort{master, reflector} {
				refused, stopped := end.refusals(t)-before[i], end.stopped(t)
				t.Logf("%s: its firewall saw %d frames and sent %d refusals", end.port, stopped, refused)
				if stopped == 0 {
					t.Errorf("%s: no frame came to its firewall, so this proves nothing", end.port)
				}
				if refused > 0 && firewall != "firewalld" {
					t.Errorf("%s sent %d refusals", end.port, refused)
				}
			}
		})
	}
}

// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/MustardSeedNetworks/roots/pkg/ifpolicy"

	"github.com/MustardSeedNetworks/stem/internal/daemonclient"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
)

const (
	interfaceCommandName = "interface"
	speedAction          = "speed"
)

// interfaceCmd lists, approves and withdraws the host interfaces Stem may
// send test traffic on (D-STEM-95). The web UI approves from the interface
// list; this is the same file, for a host with no browser at hand.
func interfaceCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(interfaceCommandName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, `Usage: stem interface list
       stem interface approve INTERFACE
       stem interface remove INTERFACE
       stem interface speed INTERFACE MBPS

Stem sends test traffic only on interfaces an administrator approved. The
approvals are one name per line in %s, which only the
administrator account may write, so approve and remove need an administrator.
The running daemon reads the file before every run: a change applies at once,
with no restart. In the web UI, choosing an interface that is not approved asks
for the administrator's password and approves it there.

speed tells the running daemon how fast an interface's link is, in Mbps, where its
driver does not report it, as on many virtual machines. No test runs without it. It
can also lower a reported speed, for a path slower than the link; 0 goes back to the
driver's. In the web UI it is beside the interface.
`, ifapproval.DefaultPath())
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	err := runInterface(ifapproval.Installed(), fs.Args(), stdout)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stem interface: %v\n", err)
	}
	return err
}

func runInterface(store ifapproval.Store, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("name an action: list, approve INTERFACE, remove INTERFACE or speed INTERFACE MBPS")
	}
	action, rest := args[0], args[1:]
	if action == recordApprovalAction {
		// Not run by hand: stem-interface-approve@.service runs it for one
		// connection on the helper's socket (ADR-0013).
		return recordApproval()
	}
	if action == "list" {
		if len(rest) > 0 {
			return errors.New("list takes no arguments")
		}
		return listApprovals(store, stdout)
	}
	if action == speedAction {
		return enterLinkSpeed(rest, stdout)
	}
	if action != "approve" && action != "remove" {
		return fmt.Errorf("unknown action %q: use list, approve, remove or speed", action)
	}
	if len(rest) != 1 {
		return fmt.Errorf("%s takes one interface name", action)
	}
	if !store.Writable() {
		return fmt.Errorf("only the administrator account may change %s; run `%s`",
			store.Path(), ifapproval.AdminCommand("interface "+action+" "+rest[0]))
	}
	if action == "approve" {
		return approveInterface(store, rest[0], stdout)
	}
	return removeInterface(store, rest[0], stdout)
}

// enterLinkSpeed goes through the daemon, which knows what the driver reports and
// uses the speed from the next run on.
func enterLinkSpeed(args []string, stdout io.Writer) error {
	const wanted = 2
	if len(args) != wanted {
		return errors.New("speed takes an interface name and its speed in Mbps")
	}
	const float64Bits = 64
	mbps, err := strconv.ParseFloat(args[1], float64Bits)
	if err != nil {
		return fmt.Errorf("%q is not a speed in Mbps", args[1])
	}
	client, err := daemonclient.Discover()
	if err != nil {
		return err
	}
	speed, err := client.EnterLinkSpeed(context.Background(), args[0], mbps)
	switch {
	case err != nil:
		return err
	case speed.Mbps == 0:
		_, _ = fmt.Fprintf(stdout, "%s does not report a speed: no test runs on it until you enter one.\n", args[0])
	default:
		_, _ = fmt.Fprintf(
			stdout,
			"Tests on %s go by %g Mbps, %s.%s\n",
			args[0],
			speed.Mbps,
			linkSpeedSource(speed),
			speed.Why(),
		)
	}
	return nil
}

func listApprovals(store ifapproval.Store, stdout io.Writer) error {
	names, err := store.Load()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		_, _ = fmt.Fprintf(stdout, "No interface is approved (%s).\n", store.Path())
		return nil
	}
	for _, name := range names {
		_, _ = fmt.Fprintln(stdout, name)
	}
	return nil
}

func approveInterface(store ifapproval.Store, name string, stdout io.Writer) error {
	host, err := ifpolicy.HostInterfaces()
	if err != nil {
		return fmt.Errorf("list this host's interfaces: %w", err)
	}
	if !slices.Contains(host, name) {
		return fmt.Errorf("interface %s does not exist on this host", name)
	}
	outcome, err := store.Approve(context.Background(), name)
	if err != nil {
		return err
	}
	if outcome == ifpolicy.Present {
		_, _ = fmt.Fprintf(stdout, "%s was already approved.\n", name)
		return nil
	}
	_, _ = fmt.Fprintf(stdout, "Approved %s: Stem may send test traffic on it now.\n", name)
	return nil
}

func removeInterface(store ifapproval.Store, name string, stdout io.Writer) error {
	if _, err := store.Remove(name); err != nil {
		if errors.Is(err, ifpolicy.ErrAbsent) {
			return fmt.Errorf("%s is not approved", name)
		}
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Withdrew %s: the next run on it needs a new approval.\n", name)
	return nil
}

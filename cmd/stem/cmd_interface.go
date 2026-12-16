// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"

	"github.com/MustardSeedNetworks/foundation/pkg/ifpolicy"

	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
)

const interfaceCommandName = "interface"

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

Stem sends test traffic only on interfaces an administrator approved. The
approvals are one name per line in %s, which only the
administrator account may write, so approve and remove run with sudo (an
elevated prompt on Windows). The running daemon reads the file before every
run: a change applies at once, with no restart. In the web UI, choosing an
interface that is not approved asks for the administrator's password and
approves it there.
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
		return errors.New("name an action: list, approve INTERFACE or remove INTERFACE")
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
	if action != "approve" && action != "remove" {
		return fmt.Errorf("unknown action %q: use list, approve or remove", action)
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

func listApprovals(store ifapproval.Store, stdout io.Writer) error {
	names, err := store.Approved()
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

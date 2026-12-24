// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/MustardSeedNetworks/roots/pkg/instance"
	"github.com/MustardSeedNetworks/roots/pkg/reexec"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

func webCmd(args []string) {
	fs := flag.NewFlagSet("web", flag.ExitOnError)
	port := fs.Int("port", defaultWebPort, "HTTPS port (1-65535)")
	fs.IntVar(port, "p", defaultWebPort, "HTTPS port (shorthand)")
	host := fs.String("host", "", "Bind address (default: every address)")
	policyFile := fs.String(
		"interface-policy-file",
		"",
		"Interface approvals file this process owns, for a daemon run by hand (default: the installed, root-owned file)",
	)

	err := fs.Parse(args)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Validate port range.
	if *port < 1 || *port > 65535 {
		_, _ = fmt.Fprintf(os.Stderr, "Error: port must be between 1 and 65535, got %d\n", *port)
		os.Exit(1)
	}

	// A port the operator named is the one they want: a busy one is refused
	// rather than silently swapped for a neighbour.
	explicitPort := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "port" || f.Name == "p" {
			explicitPort = true
		}
	})
	listen := api.ListenAddr{Host: *host, Port: *port, Explicit: explicitPort}

	_, _ = fmt.Fprintf(os.Stdout, "%s %s - WebUI Server\n", ProductName, version.GetVersion())
	_, _ = fmt.Fprintf(os.Stdout, "Starting on https://%s\n", net.JoinHostPort(*host, strconv.Itoa(*port)))

	// A restart an administrator asks for (POST /api/v1/service/restart) is a
	// graceful shutdown, then a fresh run of this binary in the same process
	// (roots pkg/reexec): the service manager sees no failed exit.
	err = reexec.Run(os.Args[1:], func() error {
		srv, newErr := api.NewServer(listen, interfaceStore(*policyFile))
		if newErr != nil {
			return newErr
		}
		return srv.Run()
	})
	if err != nil {
		// A refused start is not a server error: another daemon already owns
		// this data directory, and the message already names which one.
		if held, isHeld := errors.AsType[*instance.HeldError](err); isHeld {
			_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", held)
			os.Exit(1)
		}
		_, _ = fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(webStatus(err, os.Getenv("XPC_SERVICE_NAME")))
	}
}

// webStatus is the status `stem web` ends with after err. launchd starts the job
// in com.stem.plist, whose label it puts in XPC_SERVICE_NAME, again after every
// status but 0. On data that an update has half replaced each try would end the
// same way until the update is finished, so there it is 0 and Stem stays down.
func webStatus(err error, launchdJob string) int {
	if launchdJob == "com.stem" && errors.Is(err, update.ErrStateMixed) {
		return exitOK
	}
	return exitError
}

// interfaceStore is the installed daemon's root-owned approvals file, or the
// file --interface-policy-file names. The flag is how a daemon run by hand
// (the browser suites, a developer's foreground daemon) gets a file it can
// record approvals in. It is a flag and not an environment variable on
// purpose: a variable can be inherited from somewhere the operator never
// looked.
func interfaceStore(path string) ifapproval.Store {
	if path == "" {
		return ifapproval.Installed()
	}
	return ifapproval.Own(path)
}

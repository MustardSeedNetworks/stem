// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/MustardSeedNetworks/roots/pkg/hostservice"
	"github.com/MustardSeedNetworks/roots/pkg/instance"
	"github.com/MustardSeedNetworks/roots/pkg/reexec"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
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

// launchdLabel is the label in com.stem.plist. launchd puts it in XPC_SERVICE_NAME.
const launchdLabel = "com.stem"

// webStatus is the status `stem web` ends with after err. On data that an update
// has half replaced, or in a data directory that is not the package's, each try
// would end the same way until that is put right, so Stem stays down: systemd is
// told by webNeedsOperator, and launchd, which starts the job again after every
// status but 0, by 0.
func webStatus(err error, launchdJob string) int {
	if !errors.Is(err, update.ErrStateMixed) && !errors.Is(err, hostservice.ErrMovedData) {
		return exitError
	}
	if launchdJob == launchdLabel {
		return exitOK
	}
	return webNeedsOperator
}

// checkServiceDataDir refuses a data directory that the installed service was
// given for itself on Linux or macOS. It comes before anything in the directory is
// opened or made, the log included: a release that starts there converts the data,
// and an update would restore the wrong one.
func checkServiceDataDir(args []string) error {
	if len(args) == 0 || args[0] != "web" {
		return nil
	}
	dir, err := daemonconn.DataDir()
	if err != nil {
		return err
	}
	return packagedService().CheckDataDir(dir)
}

func packagedService() hostservice.Service {
	return hostservice.Service{
		Unit: "stem.service", Label: launchdLabel, Name: updatepolicy.Product().WindowsService,
		DataDir: daemonconn.PackagedDataDir(),
	}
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

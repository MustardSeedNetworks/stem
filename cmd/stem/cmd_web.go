// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/MustardSeedNetworks/roots/pkg/hostservice"
	"github.com/MustardSeedNetworks/roots/pkg/instance"
	"github.com/MustardSeedNetworks/roots/pkg/reexec"
	"github.com/MustardSeedNetworks/roots/pkg/update"
	"github.com/MustardSeedNetworks/roots/pkg/winservice"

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
	if err = packagedService().CheckDataDir(dir); err != nil {
		return err
	}
	if slices.ContainsFunc(args, isHelpFlag) {
		return nil
	}
	return checkStartedByHand(dir)
}

// checkStartedByHand refuses the installed Windows service's directories to a
// `stem web` that is not that service: it would leave files there that the service
// then refuses. It comes before anything in them is opened or made, the log included.
func checkStartedByHand(dataDir string) error {
	used := []string{dataDir, os.Getenv("STEM_LOG_FILE")}
	if os.Getenv("STEM_TLS_CERT") == "" || os.Getenv("STEM_TLS_KEY") == "" {
		used = append(used, api.CertLocator().Resolve().Dir)
	}
	return packagedService().CheckByHand(hostservice.ByHand{
		Service: serviceDirs().all(), Used: used,
		Own: `$env:STEM_DATA_DIR = "C:\folder"; $env:STEM_TLS_CERTS_DIR = "C:\folder\certs"; stem web`,
	})
}

func isHelpFlag(arg string) bool { return arg == "-h" || arg == "-help" || arg == "--help" }

// installedDirs are the directories the installed Windows service uses.
type installedDirs struct{ data, certs string }

func (d installedDirs) all() []string { return []string{d.data, d.certs} }

// installedDirsOn are the directories of a service whose data is in data and whose
// STEM_TLS_CERTS_DIR is certs, "" for none. The service starts on these, and an
// update looks at them before it stops the service.
func installedDirsOn(data, certs string) installedDirs {
	return installedDirs{data: data, certs: cmp.Or(certs, filepath.Join(data, "certs"))}
}

// serviceDirs are the ones the service's own settings name, or its package's. Those
// settings are for administrators to read; to anybody else it seems to have none.
func serviceDirs() installedDirs {
	env, _ := winservice.InstalledEnvironment(updatepolicy.Product().WindowsService)
	data := cmp.Or(winservice.Setting(env, "STEM_DATA_DIR"), daemonconn.PackagedDataDir())
	return installedDirsOn(data, winservice.Setting(env, "STEM_TLS_CERTS_DIR"))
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

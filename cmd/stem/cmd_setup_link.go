// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"fmt"
	"io"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

// The installer verbs under `stem setup`, which the packages run as root or
// LocalSystem (FR-F3). roots owns their flags, the wait and what they print.
const (
	setupLinkVerb  = "link"
	setupResetVerb = "reset"
)

// installerSetupCLI is roots' installer side of first run over the installed
// service's data directory: where its setup code is and whether it has its
// administrator.
func installerSetupCLI(dataDir string) setupcode.CLI {
	service := serviceDirs()
	return setupcode.CLI{
		Program: "stem",
		Port:    stemWebPort,
		Dir: func() (string, error) {
			paths, err := auth.PathsFor(dataDir)
			return paths.Setup, err
		},
		Claimed: setupComplete(dataDir),
		// The service refuses files here that an administrator's own account can open.
		// Stem run by hand while no service is installed leaves such a certificate,
		// and a backup moved here from another folder keeps the access it had there.
		Repairs: []func() ([]string, error){
			func() ([]string, error) { return securedir.RestoreArchives(service.data, securedir.Options{}) },
			func() ([]string, error) { return httpserver.RestoreCertAccess(service.certs, securedir.Options{}) },
		},
	}
}

// setupInstallerCmd runs `stem setup link` or `stem setup reset` over dataDir.
// Its exit status is roots' contract, which the packages key on: 0 done, 2 bad
// command line, 3 already set up, 4 no current code, 5 nobody at the console.
func setupInstallerCmd(verb, dataDir string, args []string, stdout, stderr io.Writer) error {
	cli := installerSetupCLI(dataDir)
	run := cli.Link
	if verb == setupResetVerb {
		run = cli.Reset
	}
	err := run(context.Background(), stdout, args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stem setup %s: %v\n", verb, err)
	}
	return withExitCode(setupcode.ExitCode(err), err)
}

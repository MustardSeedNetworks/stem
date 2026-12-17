// SPDX-License-Identifier: BUSL-1.1

//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"

	"github.com/MustardSeedNetworks/foundation/pkg/reexec"
	"github.com/MustardSeedNetworks/foundation/pkg/securedir"
	"github.com/MustardSeedNetworks/foundation/pkg/winservice"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

const (
	windowsServiceName        = "Stem"
	windowsServiceDisplayName = "The Stem"
	windowsServiceDescription = "Network performance testing daemon by Mustard Seed Networks"

	// A start the daemon refuses (wrong data directory, port in use) must stop
	// rather than respin, the policy the systemd unit states: restart twice,
	// five seconds apart, then leave the service failed.
	serviceRestartDelay       = 5 * time.Second
	serviceMaxRestarts        = 2
	serviceFailureResetPeriod = time.Minute
)

// stemService is the service as the SCM registers it. It runs as SYSTEM, so
// the binary must be in %ProgramFiles%\Stem: one a normal user can replace
// would be a path to SYSTEM.
func stemService() (winservice.Service, error) {
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return winservice.Service{}, fmt.Errorf("locate Program Files: %w", err)
	}
	return winservice.Service{
		Name:        windowsServiceName,
		DisplayName: windowsServiceDisplayName,
		Description: windowsServiceDescription,
		Args:        []string{serviceCommandName, "run"},
		InstallDir:  filepath.Join(programFiles, "Stem"),
		Recovery: winservice.Recovery{
			RestartDelay: serviceRestartDelay,
			MaxRestarts:  serviceMaxRestarts,
			ResetPeriod:  serviceFailureResetPeriod,
		},
	}, nil
}

func runServiceAction(action string, out io.Writer) error {
	service, err := stemService()
	if err != nil {
		return err
	}
	switch action {
	case "run":
		return runAsService(service)
	case "install":
		return installService(service, out)
	case "start":
		return startService(service, out)
	case "stop":
		return stopService(service, out)
	case "status":
		return statusService(service, out)
	default:
		return uninstallService(service, out)
	}
}

// notInstalledHint names the command that fixes a missing registration.
func notInstalledHint(err error) error {
	if errors.Is(err, winservice.ErrNotInstalled) {
		return fmt.Errorf("%w: run 'stem service install'", err)
	}
	return err
}

// installService registers the service, or repoints an existing registration
// at this binary, so a reinstall from a newer archive needs no uninstall. The
// data directory comes after registration, so an install winservice refuses
// leaves nothing behind; a registration this call created is removed again if
// the data directory cannot be made safe.
func installService(service winservice.Service, out io.Writer) error {
	created, err := service.Install()
	if errors.Is(err, winservice.ErrOutsideInstallDir) {
		return fmt.Errorf("%w: it runs as SYSTEM; run install.ps1 from the release zip", err)
	}
	if err != nil {
		return err
	}
	if dirErr := ensureDataDir(daemonconn.ServiceDataDir()); dirErr != nil {
		if created {
			return errors.Join(dirErr, service.Uninstall())
		}
		return dirErr
	}
	verb := "updated"
	if created {
		verb = "installed"
	}
	_, err = fmt.Fprintf(out, "Service %s %s. It starts automatically at boot.\n\nStart it now: stem service start\n",
		windowsServiceName, verb)
	return err
}

func startService(service winservice.Service, out io.Writer) error {
	if err := service.Start(); err != nil {
		return fmt.Errorf("service did not start (see %s): %w", serviceLogPath(), notInstalledHint(err))
	}
	_, err := fmt.Fprintln(out, "Service started.")
	return err
}

func stopService(service winservice.Service, out io.Writer) error {
	if err := service.Stop(); err != nil {
		return notInstalledHint(err)
	}
	_, err := fmt.Fprintln(out, "Service stopped.")
	return err
}

func statusService(service winservice.Service, out io.Writer) error {
	state, err := service.Status()
	if err != nil {
		return notInstalledHint(err)
	}
	_, err = fmt.Fprintf(out, "Service: %s\nStatus:  %s\n", windowsServiceDisplayName, state)
	return err
}

func uninstallService(service winservice.Service, out io.Writer) error {
	if err := service.Uninstall(); err != nil {
		return notInstalledHint(err)
	}
	_, err := fmt.Fprintf(out, "Service removed. Configuration and data in %s are kept.\n", daemonconn.ServiceDataDir())
	return err
}

func serviceLogPath() string {
	return filepath.Join(daemonconn.ServiceDataDir(), "logs", "stem.log")
}

// runAsService hands the process to the service manager, which stops the
// daemon's context when the service is stopped.
func runAsService(service winservice.Service) error {
	err := service.Run(prepareDaemon)
	if errors.Is(err, winservice.ErrNotService) {
		return fmt.Errorf(
			"%w: 'stem service run' is started by the Windows service manager; use 'stem web' to run in the foreground",
			err,
		)
	}
	return err
}

// dataDirOptions is what foundation's securedir needs to judge the data
// directory: SYSTEM, Administrators and TrustedInstaller only, no extras.
func dataDirOptions() securedir.Options { return securedir.Options{} }

// ensureDataDir is `stem service install`'s half, run elevated. A missing
// directory is created by securedir.Ensure with a protected descriptor. An
// existing one is left alone: install.ps1 judged it (and refuses a hostile
// one), and the service verifies it at every start. It is not verified here
// because the daemon's private key is readable by SYSTEM alone, so an
// Administrators token cannot open it to check, and securedir fails closed on
// what it cannot read.
func ensureDataDir(dir string) error {
	canonical, err := securedir.Canonical(dir, dataDirOptions())
	if err != nil {
		return fmt.Errorf("data directory %s: %w", dir, err)
	}
	parent, err := os.OpenRoot(filepath.Dir(canonical))
	if err != nil {
		return fmt.Errorf("data directory %s: %w", canonical, err)
	}
	defer func() { _ = parent.Close() }()
	if _, err = parent.Lstat(filepath.Base(canonical)); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("data directory %s: %w", canonical, err)
	}
	if err = securedir.Ensure(canonical, dataDirOptions()); err != nil {
		return fmt.Errorf("create data directory %s: %w", canonical, err)
	}
	return nil
}

// prepareDaemon is the start of stem web as the service runs it. The SCM starts
// a service in System32 with no console and no environment of its own, so the
// working directory and data directory are pinned here the way the systemd unit
// pins WorkingDirectory and StateDirectory. The data directory is resolved once
// and verified, never repaired: a tree that is not private is a refusal to
// start.
func prepareDaemon() (func(context.Context) error, error) {
	dir, err := securedir.Canonical(daemonconn.ServiceDataDir(), dataDirOptions())
	if err != nil {
		return nil, fmt.Errorf("data directory: %w", err)
	}
	if err = securedir.Verify(dir, dataDirOptions()); err != nil {
		return nil, fmt.Errorf(
			"data directory %s is not private (%w); inspect it, then run install.ps1 as Administrator",
			dir,
			err,
		)
	}
	if err = os.Setenv("STEM_DATA_DIR", dir); err != nil {
		return nil, fmt.Errorf("set data directory: %w", err)
	}
	// An absolute certificate directory, so nothing depends on the working
	// directory the daemon is started in.
	if os.Getenv("STEM_TLS_CERTS_DIR") == "" {
		if err = os.Setenv("STEM_TLS_CERTS_DIR", filepath.Join(dir, "certs")); err != nil {
			return nil, fmt.Errorf("set certificate directory: %w", err)
		}
	}
	if err = os.Chdir(dir); err != nil {
		return nil, fmt.Errorf("enter data directory: %w", err)
	}

	logLevel := os.Getenv("STEM_LOG_LEVEL")
	if logLevel == "" {
		logLevel = logging.LevelInfo
	}
	cfg := logging.DefaultConfig()
	cfg.Level = logLevel
	cfg.File = filepath.Join(dir, "logs", "stem.log")
	cfg.Component = "stem"
	if err = logging.Init(cfg); err != nil {
		return nil, fmt.Errorf("start logging: %w", err)
	}

	// The port is explicit so a busy 8444 refuses to start instead of walking
	// to a neighbour the firewall rule does not open.
	listen := api.ListenAddr{Port: defaultWebPort, Explicit: true}
	srv, err := api.NewServer(listen, ifapproval.Installed())
	if err != nil {
		return nil, err
	}
	// Windows cannot replace a running process, so a restart an administrator
	// asks for runs the daemon again inside the running service
	// (foundation pkg/reexec); the service control manager sees no stop.
	return func(ctx context.Context) error {
		return reexec.Run(nil, func() error {
			if srv == nil {
				if srv, err = api.NewServer(listen, ifapproval.Installed()); err != nil {
					return err
				}
			}
			runErr := srv.RunContext(ctx)
			srv = nil
			return runErr
		})
	}, nil
}

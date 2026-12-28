// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/instance"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonclient"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

// licenseCmdFlags is what the operator asked for, decided once so the daemon
// and offline paths answer the same question.
type licenseCmdFlags struct {
	activate   string
	trial      bool
	deactivate bool
}

// daysLeft names a count of days, which is rounded up: 1 is the last 24 hours.
func daysLeft(days int) string {
	if days == 1 {
		return "less than a day"
	}
	return strconv.Itoa(days)
}

// displayTrial renders a trial, which lasts to its end.
func displayTrial(status api.LicenseStatus) {
	if !status.Activated {
		_, _ = fmt.Fprintln(os.Stdout, "Status:    Trial Expired")
		_, _ = fmt.Fprintf(os.Stdout, "Tier:      %s\n", license.TierReflector)
		_, _ = fmt.Fprintln(os.Stdout, "\nActivate a Pro key with:")
		_, _ = fmt.Fprintln(os.Stdout, "  stem license --activate MSN1.<payload>.<signature>")
		return
	}
	_, _ = fmt.Fprintln(os.Stdout, "Status:    Trial Mode")
	_, _ = fmt.Fprintf(os.Stdout, "Days remaining: %s\n", daysLeft(status.DaysRemaining))
	_, _ = fmt.Fprintf(os.Stdout, "Tier:      %s (full access during trial)\n", license.Tier(status.Tier))
	if status.DaysRemaining <= trialWarningDays {
		_, _ = fmt.Fprintln(os.Stdout, "\nWarning: Trial ending soon!")
		_, _ = fmt.Fprintf(os.Stdout, "Activate a license to continue using %s\n", ProductName)
	}
}

// displayLicenseStatus renders the entitlement state. It takes the wire type
// rather than a manager so the daemon's answer and a daemon-less host's own
// answer are rendered by one piece of code (#1335).
func displayLicenseStatus(status api.LicenseStatus) {
	_, _ = fmt.Fprintf(os.Stdout, "%s - License Status\n", ProductName)
	_, _ = fmt.Fprintln(os.Stdout, strings.Repeat("=", licenseBannerWidth))

	switch {
	case status.IsTrialMode && status.Reason != license.ReasonTrialStart:
		displayTrial(status)
	case status.Activated:
		_, _ = fmt.Fprintln(os.Stdout, "Status:    Licensed")
		_, _ = fmt.Fprintf(os.Stdout, "Tier:      %s\n", status.TierName)
		_, _ = fmt.Fprintf(os.Stdout, "Key:       %s\n", status.LicenseKey)
		expires := "never"
		if !status.ExpiresAt.IsZero() {
			expires = status.ExpiresAt.UTC().Format(time.DateOnly) + " (UTC)"
		}
		_, _ = fmt.Fprintf(os.Stdout, "Expires:   %s\n", expires)
		if status.Hint != "" {
			_, _ = fmt.Fprintf(os.Stdout, "\nWarning: %s\n%s\n", status.Message, status.Hint)
		}
	case status.LicenseKey != "":
		// A key is saved but not in force. Naming it is what the operator
		// renews or replaces against.
		state := "Not In Force"
		if status.Term == string(fndlicense.TermExpired) {
			state = "Expired"
		}
		_, _ = fmt.Fprintf(os.Stdout, "Status:    %s\n", state)
		_, _ = fmt.Fprintf(os.Stdout, "Tier:      %s (the %s license is not in force)\n",
			license.TierReflector, status.TierName)
		_, _ = fmt.Fprintf(os.Stdout, "Key:       %s\n", status.LicenseKey)
		_, _ = fmt.Fprintf(os.Stdout, "\n%s\n%s\n", status.Message, status.Hint)
	case status.Hint != "":
		// The license file is there, but this host cannot use it.
		_, _ = fmt.Fprintln(os.Stdout, "Status:    Not In Force")
		_, _ = fmt.Fprintf(os.Stdout, "\n%s\n%s\n", status.Message, status.Hint)
	default:
		_, _ = fmt.Fprintln(os.Stdout, "Status:    Not Activated")
		if status.TrialAvailable {
			_, _ = fmt.Fprintln(os.Stdout, "\nTo start a 14-day trial:")
			_, _ = fmt.Fprintln(os.Stdout, "  stem license --trial")
		}
		_, _ = fmt.Fprintln(os.Stdout, "\nTo activate with a license key:")
		_, _ = fmt.Fprintln(os.Stdout, "  stem license --activate MSN1.<payload>.<signature>")
	}

	if status.DeviceHash != "" {
		_, _ = fmt.Fprintf(os.Stdout, "\nDevice ID: %s\n", status.DeviceHash)
		_, _ = fmt.Fprintf(os.Stdout, "Platform:  %s\n", status.Platform)
	}

	if len(status.Features) > 0 {
		_, _ = fmt.Fprintf(os.Stdout, "\nEnabled Features:\n")
		for _, f := range status.Features {
			_, _ = fmt.Fprintf(os.Stdout, "  - %s\n", f)
		}
	}
}

func licenseCmd(args []string) error {
	fs := flag.NewFlagSet("license", flag.ExitOnError)
	activate := fs.String("activate", "", "Activate with license key")
	trial := fs.Bool("trial", false, "Start 14-day trial")
	// --status is the default; the flag exists so the intent can be typed.
	_ = fs.Bool("status", false, "Show license status")
	deactivate := fs.Bool("deactivate", false, "Remove license")

	if err := fs.Parse(args); err != nil {
		return reportFailure(err)
	}
	flags := licenseCmdFlags{activate: *activate, trial: *trial, deactivate: *deactivate}

	// The daemon holds the licence manager while it runs, and its copy is the
	// one in force: it answers /api/v1/license from memory, so a file this
	// command wrote would be invisible until a restart and the two would race
	// on the file itself. Whoever owns the licence answers about it (#1335).
	client, err := daemonclient.Discover()
	switch {
	case err == nil:
		return licenseViaDaemon(context.Background(), client, flags)
	case daemonconn.IsNotFound(err):
		return licenseOffline(flags)
	default:
		return reportUnusableDaemon(err)
	}
}

// licenseViaDaemon asks the running daemon, which owns the entitlement.
func licenseViaDaemon(ctx context.Context, client *daemonclient.Client, flags licenseCmdFlags) error {
	switch {
	case flags.activate != "":
		result, err := client.ActivateLicense(ctx, flags.activate)
		if err != nil {
			return reportFailure(err)
		}
		return reportActivation(result)

	case flags.trial:
		result, err := client.StartTrial(ctx)
		if err != nil {
			return reportFailure(err)
		}
		return reportActivation(result)

	case flags.deactivate:
		if err := client.DeactivateLicense(ctx); err != nil {
			return reportFailure(err)
		}
		_, _ = fmt.Fprintln(os.Stdout, "License deactivated")
		return nil

	default:
		status, err := client.License(ctx)
		if err != nil {
			return reportFailure(err)
		}
		displayLicenseStatus(status)
		return nil
	}
}

// licenseOffline is the no-daemon host: this process is the only writer, so
// it may write the file itself. There is deliberately no path here for a
// daemon that was found but could not be reached — writing under a live
// daemon is the defect, not the fallback.
func licenseOffline(flags licenseCmdFlags) error {
	writes := flags.activate != "" || flags.trial || flags.deactivate
	if writes {
		if err := refuseUnsettled(daemonconn.ServiceDataDir()); err != nil {
			return reportFailure(err)
		}
		// The CLI is the writer here, and the manager writes by path. Before it
		// touches the file the process becomes the data directory's owner (the
		// service account), so what it writes is the service's to read and a
		// link planted in the directory can reach nothing the service account
		// could not already; a planted link at the license path is refused.
		if err := prepareLicenseWrite(license.DefaultLicensePath(), daemonconn.ServiceDataDir()); err != nil {
			return reportFailure(apierr.Wrap(
				err,
				apierr.PermissionDenied,
				fmt.Sprintf("The license file cannot be written safely: %v.", err),
				runPrivileged(runtime.GOOS, "stem license ...")+
					" Or start the stem service and run it again, so the daemon writes the file.",
			))
		}
	}

	mgr, err := loadLicenseAsReader()
	if reject, ok := errors.AsType[*fndlicense.RejectError](err); ok {
		return reportFailure(apierr.Wrap(err, apierr.Unavailable, reject.Message, reject.Hint()))
	}
	if err != nil {
		return reportFailure(apierr.Wrap(err, apierr.Unavailable,
			fmt.Sprintf("Licensing cannot start on this host: %v.", err),
			"Check that the data directory "+daemonconn.ServiceDataDir()+
				" exists and this account can read it; if it does, run `stem support-bundle` and report it."))
	}
	if loadStatus := mgr.LoadStatus(); !loadStatus.Usable() {
		// The operator asked about licensing, so say what is on disk. The
		// subcommands still run: --activate and --trial are how a damaged
		// file is replaced.
		_, _ = fmt.Fprintf(os.Stderr, "Warning: license file %s is %s; this host is entitled to Free features only\n",
			license.DefaultLicensePath(), loadStatus)
		if status := api.LicenseStatusOf(mgr); status.Hint != "" {
			_, _ = fmt.Fprintf(os.Stderr, "%s\nNext step: %s\n", status.Message, status.Hint)
		}
	}

	if !writes {
		displayLicenseStatus(api.LicenseStatusOf(mgr))
		return nil
	}
	// Held for the whole change, so that no daemon starts on the file meanwhile.
	lock, err := instance.Acquire(daemonconn.ServiceDataDir())
	if err != nil {
		return reportFailure(apierr.Wrap(err, apierr.Conflict,
			fmt.Sprintf("The license cannot be changed now: %v.", err),
			"Run the command again: a running stem service makes the change itself."))
	}
	defer func() { _ = lock.Release() }()
	// Again, for what the service account can see: refuseUnsettled ran before
	// prepareLicenseWrite made the process that account.
	if err = update.CheckState(updatepolicy.Product(), daemonconn.ServiceDataDir()); err != nil {
		return reportFailure(err)
	}
	return licenseWrite(mgr, flags)
}

// refuseUnsettled is updatepolicy.RefuseUnsettled under the service's trust.
func refuseUnsettled(dataDir string) error {
	trust, err := auth.Trust(dataDir)
	if err != nil {
		return err
	}
	return updatepolicy.RefuseUnsettled(dataDir, trust)
}

// licenseWrite performs the activation, trial or deactivation the operator asked for.
func licenseWrite(mgr *license.Manager, flags licenseCmdFlags) error {
	switch {
	case flags.activate != "":
		return reportActivation(*mgr.Activate(flags.activate))
	case flags.trial:
		result := mgr.StartTrial()
		if status, saved := api.SavedStateRefuses(mgr, result); saved {
			return reportFailure(apierr.New(apierr.Precondition, status.Message, status.Hint))
		}
		return reportActivation(*result)
	default:
		if deactErr := mgr.Deactivate(); deactErr != nil {
			return reportFailure(apierr.Wrap(deactErr, apierr.Internal,
				fmt.Sprintf("The license could not be removed: %v.", deactErr),
				"Check that "+license.DefaultLicensePath()+" is writable by this account. "+
					runPrivileged(runtime.GOOS, "stem license ...")))
		}
		_, _ = fmt.Fprintln(os.Stdout, "License deactivated successfully")
		return nil
	}
}

// reportActivation prints whoever decided the activation, verbatim. The CLI
// does not second-guess the verdict: with a daemon running it is not the
// CLI's manager that would have to honour the key.
func reportActivation(result fndlicense.ActivationResult) error {
	if !result.Success {
		hint := result.Hint
		if hint == "" {
			hint = "Activate a Pro key with `stem license --activate <KEY>`."
		}
		return reportFailure(apierr.New(apierr.InvalidInput, result.Message, hint))
	}
	_, _ = fmt.Fprintf(os.Stdout, "Success: %s\n", result.Message)
	if result.Tier != 0 {
		_, _ = fmt.Fprintf(os.Stdout, "Tier: %s\n", license.Tier(result.Tier))
	}
	if result.DaysRemaining > 0 {
		_, _ = fmt.Fprintf(os.Stdout, "Days remaining: %s\n", daysLeft(result.DaysRemaining))
	}
	return nil
}

// reportUnusableDaemon covers a descriptor that is present but unusable. It
// is an error rather than a fallback: the daemon is running, so a local write
// would be exactly the race #1335 removes.
func reportUnusableDaemon(err error) error {
	var next string
	switch {
	case errors.Is(err, daemonconn.ErrUnreadable):
		next = "This account cannot read the daemon's credential. " + runPrivileged(runtime.GOOS, "stem license ...")
	case errors.Is(err, daemonconn.ErrPermissions):
		next = "Another account can read the daemon's credential, so it will not be used. " +
			"Restore it with `chmod 600` and restart the daemon to reissue the token."
	default:
		next = "A stem daemon published a descriptor that cannot be used; restart the service. Looked in: " +
			strings.Join(daemonconn.SearchDirs(), ", ")
	}
	_, _ = fmt.Fprintf(os.Stderr, "Error: %v\nNext step: %s\n", err, next)
	return err
}

// reportFailure prints a failed command to stderr: what happened and, for an
// *apierr.Error, the next step on its own line. The daemon's refusals arrive
// as *apierr.Error, so its message and hint are printed as it wrote them.
func reportFailure(err error) error {
	_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	return err
}

// loadLicenseAsReader opens the license state as the CLI: root reading a data
// directory the service account owns trusts that account too.
func loadLicenseAsReader() (*license.Manager, error) {
	return readLicenseIn(daemonconn.ServiceDataDir())
}

// readLicenseIn is loadLicenseAsReader for a license in dir, which may be a copy.
func readLicenseIn(dir string) (*license.Manager, error) {
	service := daemonconn.ServiceDataDir()
	trust, err := auth.Trust(service)
	if err != nil {
		return nil, err
	}
	return license.LoadFrom(dir, readerTrust(service, trust))
}

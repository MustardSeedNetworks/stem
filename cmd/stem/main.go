// SPDX-License-Identifier: BUSL-1.1
//
// # Stem - Network Performance Testing
//
// The main entry point for the stem command-line application.
// Provides subcommands for reflector mode, test master mode, web interface,
// and help/documentation access.
//
// Usage:
//
//	stem reflect --interface eth0       # Reflector mode (Tier 1)
//	stem test --type rfc2544_throughput # Test Master mode (Tier 2)
//	stem web --port 8444                # WebUI (HTTPS by default)
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/winservice"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	reflectorConfig "github.com/MustardSeedNetworks/stem/internal/reflector/config"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

// CLI constants.
const (
	ProductName    = "Stem"
	Company        = "Mustard Seed Networks"
	DefaultProfile = "all"
)

// Test result display constants.
const ()

// Test-type wire identifiers. Match the executor's dispatch table; kept
// here as untyped string consts so the CLI dispatch switch is readable
// and grep-friendly.
const (
	testTypeThroughput     = "rfc2544_throughput"
	testTypeLatency        = "rfc2544_latency"
	testTypeFrameLoss      = "rfc2544_frame_loss"
	testTypeBackToBack     = "rfc2544_back_to_back"
	testTypeSystemRecovery = "rfc2544_system_recovery"
	testTypeReset          = "rfc2544_reset"
	testTypeY1564Config    = "y1564_config"
	testTypeY1564          = "y1564"
	testTypeY1564Perf      = "y1564_perf"
	testTypeMEF            = "mef"
)

// Default values for test configuration.
// Subcommand verbs. Hoisted out of the dispatch switch and per-subcommand
// [flag.NewFlagSet] calls so the canonical spelling lives in one place.
const (
	subReflect = "reflect"
	subTest    = "test"
)

const (
	defaultTestDuration     = 60
	defaultResolution       = 0.1
	defaultMaxLoss          = 0.0
	defaultWarmup           = 2
	defaultTrials           = 3
	defaultFDThreshold      = 10.0
	defaultFDVThreshold     = 5.0
	defaultFLRThreshold     = 0.01
	defaultFrameSize        = 1518
	defaultWebPort          = 8444
	defaultLoadLevelStep    = 10.0
	defaultLoadLevelMax     = 100.0
	defaultBackToBackBurst  = 10000
	defaultOverloadRate     = 100.0
	defaultOverloadDuration = 60
	defaultInitialRatePct   = 100.0
	defaultMaxIterations    = 20
	defaultPeerPort         = 3842
	nsToUsConversion        = 1000.0
	trialWarningDays        = 3
)

// CLI formatting constants.
const (
	minArgsCount         = 2
	bannerWidth          = 60
	licenseBannerWidth   = 50
	statsIntervalSeconds = 5
)

func main() {
	// The service refuses a file in its data directory that belongs to an
	// administrator's own account (#2377).
	if err := securedir.OwnFilesAsAdministrators(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(exitError)
	}

	if err := checkServiceDataDir(os.Args[1:]); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(webStatus(err, os.Getenv("XPC_SERVICE_NAME")))
	}

	// Initialize structured logging.
	logLevel := os.Getenv("STEM_LOG_LEVEL")
	if logLevel == "" {
		logLevel = "info"
	}
	logFormat := os.Getenv("STEM_LOG_FORMAT")
	if logFormat == "" {
		logFormat = "text" // Use text for CLI, json for production.
	}
	defaults := logging.DefaultConfig()
	err := logging.Init(&logging.Config{
		Level:      logLevel,
		Format:     logFormat,
		AddSource:  false,
		File:       logFile(os.Args[1:]),
		MaxSize:    defaults.MaxSize,
		MaxBackups: defaults.MaxBackups,
		MaxAge:     defaults.MaxAge,
		Compress:   defaults.Compress,
		Component:  "stem",
	})
	if err != nil {
		// Running on without the configured logger would log unredacted.
		_, _ = fmt.Fprintf(os.Stderr,
			"Error: start logging: %v. Check STEM_LOG_LEVEL and STEM_LOG_FORMAT.\n", err)
		os.Exit(exitError)
	}

	if len(os.Args) < minArgsCount {
		printUsage(os.Stdout)
		os.Exit(exitError)
	}

	if err = followService(os.Args[1:], winservice.InstalledEnvironment, os.Stderr); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(exitCodeOf(err))
	}

	if !dispatchSubcommand(os.Args[1], os.Args[2:]) {
		_, _ = fmt.Fprintf(os.Stdout, "Unknown command: %s\n", os.Args[1])
		printUsage(os.Stdout)
		os.Exit(exitError)
	}
}

// logFile is the file the daemon logs to, from STEM_LOG_FILE. Only `stem web`
// is the daemon: any other verb run from a shell that happens to export the
// variable would otherwise write into the service's log. Unset means stdout
// alone, which systemd sends to the journal; the launchd plist sets it, so the
// macOS log is written, rotated and capped by stem itself.
func logFile(args []string) string {
	if len(args) == 0 || args[0] != "web" {
		return ""
	}
	return os.Getenv("STEM_LOG_FILE")
}

// dispatchSubcommand routes the CLI verb to its handler. Returns false
// if the command is unknown so main() can print usage and exit. Pulled
// out of main() to keep cyclomatic complexity below the project lint
// threshold as new verbs (install-ca, install-ca --uninstall) are added.
func dispatchSubcommand(cmd string, args []string) bool {
	switch cmd {
	case subReflect:
		exitOnError(reflectCmd(args))
	case subTest:
		exitOnError(testCmd(args))
	case "web":
		webCmd(args)
	case "license":
		exitOnError(licenseCmd(args))
	case "list-tests":
		listTestsCmd(args)
	case "help", "--help", "-h":
		helpCmd(args)
	case "tutorial":
		tutorialCmd(args)
	case "glossary":
		glossaryCmd(args)
	case "version", "--version", "-v":
		exitOnError(versionCmd(args, os.Stdout, os.Stderr))
	case "install-ca":
		exitOnError(installCACmd(args))
	case updateCommandName:
		exitOnError(updateCmd(args))
	case serviceCommandName:
		exitOnError(serviceCmd(args))
	default:
		return dispatchOperations(cmd, args)
	}
	return true
}

// dispatchOperations routes the verbs an operator uses to run the service
// rather than to test with it. They write to the streams they are given so
// tests can read them, and share one exit-status contract (exitcode.go).
func dispatchOperations(cmd string, args []string) bool {
	switch cmd {
	case openCommandName:
		exitOnError(openCmd(args, os.Stdout, os.Stderr))
	case statusCommandName:
		exitOnError(statusCmd(args, os.Stdout, os.Stderr))
	case logsCommandName:
		exitOnError(logsCmd(args, os.Stdout, os.Stderr))
	case supportBundleCommandName:
		exitOnError(supportBundleCmd(args, os.Stdout, os.Stderr))
	case backupCommandName:
		exitOnError(backupCmd(args, os.Stdout, os.Stderr))
	case restoreCommandName:
		exitOnError(restoreCmd(args, os.Stdout, os.Stderr))
	case setupCommandName:
		exitOnError(setupCmd(args, os.Stdin, os.Stdout, os.Stderr))
	case reportCommandName:
		exitOnError(reportCmd(args, os.Stdout, os.Stderr))
	case interfaceCommandName:
		exitOnError(interfaceCmd(args, os.Stdout, os.Stderr))
	default:
		return false
	}
	return true
}

// versionCmd prints the build this binary was made from. --json is the /__version
// document, so a deployment check reads the binary on disk and the running daemon
// the same way.
func versionCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Print the build metadata as JSON")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "Usage: stem version [--json]\n\nFlags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		err := fmt.Errorf("unexpected argument %q", fs.Arg(0))
		_, _ = fmt.Fprintf(stderr, "stem version: %v\n", err)
		return err
	}
	if !*asJSON {
		printVersion(stdout)
		return nil
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(version.Info())
}

func printVersion(w io.Writer) {
	_, _ = fmt.Fprintf(w, "%s %s\n", ProductName, version.GetVersion())
	_, _ = fmt.Fprintf(w, "Commit: %s\n", version.GetCommit())
	_, _ = fmt.Fprintf(w, "Built:  %s\n", version.GetBuildTime())
	_, _ = fmt.Fprintf(w, "Copyright © %d %s\n", time.Now().Year(), Company)
	_, _ = fmt.Fprintln(w, "Network Performance Testing")
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintf(w, `%s %s
%s - Network Performance Testing`, ProductName, version.GetVersion(), Company)
	_, _ = fmt.Fprintf(w, usageText, reflectorConfig.ProfileChoices())
}

// usageText is everything `stem --help` prints after its banner. Its verb is the
// list of reflector profiles.
const usageText = `

USAGE:
    stem <command> [options]

COMMANDS:
    reflect      Start packet reflector (Reflector tier)
    test         Run network tests (Professional tier)
    web          Start WebUI server
    setup        Create the administrator account without the browser
    license      Manage license activation
    help         Get help on commands, tests, and concepts
    tutorial     Step-by-step learning guides
    glossary     Network terminology definitions
    list-tests   Show all available test types (grouped by module)
    install-ca   Trust stem's certificate in the OS trust store
    update       Install the newest release in place, with automatic rollback
    open         Open the running Stem in the default browser
    status       Report whether the daemon is running and ready
    logs         Show the service log
    support-bundle  Collect redacted diagnostics for support
    report       Check a PDF report, or show the key that signs them
    backup       Archive the daemon's state
    restore      Restore the daemon's state from a backup
    service      Manage the Windows service (Windows only)
    interface    Approve the interfaces Stem may test on, and enter a link's speed
    version      Show version information (--json for scripts)

REFLECT OPTIONS:
    -i, --interface    Network interface to use (required)
    --profile          Preset profile: %s (default: all)
    --port             UDP port to answer on, with --profile custom (default: any)
    --oui              Answer only this vendor prefix, with --profile custom

TEST OPTIONS:
    -i, --interface    Network interface to use (required)
    --peer             Reflector host or IPv4 address to test through (required)
    --peer-port        Reflector UDP port (default: 3842; the two-way test always uses 3843)
    -t, --type         Test type (see 'stem list-tests' for all options)
    -d, --duration     Test duration in seconds (default: 60)
    --frame-sizes      Comma-separated frame sizes (default: 64,128,256,512,1024,1280,1518; Y.1564 uses its own unless given)
    --imix             Mixed-size stream after the sizes: none, simple (64:7,570:4,1518:1)
                       or SIZE:WEIGHT,... (default: none); Y.1564 EMIX sizes are >= 70,
                       and Y.1564 runs only the EMIX unless --frame-sizes is given
    --vlan             VLAN ID, 1 to 4094, for an 802.1Q tag on every test frame (default: none);
                       frame sizes count the tag
    --vlan-priority    Priority (PCP) in the tag, 0 to 7 (default: 0)
    --vlan-source      This computer's IPv4 address in the VLAN, if the port has no VLAN interface
    --dscp             DSCP value, 0 to 63, for the IPv4 header of every test frame; Stem compares it
                       with the one that comes back (default: 0, and nothing is compared)
    --resolution       Binary search resolution %% (default: 0.1)
    --max-loss         Maximum acceptable loss %% (default: 0.0)
    --warmup           Warmup period in seconds (default: 2)
    --trials           Number of trials per test (default: 3)
    --json             Output results in JSON format
    --csv              Output results in CSV format

Y.1564 AND MEF OPTIONS:
    --cir              Committed Information Rate in Mbps
    --eir              Excess Information Rate in Mbps (y1564_config, y1564)
    --policing         Check that a policer caps the service (y1564_config, y1564)
    --fd-threshold     Mean round-trip delay limit in ms (default: 10)
    --fdv-threshold    Round-trip Y.1564 FDV / MEF FDR limit in ms (default: 5)
    --flr-threshold    Frame Loss Rate threshold %% (default: 0.01)

TWO-WAY OPTIONS (two_way_throughput; -d is the time of one trial. Under 60 s, one more
trial of 60 s confirms the rates found. A run can take up to an hour):
    --rate-up          Rate to the reflector in Mbps (default: 100, or less on a slow link)
    --rate-down        Rate from the reflector in Mbps (default: 100, or less on a slow link)
    --max-loss-up      Allowed loss %% to the reflector (default: 0)
    --max-loss-down    Allowed loss %% from the reflector (default: 0)

WEB OPTIONS:
    -p, --port         HTTPS port (default: 8444; a port given here must be free)
    --host             Bind address (default: every address)

LICENSE OPTIONS:
    --activate <key>   Activate with license key
    --trial            Start 14-day trial
    --status           Show license status
    --deactivate       Remove license

OPERATIONS OPTIONS:
    status          [--json] [--api URL] [--cacert FILE]
    logs            [-f] [-n N] [--file FILE]
    support-bundle  [-o FILE] [--log FILE] [--lines N]
    report          verify FILE | key
    backup          [-o FILE]
    restore         <archive>
    setup           [--username NAME] [--updates on|off] (--generate-password | --password-stdin) | link | reset

EXIT STATUS:
    0  success (for status: the daemon is running and ready)
    1  the command failed (for status: not running, or up but not ready)
    2  status only: the check could not be made

EXAMPLES:
    # Reflector mode
    stem reflect -i eth0 --profile netally

    # RFC 2544 throughput test
    stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput -d 60

    # RFC 2544 full suite
    stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput,rfc2544_latency,rfc2544_frame_loss,rfc2544_back_to_back

    # Y.1564 service test
    stem test -i eth0 --peer 192.0.2.10 -t y1564 --cir 100

    # RFC 2544 throughput at 64 and 1518 bytes, then Simple IMIX
    stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput --frame-sizes 64,1518 --imix simple

    # Start WebUI (HTTPS by default on :8444)
    stem web -p 8444

    # License management
    stem license --status
    stem license --trial
    stem license --activate MSN1.<payload>.<signature>

For more information: https://mustardseednetworks.com
`

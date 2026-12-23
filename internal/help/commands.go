// Package help provides the static, hand-maintained content behind `stem
// help` and `stem tutorial`: per-command flag/example reference (this file)
// and step-by-step tutorials (tutorials.go).
package help

import reflectorConfig "github.com/MustardSeedNetworks/stem/internal/reflector/config"

// GetAllCommands returns help for all CLI commands.
func GetAllCommands() map[string]CommandHelp {
	return map[string]CommandHelp{
		"reflect":    ReflectCommand(),
		"test":       TestCommand(),
		"web":        WebCommand(),
		"license":    LicenseCommand(),
		"version":    VersionCommand(),
		"help":       helpCommand(),
		"tutorial":   TutorialCommand(),
		"glossary":   GlossaryCommand(),
		"list-tests": ListTestsCommand(),
		"install-ca": InstallCACommand(),
		"update":     UpdateCommand(),

		"open":           OpenCommand(),
		"status":         StatusCommand(),
		"logs":           LogsCommand(),
		"support-bundle": SupportBundleCommand(),
		"report":         ReportCommand(),
		"backup":         BackupCommand(),
		"restore":        RestoreCommand(),
		"setup":          SetupCommand(),
		"interface":      InterfaceCommand(),
		"service":        ServiceCommand(),
	}
}

// ReflectCommand documents the reflect subcommand.
func ReflectCommand() CommandHelp {
	return CommandHelp{
		Name:    "reflect",
		Summary: "Run packet reflection mode for remote testing",
		Description: `The reflect command starts a standalone packet reflector, which receives test
packets and sends them back to their source. This is used as the far-end device
when running tests from another location.

	Profiles select the packet signature and reflection behavior expected by the
	remote tester. Use netally for EtherScope and CyberScope.`,
		Usage: "stem reflect [flags]",
		Flags: []FlagHelp{
			{
				Short:      "-i",
				Long:       "--interface",
				Type:       TypeString,
				Default:    "",
				Required:   true,
				TechDesc:   "Network interface name for packet reflection",
				LaymanDesc: "Which network port to use (e.g., eth0, enp3s0)",
			},
			{
				Short:      "",
				Long:       "--port",
				Type:       TypeInteger,
				Default:    "0",
				Required:   false,
				TechDesc:   "UDP port to answer on, with --profile custom only (0 answers on any port)",
				LaymanDesc: "Choose the UDP port; the other profiles set their own",
			},
			{
				Short:      "",
				Long:       "--profile",
				Type:       TypeString,
				Default:    "all",
				Required:   false,
				TechDesc:   "Reflection profile: " + reflectorConfig.ProfileChoices(),
				LaymanDesc: "Choose the packet format used by the remote tester",
			},
			{
				Short:      "",
				Long:       "--oui",
				Type:       TypeString,
				Default:    "",
				Required:   false,
				TechDesc:   "Only reflect packets from MAC addresses matching this OUI prefix, with --profile custom only",
				LaymanDesc: "Only respond to packets from a specific device manufacturer",
			},
			{
				Short:      "",
				Long:       "--at-boot",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				Required:   false,
				TechDesc:   "Ask the daemon to start this reflector whenever it starts; --at-boot=false turns that off",
				LaymanDesc: "Bring the reflector back after a reboot. Without the flag, the start at boot stays as it was set",
			},
		},
		Examples: []Example{
			{
				Desc:    "Start reflector on eth0",
				Command: "stem reflect -i eth0",
				Output:  "Interface: eth0\nProfile: all\nMode: all",
			},
			{Desc: "Reflect NetAlly test traffic", Command: "stem reflect -i eth0 --profile netally"},
			{Desc: "Keep reflecting across reboots", Command: "stem reflect -i eth0 --profile netally --at-boot"},
			{Desc: "Watch live counters in the web UI", Command: "stem web -p 8444"},
		},
		SeeAlso: []string{"test", "web"},
	}
}

// TestCommand documents the test subcommand.
func TestCommand() CommandHelp {
	return CommandHelp{
		Name:    "test",
		Summary: "Run network performance tests",
		Description: `The test command runs network performance tests against a reflector
	or remote endpoint. It supports all test types from RFC 2544, Y.1564, RFC 2889,
	MEF, TSN, UDP path and UDP probe tests.

	Tests can be run individually by specifying the test type, or as part of a
	complete test suite run.

	Results are displayed in real-time and can be saved to files for later analysis.

	Exit status:
	  0  every test passed its acceptance criteria
	  1  a test failed, was cancelled or did not measure
	  2  the run finished without a verdict: a test in it has no acceptance
	     criteria`,
		Usage:    "stem test -i <interface> --peer <reflector> -t <test_type> [flags]",
		Flags:    testCommandFlags(),
		Examples: testCommandExamples(),
		SeeAlso:  []string{"reflect", "web", "help", "tutorial"},
	}
}

func testCommandFlags() []FlagHelp {
	return append(testCommandBasicFlags(), testCommandAdvancedFlags()...)
}

func testCommandBasicFlags() []FlagHelp {
	return []FlagHelp{
		{
			Short:      "-i",
			Long:       "--interface",
			Type:       TypeString,
			Default:    "",
			Required:   true,
			TechDesc:   "Network interface for test traffic",
			LaymanDesc: "Which network port to use for testing",
		},
		{
			Short:      "-t",
			Long:       "--type",
			Type:       TypeString,
			Default:    "rfc2544_throughput",
			Required:   false,
			TechDesc:   "Test type to run (use 'stem list-tests' for the catalog)",
			LaymanDesc: "Which test to run (for example, rfc2544_throughput or y1564_config)",
		},
		{
			Short:      "",
			Long:       "--peer",
			Type:       TypeString,
			Default:    "",
			Required:   true,
			TechDesc:   "Reflector host name or IPv4 address that returns the test traffic",
			LaymanDesc: "The remote reflector the test sends traffic to and back from",
		},
		{
			Long:       "--peer-port",
			Type:       TypeInteger,
			Default:    "3842",
			TechDesc:   "Reflector UDP port",
			LaymanDesc: "UDP port used by the reflector",
		},
		{
			Short:      "",
			Long:       FlagFrameSizes,
			Type:       TypeString,
			Default:    DefaultFrameSizes,
			Required:   false,
			TechDesc:   "Frame sizes to test (comma-separated)",
			LaymanDesc: "Packet sizes to use for testing",
		},
		{
			Long:     FlagIMIX,
			Type:     TypeString,
			Default:  "none",
			Required: false,
			TechDesc: "Mixed-size stream measured after the frame sizes: none, simple (64:7,570:4,1518:1) " +
				"or SIZE:WEIGHT,...; RFC 2544 IMIX, or Y.1564 EMIX with every size 70 or more",
			LaymanDesc: "A realistic blend of small and large packets, sent together in one stream",
		},
		{
			Short:      "-d",
			Long:       FlagDuration,
			Type:       TypeInteger,
			Default:    "60",
			Required:   false,
			TechDesc:   "Test duration per step (seconds)",
			LaymanDesc: "How long to test at each speed",
		},
	}
}

func testCommandAdvancedFlags() []FlagHelp {
	return []FlagHelp{
		{
			Long:       "--resolution",
			Type:       "float",
			Default:    "0.1",
			TechDesc:   "Binary-search resolution percentage",
			LaymanDesc: "How precisely throughput is narrowed",
		},
		{
			Long:       "--max-loss",
			Type:       "float",
			Default:    "0",
			TechDesc:   "Maximum acceptable loss percentage",
			LaymanDesc: "Packet loss allowed before a step fails",
		},
		{
			Long:       "--warmup",
			Type:       TypeInteger,
			Default:    "2",
			TechDesc:   "Warmup period in seconds",
			LaymanDesc: "Time allowed before measurements begin",
		},
		{
			Long:       "--trials",
			Type:       TypeInteger,
			Default:    "3",
			TechDesc:   "Number of trials to average, for rfc2544_back_to_back and rfc2544_system_recovery",
			LaymanDesc: "How many times to repeat each measurement",
		},
		{
			Long:       "--cir",
			Type:       "float",
			Default:    "0",
			TechDesc:   "Committed Information Rate in Mbps",
			LaymanDesc: "Guaranteed service rate for Y.1564",
		},
		{
			Long:       "--fd-threshold",
			Type:       "float",
			Default:    "10",
			TechDesc:   "Frame Delay threshold in milliseconds",
			LaymanDesc: "Maximum allowed frame delay",
		},
		{
			Long:       "--fdv-threshold",
			Type:       "float",
			Default:    "5",
			TechDesc:   "Frame Delay Variation threshold in milliseconds",
			LaymanDesc: "How much the delay may spread, ignoring the slowest 0.1% of frames",
		},
		{
			Long:       "--flr-threshold",
			Type:       "float",
			Default:    "0.01",
			TechDesc:   "Frame Loss Rate threshold percentage",
			LaymanDesc: "Maximum allowed packet loss",
		},
		{
			Long:       "--json",
			Type:       TypeBoolean,
			Default:    ValueFalse,
			TechDesc:   "Write results as JSON",
			LaymanDesc: "Show machine-readable JSON results",
		},
		{
			Long:       "--csv",
			Type:       TypeBoolean,
			Default:    ValueFalse,
			TechDesc:   "Write results as CSV",
			LaymanDesc: "Show spreadsheet-compatible results",
		},
	}
}

func testCommandExamples() []Example {
	return []Example{
		{
			Desc:    "Run throughput test",
			Command: "stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput",
			Output:  "Test running... Results: Max Rate 98.5%",
		},
		{
			Desc:    "Run Y.1564 service test",
			Command: "stem test -i eth0 --peer 192.0.2.10 -t y1564_config --cir 100",
			Output:  "Step 1/4 PASS, Step 2/4 PASS, ...",
		},
		{
			Desc:    "Emit JSON results",
			Command: "stem test -i eth0 --peer 192.0.2.10 -t rfc2544_latency --json",
			Output:  "{ ... }",
		},
	}
}

// WebCommand documents the web subcommand.
func WebCommand() CommandHelp {
	return CommandHelp{
		Name:    "web",
		Summary: "Start the Test Master web interface",
		Description: `The web command starts the Test Master graphical web interface.
This provides a full-featured GUI for configuring and running tests, viewing
results, and monitoring reflector status.

The web interface includes:
• Test configuration with all parameters
• Real-time test progress and results
• Historical results browser
• Reflector status monitoring
• Help and documentation`,
		Usage: "stem web [flags]",
		Flags: []FlagHelp{
			{
				Short:      "-p",
				Long:       "--port",
				Type:       TypeInteger,
				Default:    "8444",
				Required:   false,
				TechDesc:   "HTTPS port for web interface; a port given here is used exactly and startup fails if it is taken",
				LaymanDesc: "Port number for the web interface (HTTPS by default)",
			},
			{
				Short:      "",
				Long:       "--host",
				Type:       TypeString,
				Default:    "every address",
				Required:   false,
				TechDesc:   "IP address to bind to; 127.0.0.1 keeps the web interface off the network. A specific IP is added to the self-signed certificate",
				LaymanDesc: "Which IP address to listen on",
			},
			{
				Short:    "",
				Long:     "--interface-policy-file",
				Type:     TypeString,
				Default:  "the installed approvals file",
				Required: false,
				TechDesc: "Interface approvals file owned by this process, for a daemon run by hand; " +
					"the installed service reads the root-owned file (`stem interface list` prints its path)",
				LaymanDesc: "Where this daemon keeps the interfaces an administrator approved",
			},
		},
		Examples: []Example{
			{
				Desc:    "Start web interface on default port",
				Command: "stem web",
				Output:  "Test Master UI available at https://localhost:8444",
			},
			{
				Desc:    "Start on custom port",
				Command: "stem web -p 9000",
				Output:  "Test Master UI available at https://localhost:9000",
			},
		},
		SeeAlso: []string{"reflect", "test"},
	}
}

// LicenseCommand documents the license subcommand.
func LicenseCommand() CommandHelp {
	return CommandHelp{
		Name:    "license",
		Summary: "Manage license activation",
		Description: `The license command handles license activation and status.
Stem Professional requires a valid license key for operation. The license
determines which features are available:

• Reflector tier: Packet reflection only (Free)
• Professional tier: Full test suite (RFC 2544 / Y.1564 / RFC 2889 / MEF / TSN / UDP path checks and probe) plus API access`,
		Usage: "stem license [subcommand] [flags]",
		Flags: []FlagHelp{
			{
				Short:      "",
				Long:       "--activate",
				Type:       TypeString,
				Default:    "",
				Required:   false,
				TechDesc:   "Signed license token to activate (format: MSN1.<payload>.<signature>)",
				LaymanDesc: "Your license key from Mustard Seed Networks",
			},
			{
				Short:      "",
				Long:       "--trial",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				Required:   false,
				TechDesc:   "Start the 14-day Professional trial",
				LaymanDesc: "Try all Professional tests for 14 days",
			},
			{
				Short:      "",
				Long:       "--status",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				Required:   false,
				TechDesc:   "Show current license status",
				LaymanDesc: "Check what license is currently active",
			},
			{
				Short:      "",
				Long:       "--deactivate",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				Required:   false,
				TechDesc:   "Deactivate current license",
				LaymanDesc: "Remove the current license",
			},
		},
		Examples: []Example{
			{
				Desc:    "Activate a license",
				Command: "stem license --activate MSN1.<payload>.<signature>",
				Output:  "License activated: Professional tier",
			},
			{
				Desc:    "Check license status",
				Command: "stem license --status",
				Output:  "License: Professional tier\nFeatures: reflector, rfc2544, y1564, ...",
			},
		},
		SeeAlso: []string{"version"},
	}
}

// VersionCommand documents the version subcommand.
func VersionCommand() CommandHelp {
	return CommandHelp{
		Name:    "version",
		Summary: "Display version information",
		Description: `Shows the version, commit and build time of this binary. --json prints the
same document the daemon serves at /__version (version, commit, buildTime,
releaseTrain, uiBuildHash), so a deployment check reads the binary on disk and
the running daemon the same way.`,
		Usage: "stem version [--json]",
		Flags: []FlagHelp{
			{
				Short:      "",
				Long:       "--json",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				Required:   false,
				TechDesc:   "Print the build metadata as a JSON object",
				LaymanDesc: "Print the result for a script instead of a person",
			},
		},
		Examples: []Example{
			{
				Desc:    "Show version",
				Command: "stem version",
				Output:  "The Stem v0.32.58\nCommit: 64e328e\nBuilt:  2026-11-21T09:00:00Z",
			},
			{
				Desc:    "Machine-readable build metadata",
				Command: "stem version --json",
				Output:  "{ \"version\": \"v0.32.58\", \"commit\": \"64e328e\", ... }",
			},
		},
		SeeAlso: []string{"license"},
	}
}

// helpCommand documents the help subcommand.
func helpCommand() CommandHelp {
	return CommandHelp{
		Name:    "help",
		Summary: "Get help on commands, tests, and concepts",
		Description: `The help command provides detailed information about commands,
tests, and network testing concepts. You can get help on:

• Commands: stem help reflect
• Tests: stem help rfc2544_throughput
• Categories: stem help rfc2544
• Concepts: Use the glossary command for definitions`,
		Usage: "stem help [flags] [topic]",
		Flags: []FlagHelp{
			{
				Short:      "-s",
				Long:       "--simple",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				TechDesc:   "Show simplified explanations",
				LaymanDesc: "Use less technical wording",
			},
		},
		Examples: []Example{
			{
				Desc:    "Get help on a command",
				Command: "stem help reflect",
				Output:  "[Detailed reflect command documentation]",
			},
			{
				Desc:    "Get help on a test",
				Command: "stem help rfc2544_throughput",
				Output:  "[Detailed throughput test documentation]",
			},
			{
				Desc:    "Get help on a test category",
				Command: "stem help rfc2544",
				Output:  "[RFC 2544 category overview and test list]",
			},
			{
				Desc:    "List all available tests",
				Command: "stem help tests",
				Output:  "[List of all 27 tests by category]",
			},
		},
		SeeAlso: []string{"tutorial", "glossary"},
	}
}

// TutorialCommand documents the tutorial subcommand.
func TutorialCommand() CommandHelp {
	return CommandHelp{
		Name:    "tutorial",
		Summary: "Interactive tutorials for learning Stem",
		Description: `The tutorial command provides step-by-step guides for common
tasks. Tutorials are designed for both beginners and experienced users who
want to learn specific features.

Run without arguments to list available tutorials, or specify a tutorial
name to start it.`,
		Usage: "stem tutorial [name]",
		Flags: []FlagHelp{},
		Examples: []Example{
			{
				Desc:    "List available tutorials",
				Command: "stem tutorial",
				Output:  "Available tutorials:\n  quickstart    - Your First Test in 5 Minutes\n  reflector     - Setting Up Packet Reflection\n  ...",
			},
			{
				Desc:    "Start quickstart tutorial",
				Command: "stem tutorial quickstart",
				Output:  "[Interactive tutorial begins]",
			},
		},
		SeeAlso: []string{"help", "glossary"},
	}
}

// GlossaryCommand documents the glossary subcommand.
func GlossaryCommand() CommandHelp {
	return CommandHelp{
		Name:    "glossary",
		Summary: "Network terminology definitions",
		Description: `The glossary command provides definitions for network testing
terminology. Each term includes both a technical definition for engineers
and a plain-English explanation for newcomers.

Run without arguments to see categories, or specify a term to get its
definition.`,
		Usage: "stem glossary [flags] [term]",
		Flags: []FlagHelp{
			{
				Short:      "-s",
				Long:       "--simple",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				TechDesc:   "Show only simple definitions",
				LaymanDesc: "Use less technical definitions",
			},
			{
				Long:       "--search",
				Type:       TypeString,
				Default:    "",
				TechDesc:   "Search for terms containing a keyword",
				LaymanDesc: "Find glossary entries by keyword",
			},
		},
		Examples: []Example{
			{
				Desc:    "List glossary categories",
				Command: "stem glossary",
				Output:  "Glossary Categories:\n  Bandwidth & Rate\n  Latency & Timing\n  ...",
			},
			{
				Desc:    "Look up a term",
				Command: "stem glossary cir",
				Output:  "CIR - Committed Information Rate\n\nTechnical: The guaranteed bandwidth...\n\nSimple: The speed your ISP promises...",
			},
			{
				Desc:    "Search for terms",
				Command: "stem glossary --search latency",
				Output:  "Terms matching 'latency':\n  latency, rtt, jitter, fdv, ...",
			},
		},
		SeeAlso: []string{"help", "tutorial"},
	}
}

// ListTestsCommand documents the list-tests subcommand.
func ListTestsCommand() CommandHelp {
	return CommandHelp{
		Name:    "list-tests",
		Summary: "List every available test type, grouped by module",
		Description: `The list-tests command prints every test type stem can run, grouped by
module (Benchmark / ServiceTest / TrafficGen / Measure / Certify), with each
test's standard and a one-line description.

The default output is human-readable and module-grouped. Use --json for a
machine-parseable representation suitable for piping into other tools.`,
		Usage: "stem list-tests [flags]",
		Flags: []FlagHelp{
			{
				Short:      "",
				Long:       "--json",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				Required:   false,
				TechDesc:   "Emit module + test metadata as JSON",
				LaymanDesc: "Machine-readable output for scripts",
			},
		},
		Examples: []Example{
			{
				Desc:    "List all tests grouped by module",
				Command: "stem list-tests",
				Output:  "stem - Available Test Types by Module\n=====================================\nBenchmark (RFC 2544): throughput, latency, frame_loss, ...",
			},
			{
				Desc:    "Machine-readable JSON output",
				Command: "stem list-tests --json",
				Output:  "{ \"modules\": [...], \"count\": 5 }",
			},
		},
		SeeAlso: []string{"test", "help"},
	}
}

// UpdateCommand documents the update subcommand (ADR-0012).
func UpdateCommand() CommandHelp {
	return CommandHelp{
		Name:    "update",
		Summary: "Install the newest stem release in place, with automatic rollback",
		Description: `The update command installs the newest stem release in place. Run it as
root (Administrator on Windows). It refuses while a test or reflector run is
active, and it only ever installs a newer version.

Every release is verified offline against its signature, checksum and build
provenance before anything is touched; there is no way to skip a check. The
running version's release is verified too, so a failed update rolls back
without the network: the state directory is copied before the install and
restored with the previous version if the new one is not healthy within 60
seconds.

The install method follows how stem was installed (.deb, .rpm, the macOS
package or the Windows zip). A binary run from a build tree is refused.

The update mode is check by default: once first-run setup is complete the
service looks for a newer release every 6 hours, and Settings > Updates shows
it with its release notes and an Install button. First-run setup records on
(check) or off. --mode automatic also lets the daily timer install it
unattended; --mode off, the air-gapped choice, makes no update request at all.
Settings > Updates changes the mode too.

After a successful update the previous release and the state from before it
are kept, and Settings > Updates offers Roll back. A rollback restores both,
so everything saved since the update is discarded, except the update mode.
Windows keeps no rollback point yet.

An update never stops a test or reflector run: an Install or Roll back
request waits and runs as soon as the last run ends, and an automatic install
waits for the next day.`,
		Usage: "stem update [--source SOURCE] | --mode off|check|automatic [--source SOURCE] | --scheduled | --settle",
		Flags: []FlagHelp{
			{
				Short:      "",
				Long:       "--source",
				Type:       TypeString,
				Default:    "github",
				Required:   false,
				TechDesc:   `Where releases come from: "github", an https:// mirror (<base>/vX.Y.Z/<asset>, newest tag in <base>/latest), or an absolute directory with the same layout`,
				LaymanDesc: "Where to look for new releases; use a directory for an offline site",
			},
			{
				Short:      "",
				Long:       "--mode",
				Type:       TypeString,
				Default:    "",
				Required:   false,
				TechDesc:   `Save the update mode, "off", "check" or "automatic", with --source as where releases come from; nothing is installed now`,
				LaymanDesc: "Choose whether stem looks for new releases, and whether it installs them by itself",
			},
			{
				Short:      "",
				Long:       "--scheduled",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				Required:   false,
				TechDesc:   "Run as the update triggers do: exit before any network call unless an install or rollback was requested or the mode is automatic, then act on it; a held run lock keeps the request for later",
				LaymanDesc: "What the update timer and the Install button run; you do not need it by hand",
			},
			{
				Short:      "",
				Long:       "--settle",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				Required:   false,
				TechDesc:   "Run as the boot trigger does: finish an update that was cut off, and nothing else",
				LaymanDesc: "Finish an update that a power failure interrupted",
			},
		},
		Examples: []Example{
			{
				Desc:    "Update from the published releases",
				Command: "sudo stem update",
				Output:  "Updated to 0.29.0.",
			},
			{
				Desc:    "Update an offline site from a copied release directory",
				Command: "sudo stem update --source /srv/stem-releases",
				Output:  "Already up to date: no newer release is available: the source's latest is v0.28.0 and this is 0.28.0",
			},
			{
				Desc:    "Look for new releases and install them daily (Settings > Updates does the same)",
				Command: "sudo stem update --mode automatic",
				Output:  "Updates are installed automatically, from github.",
			},
		},
	}
}

// InstallCACommand documents the install-ca subcommand.
func InstallCACommand() CommandHelp {
	return CommandHelp{
		Name:    "install-ca",
		Summary: "Trust stem's certificate in the OS trust store",
		Description: `The install-ca command installs the certificate that vouches for stem into
the operating system's trust store so browsers stop showing the "not secure"
warning when visiting the stem WebUI over HTTPS. To trust it in the browser
you are using, open Settings > Daemon > Trust this certificate instead; that
needs no command. install-ca is for this host's own store, which curl and other
local clients read.

install-ca trusts the certificate the daemon serves, found the way the daemon
finds it: STEM_TLS_CERTS_DIR, else the installed service's certs directory
(/usr/local/stem/certs on macOS, /var/lib/stem/certs on Linux,
%ProgramData%\stem\certs on Windows). It never reads the working directory,
so it behaves the same from any directory. Start the service once before
install-ca so the certificate exists. When the daemon runs with
--host <address>, give install-ca the same --host: the certificate names that
address, and install-ca trusts only the certificate generated for it.

Stem generates two certificates: the one it serves, and the authority that
signed it. install-ca trusts the authority, which can only vouch for this
host's own names, and its private key was discarded once it had signed.

To replace both, for example when the service's private key may have been copied,
use --new-certificate. It deletes the certificate, and nothing else changes until you
restart Stem: the restart makes a new key, certificate and authority. The old
authority stays trusted where it was, and whoever has the old key can still pose
as this host there. So, after the restart:
  - on this host, run install-ca again: it removes the old authority and trusts
    the new one
  - on every other computer that trusted the old one, remove it from the trust
    store, then trust the new one

Supported platforms:
  macOS    System Keychain (requires sudo)
  Linux    System CA bundle via update-ca-certificates / update-ca-trust
  Windows  LocalMachine\Root (requires elevated shell)

Verification:
  stem install-ca --print-fingerprint
  curl -k https://localhost:8444/__version | jq -r .tlsFingerprint
The two values must match.`,
		Usage: "stem install-ca [flags]",
		Flags: installCAFlags(),
		Examples: []Example{
			{
				Desc:    "Trust stem's certificate on this host",
				Command: "sudo stem install-ca",
				Output:  "[ok] Installed.\nCertificate SHA-256 fingerprint:\n  AA:BB:CC:...",
			},
			{
				Desc:    "Print fingerprint only (no trust-store change)",
				Command: "stem install-ca --print-fingerprint",
				Output:  "AA:BB:CC:DD:...",
			},
			{
				Desc:    "Remove the trust again",
				Command: "sudo stem install-ca --uninstall",
				Output:  "[ok] Removed.",
			},
		},
		SeeAlso: []string{"web"},
	}
}

func installCAFlags() []FlagHelp {
	return []FlagHelp{
		{
			Short:      "",
			Long:       "--cert",
			Type:       TypeString,
			Default:    "",
			Required:   false,
			TechDesc:   "Path to the PEM-encoded certificate to install (default: the installed service's certificate)",
			LaymanDesc: "Which certificate file to install (default is stem's)",
		},
		{
			Short:      "",
			Long:       "--uninstall",
			Type:       TypeBoolean,
			Default:    ValueFalse,
			Required:   false,
			TechDesc:   "Remove stem's certificate from the OS trust store",
			LaymanDesc: "Undo a previous install-ca",
		},
		{
			Short:      "",
			Long:       "--print-fingerprint",
			Type:       TypeBoolean,
			Default:    ValueFalse,
			Required:   false,
			TechDesc:   "Print the SHA-256 fingerprint of the cert and exit without modifying the trust store",
			LaymanDesc: "Just show the certificate's fingerprint for verification",
		},
		{
			Short:      "",
			Long:       "--new-certificate",
			Type:       TypeBoolean,
			Default:    ValueFalse,
			Required:   false,
			TechDesc:   "Delete the generated certificate, so that the next restart makes a new key, certificate and authority; the old authority stays trusted until you remove it on every computer",
			LaymanDesc: "Replace stem's certificate with a new one",
		},
		{
			Short:      "",
			Long:       "--host",
			Type:       TypeString,
			Default:    "every address",
			Required:   false,
			TechDesc:   "The address the daemon binds with stem web --host; a specific IP is named in its certificate",
			LaymanDesc: "The address stem web listens on, if you set one",
		},
		{
			Short:      "",
			Long:       "--wait",
			Type:       TypeDuration,
			Default:    "0s",
			Required:   false,
			TechDesc:   "How long to wait for the service to write its certificate before trusting it, for an installer that has just started it",
			LaymanDesc: "Give a service that has just started time to make its certificate",
		},
	}
}

// ServiceCommand documents the service subcommand.
func ServiceCommand() CommandHelp {
	return CommandHelp{
		Name:    "service",
		Summary: "Manage the Windows service that runs the web daemon",
		Description: `The service command registers, starts, stops and removes the Stem Windows
service. The service runs the web daemon (stem web) on port 8444 at boot and
keeps its state under %ProgramData%\stem. Run it from an elevated prompt.

The MSI does the whole install: it puts stem.exe in Program Files, registers
the service, creates the private data directory, opens the firewall to domain
and private networks, starts the service and trusts its certificate.

Actions:
  install    register the service, or update an existing registration
  start      start it and wait until it is running
  stop       stop it and wait until it has stopped
  status     show whether it is running
  uninstall  stop and remove the service; configuration and data stay

Windows only: on Linux the package installs a systemd unit and on macOS a
launchd daemon.`,
		Usage: "stem service install|start|stop|status|uninstall",
		Flags: []FlagHelp{},
		Examples: []Example{
			{
				Desc:    "Register the service and start it",
				Command: "stem service install",
				Output:  "Service Stem installed. It starts automatically at boot.",
			},
			{
				Desc:    "Check whether the daemon is running",
				Command: "stem service status",
				Output:  "Service: The Stem\nStatus:  Running",
			},
		},
		SeeAlso: []string{"web", "update"},
	}
}

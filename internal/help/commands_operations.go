package help

// The operations verbs: the commands an operator uses to run the service
// rather than to test with it. They share one exit-status contract, spelled
// out where it matters (status).

// OpenCommand documents the open subcommand.
func OpenCommand() CommandHelp {
	return CommandHelp{
		Name:    "open",
		Summary: "Open the running Stem in the default browser",
		Description: `The open command finds the Stem running on this computer and opens its page
in the default browser, on whichever port it bound (8444, or the next free port
up to 8453). Before the administrator account exists the page is first-run
setup. Stem's entry in the app menu, Start Menu or Applications folder runs it.

From a terminal it reports what it found. From a menu, where printed output goes
unseen, it always opens the browser: at the running Stem, or at Stem's default
address, where the browser shows that the page cannot be reached or that its
certificate is not trusted.

Exit status:
  0  opened, or printed the address when there is no browser to open it in
  1  Stem is not running, or the browser did not start
  2  could not tell: a service answered with a certificate this computer does
     not trust`,
		Usage: "stem open",
		Examples: []Example{
			{
				Desc:    "Open the web UI",
				Command: "stem open",
				Output:  "Opened Stem at https://localhost:8444/",
			},
		},
		SeeAlso: []string{"status", "web", "install-ca"},
	}
}

// StatusCommand documents the status subcommand.
func StatusCommand() CommandHelp {
	return CommandHelp{
		Name:    "status",
		Summary: "Report whether the daemon is running and ready",
		Description: `The status command asks the stem daemon what it is and whether it is ready,
from /__version and /health/ready. Neither needs a credential.

The daemon is found through the descriptor it publishes in its data directory
(STEM_DATA_DIR, else the installed service's), and only the certificate whose
fingerprint it published is accepted; there is no way to skip verification. For a daemon on
another host, name it with the flag --api and trust its certificate with the
flag --cacert.

Exit status:
  0  the daemon is running and ready
  1  not running: nothing is listening, no descriptor was published, or the
     daemon is up but not ready
  2  the check could not be made (a certificate this host does not trust, a
     descriptor this account may not read, a bad flag)

If the daemon on this host is not running, the command also says why its service
stopped (Windows) or how to see that in the log (Linux, macOS).

For the daemon on this host it also names the packet path of the reflector: XDP,
or the slower AF_PACKET and why XDP is not used.

--json prints one object whatever happened, with a "state" of running,
not_ready, not_running or error.`,
		Usage: "stem status [--json] [--api URL] [--cacert FILE]",
		Flags: []FlagHelp{
			{
				Short:      "",
				Long:       "--json",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				Required:   false,
				TechDesc:   "Print the status as a JSON object; always an object, with state, running, version and the failing checks",
				LaymanDesc: "Print the result for a script instead of a person",
			},
			{
				Short:      "",
				Long:       "--api",
				Type:       TypeString,
				Default:    "",
				Required:   false,
				TechDesc:   "Daemon base URL, for a daemon this host holds no descriptor for (default: the daemon on this host that published a descriptor)",
				LaymanDesc: "Check a daemon on another machine",
			},
			{
				Short:      "",
				Long:       "--cacert",
				Type:       TypeString,
				Default:    "",
				Required:   false,
				TechDesc:   "PEM certificate to trust for the daemon (default: the certificate the daemon published)",
				LaymanDesc: "The certificate of the daemon you are checking",
			},
		},
		Examples: []Example{
			{
				Desc:    "Check the daemon on this host",
				Command: "stem status",
				Output:  "Status:      running\nURL:         https://127.0.0.1:8444\nVersion:     v0.32.58 (commit 64e328e, built 2026-11-21T09:00:00Z)",
			},
			{
				Desc:    "Branch on the result in a script",
				Command: "stem status --json > /dev/null; echo $?",
				Output:  "0",
			},
			{
				Desc:    "Check a daemon on another host",
				Command: "stem status --api https://10.44.40.23:8444 --cacert ./stem-server.crt",
				Output:  "Status:      running",
			},
		},
		SeeAlso: []string{"logs", "support-bundle", "version"},
	}
}

// LogsCommand documents the logs subcommand.
func LogsCommand() CommandHelp {
	return CommandHelp{
		Name:    "logs",
		Summary: "Show the service log",
		Description: `The logs command shows the end of the service log, or follows it.

The daemon writes its log to standard output, so where it ends up depends on
what runs it. On Linux that is the systemd journal, and logs runs "journalctl
-u stem" (you need to be root or in the systemd-journal group). On macOS it is
<data directory>/logs/stem.log, the file the launchd service writes. On other
systems, and for a log captured some other way, name the file with --file.

A followed file survives log rotation: when the file is replaced or truncated,
logs starts again from the top of the new one.`,
		Usage: "stem logs [-f] [-n N] [--file FILE]",
		Flags: []FlagHelp{
			{
				Short:      "-f",
				Long:       "--follow",
				Type:       TypeBoolean,
				Default:    ValueFalse,
				Required:   false,
				TechDesc:   "Keep printing new lines as they are written, until interrupted",
				LaymanDesc: "Watch the log live",
			},
			{
				Short:      "-n",
				Long:       "--lines",
				Type:       TypeInteger,
				Default:    "100",
				Required:   false,
				TechDesc:   "Number of recent lines to show first",
				LaymanDesc: "How many recent lines to show",
			},
			{
				Short:      "",
				Long:       "--file",
				Type:       TypeString,
				Default:    "",
				Required:   false,
				TechDesc:   "Read this log file instead of the service's own",
				LaymanDesc: "Read a log you saved somewhere else",
			},
		},
		Examples: []Example{
			{
				Desc:    "Show the last 100 lines",
				Command: "stem logs",
				Output:  "",
			},
			{
				Desc:    "Follow the log",
				Command: "stem logs -f",
				Output:  "",
			},
			{
				Desc:    "Read a log captured from a foreground run",
				Command: "stem logs --file ./stem.log --lines 50",
				Output:  "",
			},
		},
		SeeAlso: []string{"status", "support-bundle"},
	}
}

// SupportBundleCommand documents the support-bundle subcommand.
func SupportBundleCommand() CommandHelp {
	return CommandHelp{
		Name:    "support-bundle",
		Summary: "Collect redacted diagnostics for support",
		Description: `The support-bundle command writes one archive with what support asks for
first: the build, the host, the daemon's status, the redacted settings files, an
inventory of the data directory and the end of the log.

Every credential is removed before anything is written. Settings files are
redacted over their structure, the administrator credential file is reduced to
its field names, and the log is scrubbed of the credential values found in the
settings, this command's environment and the activation state, plus anything else shaped
like a token, a password hash, a licence key or a private key. Certificates are
listed by name and never opened.

Read the bundle before sending it. It is redacted, not anonymised: addresses,
interface names and the contents of the log are still in it.`,
		Usage: "stem support-bundle [-o FILE] [--log FILE] [--lines N]",
		Flags: []FlagHelp{
			{
				Short:      "-o",
				Long:       "--output",
				Type:       TypeString,
				Default:    "",
				Required:   false,
				TechDesc:   "Bundle to write; never overwritten (default: stem-support-<time>.tar.gz in the current directory)",
				LaymanDesc: "Where to save the bundle",
			},
			{
				Short:      "",
				Long:       "--log",
				Type:       TypeString,
				Default:    "",
				Required:   false,
				TechDesc:   "Log file to include instead of the service's own",
				LaymanDesc: "A log you saved somewhere else",
			},
			{
				Short:      "",
				Long:       "--lines",
				Type:       TypeInteger,
				Default:    "2000",
				Required:   false,
				TechDesc:   "Number of recent log lines to include",
				LaymanDesc: "How much of the log to include",
			},
		},
		Examples: []Example{
			{
				Desc:    "Collect a bundle",
				Command: "sudo stem support-bundle -o stem-support.tar.gz",
				Output:  "Support bundle written to stem-support.tar.gz",
			},
			{
				Desc:    "Include a log captured from a foreground run",
				Command: "stem support-bundle --log ./stem.log",
				Output:  "Support bundle written to stem-support-20261121T090000Z.tar.gz",
			},
		},
		SeeAlso: []string{"status", "logs"},
	}
}

// ReportCommand documents the report subcommand.
func ReportCommand() CommandHelp {
	return CommandHelp{
		Name:    "report",
		Summary: "Check a PDF report, or show the key that signs them",
		Description: `"stem report verify" checks that a PDF report is exactly the file a Stem signed.
One changed byte fails the check. It needs no network and no running daemon.

"stem report key" shows the fingerprint of the key that signs the reports of the
Stem on this host, for you to give to whoever checks one. The daemon must be
running. Settings > Daemon shows it too.

The signature shows that the file has not changed. It does not show that the
measurement is right, or who ran the test. Anyone can make a signing key, so
compare the fingerprint that verify prints with the one the Stem's owner gives
you.`,
		Usage: "stem report verify FILE | key",
		Examples: []Example{
			{
				Desc:    "Check a report you were sent",
				Command: "stem report verify report.pdf",
				Output:  "report.pdf has not changed since it was signed.",
			},
			{
				Desc:    "Show the fingerprint to give to your customer",
				Command: "sudo stem report key",
				Output:  "Reports made here are signed with the key",
			},
		},
		SeeAlso: []string{"backup"},
	}
}

// BackupCommand documents the backup subcommand.
func BackupCommand() CommandHelp {
	return CommandHelp{
		Name:    "backup",
		Summary: "Archive the daemon's state",
		Description: `The backup command archives the daemon's state: the administrator credential,
the reflector and update settings, the TLS certificate and key, the report
signing key, the license and the run history. The data directory is
STEM_DATA_DIR, else the installed service's.

Settings that Stem cannot read stop the backup, and the message names the file
and the way on. Runs and campaigns that it cannot read are left out and counted.
So is a license of another computer: enter its key again.

The daemon must be stopped: the command refuses while it holds the data
directory. The TLS pair is read from <data directory>/certs, where the packaged
services keep it.

The archive holds credentials and a private key, so it is written readable by
its owner alone and is never overwritten. The instance lock and the first-run
and recovery tokens are not in it. Two backups of unchanged state are
byte-identical.`,
		Usage: "stem backup [-o FILE]",
		Flags: []FlagHelp{
			{
				Short:      "-o",
				Long:       "--output",
				Type:       TypeString,
				Default:    "",
				Required:   false,
				TechDesc:   "Archive to write; never overwritten (default: stem-backup-<time>.tar.gz in the current directory)",
				LaymanDesc: "Where to save the backup",
			},
		},
		Examples: []Example{
			{
				Desc:    "Back up the service's state",
				Command: "sudo stem backup -o stem-backup.tar.gz",
				Output:  "State in /var/lib/stem backed up to stem-backup.tar.gz",
			},
		},
		SeeAlso: []string{"restore", "support-bundle"},
	}
}

// RestoreCommand documents the restore subcommand.
func RestoreCommand() CommandHelp {
	return CommandHelp{
		Name:    "restore",
		Summary: "Restore the daemon's state from a backup",
		Description: `The restore command replaces the daemon's state with an archive written by
"stem backup". Run it as root, or as the service account, with the daemon
stopped.

The restore is refused while the daemon is running: it takes the same lock the
daemon holds for its whole life, and keeps it until it is done. Before anything
is replaced the current state is copied beside the data directory
(<data directory>.pre-restore-<time>), and the archive is checked in full
first, so a refused archive changes nothing. A backup of a later version is
refused. So is an archive with an entry that is not part of a stem backup, or
that names a path outside the data directory.

The runs in the archive are added to those already on this host. Stem keeps the
newest 500 when it starts.

Restored files take the data directory's owner and are readable by it alone.`,
		Usage: "stem restore ARCHIVE",
		Flags: []FlagHelp{},
		Examples: []Example{
			{
				Desc:    "Restore after stopping the service",
				Command: "sudo systemctl stop stem && sudo stem restore stem-backup.tar.gz",
				Output:  "State restored from stem-backup.tar.gz into /var/lib/stem",
			},
		},
		SeeAlso: []string{"backup"},
	}
}

// SetupCommand documents the setup subcommand.
func SetupCommand() CommandHelp {
	return CommandHelp{
		Name:    "setup",
		Summary: "Create the administrator account without the browser",
		Description: `The setup command creates the administrator account for a headless or
scripted install. --generate-password prints a random password once;
--password-stdin reads the first line of standard input. The password must pass
the same policy as the setup page. --updates is the choice the setup page asks
for: on (the default) looks for newer releases and shows them in Settings >
Updates, off never calls out. The data directory is STEM_DATA_DIR, else the
installed service's.

Stop the service first: the command refuses while the daemon holds the data
directory. Run it as root or as the service account. A daemon that is already
set up is refused; reset a forgotten password with recovery from the sign-in
page. Without this command, an unclaimed daemon is set up in the browser with
the one-time code it writes to <data directory>/setup/setup-code.

The packages run two more verbs as an administrator.
stem setup link [--open] [--wait DURATION] prints the first-run link, the
setup page with that code filled in, so nobody has to read the file; --open
shows it in the browser of the user at the console instead. It exits 3 once the
administrator account exists and 4 when the service has no current code.
stem setup reset removes the setup-code directory so the service recreates it
under its own account when it next starts.`,
		Usage: "stem setup [--username NAME] [--updates on|off] (--generate-password | --password-stdin) | setup link [--open] [--wait DURATION] | setup reset",
		Flags: []FlagHelp{
			{
				Short:      "",
				Long:       "--generate-password",
				Type:       TypeBoolean,
				Default:    "false",
				Required:   false,
				TechDesc:   "Generate a random 24-character password and print it once",
				LaymanDesc: "Make up a strong password and show it once",
			},
			{
				Short:      "",
				Long:       "--password-stdin",
				Type:       TypeBoolean,
				Default:    "false",
				Required:   false,
				TechDesc:   "Read the password from the first line of standard input",
				LaymanDesc: "Use the password piped in, for scripts",
			},
			{
				Short:      "",
				Long:       "--updates",
				Type:       TypeString,
				Default:    "on",
				Required:   false,
				TechDesc:   `Check for updates, "on" or "off"; saved before the account is created, so an off install never calls out`,
				LaymanDesc: "Choose off for a site with no internet access",
			},
			{
				Short:      "",
				Long:       "--username",
				Type:       TypeString,
				Default:    "admin",
				Required:   false,
				TechDesc:   "Administrator username",
				LaymanDesc: "The name to sign in with",
			},
		},
		Examples: []Example{
			{
				Desc:    "Set up a packaged install and print a generated password",
				Command: "sudo systemctl stop stem && sudo stem setup --generate-password && sudo systemctl start stem",
				Output:  "Administrator \"admin\" created. Password (shown once, store it now):",
			},
			{
				Desc:    "Print the first-run link for the installed service",
				Command: "sudo stem setup link --wait 30s",
				Output:  "https://localhost:8444/setup#code=...",
			},
			{
				Desc:    "Set up an air-gapped install from a password file a provisioning tool wrote",
				Command: "sudo stem setup --updates off --password-stdin < stem-admin-password",
				Output:  "Administrator \"admin\" created.",
			},
		},
		SeeAlso: []string{"web", "backup"},
	}
}

// InterfaceCommand documents the interface subcommand (D-STEM-95).
func InterfaceCommand() CommandHelp {
	return CommandHelp{
		Name:    "interface",
		Summary: "List, approve or withdraw the interfaces Stem may test on, and enter a link's speed",
		Description: `Stem sends test traffic only on host interfaces an administrator approved.
The web UI (Settings > Daemon > Interfaces) lists every interface and approves
one when the administrator chooses it and re-enters the password; this command
edits the same file for a host with no browser at hand. The approvals are one name per line in
/etc/stem/interfaces (/usr/local/stem/interfaces on macOS,
%ProgramData%\stem\interfaces on Windows), which only the administrator account
may write, so approve and remove need an administrator. The
daemon reads the file before every run: a change applies at once, with no
restart.

speed tells the running daemon how fast an interface's link is, in Mbps, where its
driver does not report it, as on many virtual machines. No test runs without it. It
can also lower a reported speed, for a path slower than the link; 0 goes back to the
driver's.`,
		Usage: "stem interface (list | approve INTERFACE | remove INTERFACE | speed INTERFACE MBPS)",
		Flags: []FlagHelp{},
		Examples: []Example{
			{
				Desc:    "Approve eth1 for test traffic",
				Command: "sudo stem interface approve eth1",
				Output:  "Approved eth1: Stem may send test traffic on it now.",
			},
			{
				Desc:    "List the approved interfaces",
				Command: "stem interface list",
				Output:  "eth1",
			},
			{
				Desc:    "Test on a virtual machine whose driver reports no speed",
				Command: "stem interface speed eth1 1000",
				Output:  "Tests on eth1 go by 1000 Mbps, entered by the operator.",
			},
		},
		SeeAlso: []string{"test", "reflect", "web"},
	}
}

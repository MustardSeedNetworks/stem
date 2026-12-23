package help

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

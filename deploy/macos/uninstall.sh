#!/bin/bash
#
# Remove Stem from macOS:  sudo /usr/local/stem/uninstall.sh [--purge]
#
# Without --purge the launchd services and the binary are removed, and
# auth/, certs/, data/ and logs/ stay in /usr/local/stem
# so a later install picks them up. --purge deletes /usr/local/stem entirely.
#
set -euo pipefail

INSTALL_DIR="/usr/local/stem"
PURGE=false

die() { echo "error: $*" >&2; exit 1; }

case "${1:-}" in
    "") ;;
    --purge) PURGE=true ;;
    --help|-h) echo "usage: sudo $0 [--purge]"; exit 0 ;;
    *) die "unknown option: $1" ;;
esac
[[ "$(uname)" == "Darwin" ]] || die "this script is for macOS"
[[ $EUID -eq 0 ]] || die "run as root: sudo $0"

# An update that was cut off is finished first: what it left could not be
# finished without the binary, and the data is kept for a later install.
if [[ "$PURGE" != true && -x "$INSTALL_DIR/stem" ]]; then
    "$INSTALL_DIR/stem" update --settle \
        || die "an update was cut off and could not be finished (shown above). Run 'sudo stem update' first, or remove everything with 'sudo $0 --purge'."
fi

# Remove the certificate trust while the binary that knows how still exists.
# Nothing trusted is not an error worth stopping for, but whatever it says is
# shown.
if [[ -x "$INSTALL_DIR/stem" ]]; then
    echo "Removing Stem's certificate from the System keychain; if it is the last one this Mac trusts, macOS asks for an administrator's password in a window."
    "$INSTALL_DIR/stem" install-ca --uninstall \
        || echo "warning: could not remove Stem's certificate from the trust store (shown above); if it was trusted, run: sudo $INSTALL_DIR/stem install-ca --uninstall" >&2
fi

launchctl bootout system/com.stem 2>/dev/null || true
launchctl bootout system/com.stem.update 2>/dev/null || true
launchctl bootout system/com.stem.update-boot 2>/dev/null || true
pkill -f "$INSTALL_DIR/stem web" 2>/dev/null || true
rm -f /Library/LaunchDaemons/com.stem.plist /Library/LaunchDaemons/com.stem.update.plist \
    /Library/LaunchDaemons/com.stem.update-boot.plist
# The link the installer made, and not a file someone else put there.
if [[ "$(readlink /usr/local/bin/stem)" == "$INSTALL_DIR/stem" ]]; then
    rm -f /usr/local/bin/stem
fi
# The Applications entry the .pkg installs, which runs `stem open`.
rm -rf /Applications/Stem.app

# Where install-ca records what it trusted; empty once that trust is gone.
rmdir "/Library/Application Support/Stem" 2>/dev/null || true

# Forget the package receipts, or macOS still lists Stem as installed.
for id in com.stem.pkg com.stem.trust.pkg com.stem.autoupdate.pkg com.stem.open-setup.pkg; do
    pkgutil --forget "$id" >/dev/null 2>&1 || true
done

if [[ "$PURGE" == true ]]; then
    rm -rf "$INSTALL_DIR"
    echo "Removed $INSTALL_DIR, including configuration, credentials and data."
else
    rm -f "$INSTALL_DIR/stem" "$INSTALL_DIR/stem.bak"
    echo "Removed the service and binary. Configuration, credentials and data are"
    echo "kept in $INSTALL_DIR; run 'sudo $0 --purge' to delete them."
fi

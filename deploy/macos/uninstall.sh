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

# An update that was cut off can leave the data of two versions, and only the
# installed stem can put that right. So that comes first, while the update's files
# and the service are still here. If it cannot, nothing is removed: the data would
# be no use to a later install.
finish_update() {
    [[ -x "$INSTALL_DIR/stem" ]] || return 0
    if pgrep -f "(^|/)stem update( |$)" >/dev/null; then
        die "an update of Stem is running. Nothing was removed; try again when it is done."
    fi
    launchctl bootout system/com.stem.update 2>/dev/null || true
    launchctl bootout system/com.stem.update-boot 2>/dev/null || true
    # A run in progress would hold the update up. The service stays loaded,
    # because finishing the update starts it again.
    launchctl kill SIGTERM system/com.stem 2>/dev/null || true
    for _ in $(seq 30); do
        pgrep -f "^$INSTALL_DIR/stem web( |$)" >/dev/null || break
        sleep 1
    done
    "$INSTALL_DIR/stem" update --settle && return 0
    # Only an update that still waits holds the removal back, not a program that
    # cannot run: that one could not finish it either.
    local unfinished=0
    "$INSTALL_DIR/stem" update --unfinished || unfinished=$?
    [[ $unfinished -eq 3 ]] || return 0
    if [[ "$PURGE" == true ]]; then
        echo "warning: an update that was cut off could not be finished; removing everything all the same." >&2
        return 0
    fi
    for label in com.stem.update com.stem.update-boot; do
        launchctl bootstrap system "/Library/LaunchDaemons/$label.plist" 2>/dev/null || true
    done
    launchctl kickstart system/com.stem 2>/dev/null || true
    die "an update that was cut off could not be finished (shown above). Nothing was removed. Run 'sudo stem update', then uninstall again. To delete Stem and all its data instead, run: sudo $0 --purge"
}
finish_update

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
    # What the updater keeps beside the data, copies of it included.
    for dir in /usr/local /var/db; do
        rm -rf "$dir/.stem-rollback" "$dir/.stem-moving" "$dir/.stem-updating" "$dir"/.stem-update-* "$dir"/.stem-taken-*
    done
    echo "Removed $INSTALL_DIR, including configuration, credentials and data."
else
    rm -f "$INSTALL_DIR/stem" "$INSTALL_DIR/stem.bak"
    echo "Removed the service and binary. Configuration, credentials and data are"
    echo "kept in $INSTALL_DIR; run 'sudo $0 --purge' to delete them."
fi

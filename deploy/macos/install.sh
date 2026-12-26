#!/bin/bash
#
# Install Stem on macOS as a launchd daemon. Run from the unpacked release
# archive:  sudo ./install.sh [path/to/stem]
#
set -euo pipefail

INSTALL_DIR="/usr/local/stem"
DAEMON_PLIST="/Library/LaunchDaemons/com.stem.plist"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BINARY="${1:-$SCRIPT_DIR/stem}"

die() { echo "error: $*" >&2; exit 1; }

[[ "${1:-}" == "--help" || "${1:-}" == "-h" ]] && { echo "usage: sudo $0 [path/to/stem]"; exit 0; }
[[ "$(uname)" == "Darwin" ]] || die "this script is for macOS; use the .deb or .rpm on Linux"
[[ $EUID -eq 0 ]] || die "run as root: sudo $0"
[[ -f "$BINARY" ]] || die "stem binary not found at $BINARY"
[[ -f "$SCRIPT_DIR/launchd/com.stem.plist" ]] || die "launchd/com.stem.plist is missing from the archive"
[[ ! -e "$INSTALL_DIR/stem" ]] || die "stem is already installed in $INSTALL_DIR; run ./upgrade.sh"

PRODUCT=stem
log() { echo "$1"; }
# shellcheck source=deploy/launchd/launchd-jobs.sh
. "$SCRIPT_DIR/launchd/launchd-jobs.sh"
note_jobs

mkdir -p "$INSTALL_DIR/logs"
install -m 755 "$BINARY" "$INSTALL_DIR/stem"
chown -R root:wheel "$INSTALL_DIR"

# As the .pkg does: `stem` on the PATH, and a file someone else put there stays.
COMMAND_LINK="/usr/local/bin/stem"
mkdir -p "$(dirname "$COMMAND_LINK")"
if [[ ! -e "$COMMAND_LINK" && ! -L "$COMMAND_LINK" ]]; then
    ln -s "$INSTALL_DIR/stem" "$COMMAND_LINK"
elif [[ "$(readlink "$COMMAND_LINK")" != "$INSTALL_DIR/stem" ]]; then
    echo "warning: $COMMAND_LINK is not this install's; run $INSTALL_DIR/stem instead" >&2
fi

install -m 644 -o root -g wheel "$SCRIPT_DIR/launchd/com.stem.plist" "$DAEMON_PLIST"
# The daily update check exits before any network call until an operator
# runs `stem update --mode automatic` and first-run setup is complete.
for label in com.stem.update com.stem.update-boot; do
    install -m 644 -o root -g wheel "$SCRIPT_DIR/launchd/$label.plist" "/Library/LaunchDaemons/$label.plist"
done

# The service creates its setup-code directory afresh, locked down as it
# requires, even after an earlier manual run left one behind.
"$INSTALL_DIR/stem" setup reset >/dev/null || true
start_jobs || exit 1
if [[ "$SERVICE_WANTED" != yes ]]; then
    echo "Stem is installed."
    exit 0
fi

sleep 3
pgrep -f "$INSTALL_DIR/stem web" >/dev/null \
    || die "service loaded but is not running; see $INSTALL_DIR/logs/stem.error.log"

echo "Stem $("$INSTALL_DIR/stem" version 2>/dev/null || echo unknown) is running."
link_status=0
link=$("$INSTALL_DIR/stem" setup link --wait 30s 2>/dev/null) || link_status=$?
case "$link_status" in
    0)
        echo "Finish setup in your browser (the link works once, for 15 minutes):"
        echo "  $link"
        ;;
    3) echo "Sign in at https://localhost:8444" ;;
    *) echo "Open https://localhost:8444; the setup page explains how to finish setup." ;;
esac
echo "Logs: $INSTALL_DIR/logs/"

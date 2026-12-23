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

stopped=""
stop_update_jobs() {
    local name
    for name in com.stem.update com.stem.update-boot; do
        if launchctl print "system/$name" >/dev/null 2>&1; then
            [[ " $stopped " == *" $name "* ]] || stopped="$stopped $name"
            launchctl bootout "system/$name" 2>/dev/null || true
        fi
    done
}

# Until the removal goes ahead, every way out starts again what was stopped.
start_again() {
    local name
    for name in $stopped; do
        launchctl print "system/$name" >/dev/null 2>&1 ||
            launchctl bootstrap system "/Library/LaunchDaemons/$name.plist" ||
            echo "warning: could not start $name again; run: sudo launchctl bootstrap system /Library/LaunchDaemons/$name.plist" >&2
    done
    if launchctl print system/com.stem >/dev/null 2>&1; then
        launchctl kickstart system/com.stem ||
            echo "warning: could not start the service again; run: sudo launchctl kickstart system/com.stem" >&2
    fi
}

# An update is running while its updater is, or the installer it started, or the
# package's own scripts, which outlive both.
updating() {
    pgrep -f '(^|/)stem update( |$)|/\.stem-(update-|rollback/)|/com\.stem[^ ]*/(pre|post)install( |$)' >/dev/null
}

# --purge deletes everything, so an update that runs is ended, not finished. The
# installer cannot be stopped halfway, so this waits for it: it would put files back.
# Its scripts load the jobs again.
end_update() {
    for _ in $(seq 300); do
        stop_update_jobs
        pkill -KILL -f '(^|/)stem update( |$)' || true
        updating || return 0
        sleep 1
    done
    echo "error: the update of Stem that is running does not end. Nothing was removed; try again when it is done." >&2
    exit 1
}

# An update that was cut off can leave the data of two versions, and only the
# installed stem can put that right. So that comes first, while the update's files
# and the service are still here. If it cannot, nothing is removed: the data would
# be no use to a later install.
finish_update() {
    if [[ "$PURGE" != true ]] && updating; then
        echo "error: an update of Stem is running. Nothing was removed; try again when it is done." >&2
        exit 1
    fi
    trap start_again EXIT
    trap 'exit 1' HUP INT TERM
    if [[ "$PURGE" == true ]]; then
        end_update
    elif [[ -x "$INSTALL_DIR/stem" ]]; then
        settle_update
    fi
    trap - EXIT HUP INT TERM
}

settle_update() {
    stop_update_jobs
    # A run in progress would hold the update up. The service stays loaded,
    # because finishing the update starts it again.
    launchctl kill SIGTERM system/com.stem 2>/dev/null || true
    for _ in $(seq 30); do
        pgrep -f "^$INSTALL_DIR/stem web( |$)" >/dev/null || break
        sleep 1
    done
    local unfinished=0
    "$INSTALL_DIR/stem" update --settle || true
    # It passes over what it cannot read, so ask all the same.
    "$INSTALL_DIR/stem" update --unfinished || unfinished=$?
    # 3 is an update or a rollback that is unfinished, and 4 that it cannot tell.
    # With any other status the program does not work, and could not finish an
    # update either.
    case $unfinished in
    0) ;;
    3 | 4)
        echo "error: Nothing was removed: an update that was cut off is not finished, or that cannot be told (shown above)." >&2
        echo "error: Do what it says, then uninstall again. To delete Stem and all its data instead, run: sudo $0 --purge" >&2
        exit 1
        ;;
    *)
        echo "warning: Stem could not be asked about an unfinished update (status $unfinished); removing it all the same." >&2
        ;;
    esac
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
    # What the updater keeps beside the data, copies of it included: only its exact
    # names, only root's own and no links, in a folder only root can change, and
    # nothing on another file system.
    for dir in /usr/local /var/db; do
        [[ -n "$(find "$dir" -maxdepth 0 -user 0 ! -perm +022 2>/dev/null)" ]] || continue
        LC_ALL=C find -E "$dir" -mindepth 1 -maxdepth 1 -user 0 \
            \( -type d -regex '.*/\.stem-(rollback|moving|updating|update-([A-Z2-7]{26}|[0-9]{1,10})|taken-[0-9a-f]{16}-old)' \
            -o -type f -regex '.*/\.stem-taken-[0-9a-f]{16}' \) -print |
            while IFS= read -r path; do
                if [[ "$(stat -f %d "$path")" != "$(stat -f %d "$dir")" ]] || ! rm -rfx "$path"; then
                    echo "warning: could not delete $path" >&2
                fi
            done
    done
    echo "Removed $INSTALL_DIR, including configuration, credentials and data."
else
    rm -f "$INSTALL_DIR/stem" "$INSTALL_DIR/stem.bak"
    echo "Removed the service and binary. Configuration, credentials and data are"
    echo "kept in $INSTALL_DIR; run 'sudo $0 --purge' to delete them."
fi

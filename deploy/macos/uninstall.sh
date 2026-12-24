#!/bin/bash
#
# Remove Stem from macOS:  sudo /usr/local/stem/uninstall.sh [--purge]
#
# Without --purge the launchd services and the binary are removed, and
# auth/, certs/, data/ and logs/ stay in /usr/local/stem
# so a later install picks them up. --purge deletes /usr/local/stem entirely.
# A purge deletes the license with all other data, so keep the license key.
#
set -euo pipefail

INSTALL_DIR="/usr/local/stem"
SELF=$(printf %q "$0")
# sudo can keep the caller's PATH, where these tools may be other versions.
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
PURGE=false

die() { echo "error: $*" >&2; exit 1; }

case "${1:-}" in
    "") ;;
    --purge) PURGE=true ;;
    --help|-h) echo "usage: sudo $SELF [--purge]"; echo "A purge deletes the license with all other data, so keep the license key."; exit 0 ;;
    *) die "unknown option: $1" ;;
esac
[[ "$(uname)" == "Darwin" ]] || die "this script is for macOS"
[[ $EUID -eq 0 ]] || die "run as root: sudo $SELF"

stopped=""
held=""
service_ran=false
stop_update_jobs() {
    local name
    for name in com.stem.update com.stem.update-boot; do
        if launchctl print "system/$name" >/dev/null 2>&1; then
            [[ " $stopped " == *" $name "* ]] || stopped="$stopped $name"
            launchctl bootout "system/$name" 2>/dev/null || true
        fi
    done
}

# The updaters that end_update holds; empty when it holds none.
signal_held() {
    local pid
    for pid in $held; do kill "-$1" "$pid" 2>/dev/null || true; done
}

# Until the removal goes ahead, every way out starts again what was stopped, and
# nothing else: a service that was not running stays that way.
start_again() {
    local name
    signal_held CONT
    for name in $stopped; do
        launchctl print "system/$name" >/dev/null 2>&1 ||
            launchctl bootstrap system "/Library/LaunchDaemons/$name.plist" ||
            echo "warning: could not start $name again; run: sudo launchctl bootstrap system /Library/LaunchDaemons/$name.plist" >&2
    done
    if [[ "$service_ran" == true ]]; then
        launchctl kickstart system/com.stem ||
            echo "warning: could not start the service again; run: sudo launchctl kickstart system/com.stem" >&2
    fi
}

# The updates that run: root's processes of the installed program, or of one an
# update has since replaced, with "update" as an argument; options may come before
# it. The updater refuses to run from anywhere else. Other programs can have the same
# words somewhere in their arguments.
updaters() {
    local pid program
    for pid in $(pgrep -U 0 -f '(^|/)stem (.* )?update( |$)'); do
        [[ "$(ps -o ucomm= -p "$pid" | tr -d ' ')" == stem ]] || continue
        program=$(lsof -a -p "$pid" -d txt -Fn 2>/dev/null | sed -n '/^n/{s///p;q;}') || true
        [[ "$program" == "$INSTALL_DIR/stem" || ! -e "$program" ]] && echo "$pid"
    done
    return 0
}

# An installer with one of the updater's packages, or a downloaded one, or that
# package's own scripts, which outlive the installer.
installing() {
    pgrep -U 0 -f '^([^ ]*/)?installer .*(/\.stem-(update-|rollback/)|[/ ]stem-[0-9][^/ ]*\.pkg( |$))|^([^ ]*/)?[a-z]*sh ([^ ]+ )*[^ ]*/com\.stem[^/ ]*/(pre|post)install( |$)' >/dev/null
}

updating() {
    installing || [[ -n "$(updaters)" ]]
}

# --purge deletes everything, so an update that runs is ended, not finished. An
# installer cannot be stopped halfway and would put files back, so this waits for
# it. Its scripts load the jobs again, so it is over only when nothing has run for
# five seconds.
end_update() {
    local calm=0
    for _ in $(seq 300); do
        held=$(updaters)
        # Held while this looks, an updater cannot start an installer.
        signal_held STOP
        if installing; then
            signal_held CONT
            held=""
            calm=0
        elif [[ -n "$held" ]]; then
            signal_held TERM
            signal_held CONT
            sleep 3
            held=$(updaters)
            installing || signal_held KILL
            held=""
            calm=0
        else
            stop_update_jobs
            calm=$((calm + 1))
            [[ "$calm" -le 5 ]] || return 0
        fi
        sleep 1
    done
    echo "error: the update of Stem that is running does not end. Nothing was removed; run this again with --purge, or restart the Mac." >&2
    exit 1
}

# An update that was cut off can leave the data of two versions, and only the
# installed stem can put that right. So that comes first, while the update's files
# and the service are still here. If it cannot, nothing is removed: the data would
# be no use to a later install.
finish_update() {
    if [[ "$PURGE" != true ]] && updating; then
        echo "error: an update of Stem is running. Nothing was removed; try again when it is done. If it does not end, restart the Mac." >&2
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
    if updating; then # started since the first look
        echo "error: an update of Stem is running. Nothing was removed; try again when it is done. If it does not end, restart the Mac." >&2
        exit 1
    fi
    if launchctl print system/com.stem 2>/dev/null | grep -E '^[[:space:]]*pid = ' >/dev/null; then
        service_ran=true
    fi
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
        echo "error: Do what it says, then uninstall again. To delete Stem and all its data instead, run: sudo $SELF --purge" >&2
        exit 1
        ;;
    *)
        echo "warning: Stem could not be asked about an unfinished update (status $unfinished); removing it all the same." >&2
        ;;
    esac
}
finish_update

# still_trusted PRODUCT NAME RECORD UNTRUSTED: succeeds if a certificate on root's
# record is still in the System keychain, after naming each of them and the command
# that removes them. install-ca keeps on its record what it could not remove.
# UNTRUSTED is false if install-ca failed. The uninstall scripts of Seed, Stem, NIAC
# and Trellis share this function word for word.
still_trusted() {
    local product=$1 name=$2 record=$3 untrusted=$4
    local recorded="" stored hash left=""
    if [[ -f "$record" ]]; then
        recorded=$(awk '/BEGIN CERTIFICATE/ { c = "openssl x509 -noout -fingerprint -sha256" }
            c { print | c }
            /END CERTIFICATE/ { close(c); c = "" }' "$record" | sed 's/.*=//; s/://g')
        [[ -n "$recorded" ]] || untrusted=false
    fi
    stored=$(security find-certificate -a -Z /Library/Keychains/System.keychain) || untrusted=false
    for hash in $recorded; do
        if [[ "$stored" == *"$hash"* ]]; then
            left="$left $hash"
        fi
    done
    if [[ -n "$left" ]]; then
        echo "$product is removed, but these certificates of it, named \"$name\", are still in this Mac's System keychain, and may still be trusted:"
        for hash in $left; do
            echo "  SHA-256 $hash"
        done
        echo "To remove them, run this in Terminal on this Mac, not over ssh, and enter an administrator's password in each window macOS opens:"
        # Trust that is gone already is no reason to stop; any other failure is, and
        # keeps the record.
        cat <<'EOF'
  sudo sh -c '
    keychain=/Library/Keychains/System.keychain
    dir=$(mktemp -d) || exit 1
    trap "rm -rf \"$dir\"" EXIT
    awk -v dir="$dir" "/BEGIN CERTIFICATE/ { n++ } n { print > (dir \"/\" n) }" "$1" || exit 1
    for cert in "$dir"/*; do
      said=$(security remove-trusted-cert -d "$cert" 2>&1) || case $said in
        *"could not be found in the keychain"*) ;;
        *) echo "$said" >&2; exit 1 ;;
      esac
      hash=$(openssl x509 -in "$cert" -noout -fingerprint -sha256 | sed "s/.*=//; s/://g")
      stored=$(security find-certificate -a -Z "$keychain") && [ -n "$hash" ] || exit 1
      case $stored in
        *"$hash"*) security delete-certificate -Z "$hash" "$keychain" || exit 1 ;;
      esac
    done
EOF
        printf "    rm \"\$1\"' sh %q\n" "$record"
    elif [[ "$untrusted" == false ]]; then
        echo "$product is removed, but this Mac may still trust its certificate \"$name\"."
        echo "To remove it, open Keychain Access on this Mac, choose System, and delete every \"$name\" there."
    else
        return 1
    fi
}

# Remove the certificate trust while the binary that knows how still exists.
# Nothing trusted is not an error.
TRUST_RECORD="/Library/Application Support/Stem/trust/trusted-root.crt"
UNTRUSTED=true
if [[ -x "$INSTALL_DIR/stem" ]]; then
    echo "macOS may now ask for an administrator's password, in a window on this Mac's screen, to remove Stem's certificate. If nobody answers within 5 minutes, the rest of Stem is still removed, and the last lines here say how to remove the certificate."
    "$INSTALL_DIR/stem" install-ca --uninstall || UNTRUSTED=false
fi

launchctl bootout system/com.stem 2>/dev/null || true
launchctl bootout system/com.stem.update 2>/dev/null || true
launchctl bootout system/com.stem.update-boot 2>/dev/null || true
pkill -f "^$INSTALL_DIR/stem web( |\$)" 2>/dev/null || true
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
    # An installer that began after the last look has put files back.
    stop_update_jobs
    if updating || [[ -e /Library/LaunchDaemons/com.stem.plist ]]; then
        echo "error: an installer of Stem ran meanwhile, and its data is still here. Run this again: sudo $SELF --purge" >&2
        exit 1
    fi
    rm -rf "$INSTALL_DIR"
    # What the updater keeps beside the data, copies of it included: only its exact
    # names, only root's own and no links, in a folder only root can change, and
    # nothing on another file system.
    for dir in /usr/local /var/db; do
        [[ -e "$dir" ]] || continue
        owner="" mode=""
        read -r owner mode < <(stat -f '%u %Lp' "$dir") || true
        if [[ -z "$mode" ]]; then
            echo "warning: could not look in $dir for what the updater keeps there" >&2
            continue
        fi
        LC_ALL=C find -E "$dir" -mindepth 1 -maxdepth 1 -user 0 \
            \( -type d -regex '.*/\.stem-(rollback|moving|updating|update-([A-Z2-7]{26}|[0-9]{1,10}|replaced-data(\.new)?)|taken-[0-9a-f]{16}-old)' \
            -o -type f -regex '.*/\.(stem-taken-[0-9a-f]{16}|\.stem-taken-[0-9a-f]{16}\.tmp-[A-Z2-7]{26})' \) -print |
            while IFS= read -r path; do
                if [[ "$owner" != 0 ]] || ((8#$mode & 8#022)); then
                    echo "warning: did not delete $path, because not only root can change $dir; look at it and delete it yourself" >&2
                elif [[ "$(stat -f %d "$path")" != "$(stat -f %d "$dir")" ]] || ! rm -rfx "$path"; then
                    echo "warning: could not delete $path" >&2
                fi
            done
    done
    echo "Removed $INSTALL_DIR, including configuration, credentials and data."
else
    rm -f "$INSTALL_DIR/stem" "$INSTALL_DIR/stem.bak" "$INSTALL_DIR/LICENSE"
    echo "Removed the service and binary. Configuration, credentials and data are"
    echo "kept in $INSTALL_DIR; run 'sudo $SELF --purge' to delete them."
fi

if still_trusted Stem "The Stem Self-Signed" "$TRUST_RECORD" "$UNTRUSTED" >&2; then
    exit 1
fi

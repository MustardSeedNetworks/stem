#!/bin/sh
set -e

if ! getent group stem >/dev/null 2>&1; then
    groupadd --system stem
fi

if ! getent passwd stem >/dev/null 2>&1; then
    useradd --system \
        --gid stem \
        --home-dir /var/lib/stem \
        --no-create-home \
        --shell /usr/sbin/nologin \
        --comment "Stem Network Performance Testing" \
        stem
fi

# Notes how the operator has the units, for service-units.sh once the new files are
# there. A note that is left is from an installation that was cut off, and still counts.
# dpkg passes a word, rpm the number of versions that there will be.
NOTE=/run/stem.before-install
case "${1:-}" in
    1 | install) : >"$NOTE" ;;
    *)
        if [ ! -e "$NOTE" ]; then
            for unit in stem.service stem-update.timer stem-update.path stem-update-boot.timer stem-interface-approve.socket; do
                [ -e "/usr/lib/systemd/system/$unit" ] || continue
                enabled=$(systemctl is-enabled "$unit" 2>/dev/null) || true
                active=$(systemctl is-active "$unit" 2>/dev/null) || true
                echo "$unit ${enabled:-unknown} ${active:-unknown}"
            done >"$NOTE"
        fi
        ;;
esac

exit 0

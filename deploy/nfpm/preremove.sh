#!/bin/sh
set -e

# Stop the service only when the package is actually going away.
#
# RPM runs the OLD package's %preun *after* the NEW package's %post, so an
# unconditional stop here undid the upgrade: postinstall had just restarted
# stem, this stopped and disabled it, and the upgrade finished with the service
# down while the installer said "installed and running" (#1445). dpkg runs prerm
# before the new postinst, which is why only the .rpm broke.
#
# RPM passes the number of versions that will remain (0 on removal, 1 or more
# during an upgrade); dpkg passes a word. postremove.sh keys off the same
# convention. niac-go fixed the identical script in niac-go#2085.
case "${1:-}" in
    0 | remove | purge) ;;
    *) exit 0 ;;
esac

# Only the installed program can finish an update that was cut off, and without
# that the data may be no use to a later install. So this comes first, while
# everything still runs. The program says how to finish it, and how to remove
# Stem all the same. It exits 3 only for that: one that cannot answer could not
# finish the update either, so the removal goes ahead.
if [ -x /usr/bin/stem ]; then
    # No update may start between the answer and the removal.
    waiting=
    for unit in stem-update.timer stem-update.path stem-update-boot.timer; do
        if systemctl is-active --quiet "$unit" 2>/dev/null; then
            waiting="$waiting $unit"
            systemctl stop "$unit" || true
        fi
    done
    unfinished=0
    /usr/bin/stem update --unfinished || unfinished=$?
    if [ "$unfinished" -eq 3 ]; then
        for unit in $waiting; do
            systemctl start "$unit" || true
        done
        echo "Stem was not removed." >&2
        # dnf takes libxdp along as an unused dependency even so.
        if [ "$1" = 0 ]; then
            echo "dnf may still remove libxdp, which Stem needs. If it does, run: sudo dnf install libxdp" >&2
        fi
        exit 1
    fi
fi

# Take the certificate out of the trust store while the binary that knows how
# still exists. Nothing trusted is not an error worth stopping the removal for,
# but whatever it says is shown.
if [ -x /usr/bin/stem ]; then
    /usr/bin/stem install-ca --uninstall || \
        echo "warning: could not remove Stem's certificate from the trust store (shown above); if it was trusted, run: sudo stem install-ca --uninstall"
fi

if command -v systemctl >/dev/null 2>&1; then
    systemctl disable --now stem-update.timer >/dev/null 2>&1 || true
    systemctl disable --now stem-update.path >/dev/null 2>&1 || true
    systemctl disable --now stem-update-boot.timer >/dev/null 2>&1 || true
    systemctl disable --now stem-interface-approve.socket >/dev/null 2>&1 || true
    if systemctl is-active --quiet stem.service 2>/dev/null; then
        systemctl stop stem.service || true
    fi
    if systemctl is-enabled --quiet stem.service 2>/dev/null; then
        systemctl disable stem.service || true
    fi
fi

exit 0

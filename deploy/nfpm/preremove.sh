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
# Stem all the same. It exits 3 when an update or a rollback is unfinished and 4
# when it cannot tell. With any other status it does not work, and could not
# finish an update either, so the removal goes ahead.
if [ -x /usr/bin/stem ]; then
    # The checks stop here so that no update starts between the answer and the
    # removal. Until that goes ahead, every way out of here starts them again.
    stopped=
    start_again() {
        for unit in $stopped; do
            systemctl start "$unit" ||
                echo "warning: could not start $unit again; run: sudo systemctl start $unit" >&2
        done
    }
    trap start_again EXIT
    trap 'exit 1' HUP INT TERM
    for unit in stem-update.timer stem-update.path stem-update-boot.timer; do
        if systemctl is-active --quiet "$unit" 2>/dev/null; then
            stopped="$stopped $unit"
            systemctl stop "$unit" || true
        fi
    done
    unfinished=0
    HOME=/var/lib/stem /usr/bin/stem update --unfinished || unfinished=$?
    case $unfinished in
    0) ;;
    3 | 4)
        echo "Stem was not removed." >&2
        if [ "$unfinished" -eq 4 ]; then
            echo "If what it says above does not help, this removes Stem without asking: sudo chmod a-x /usr/bin/stem, then remove it again. To keep Stem after all, run: sudo chmod a+x /usr/bin/stem" >&2
        fi
        # dnf takes libxdp along as an unused dependency even so.
        if [ "$1" = 0 ]; then
            echo "dnf may still remove libxdp, which Stem needs. If it does, run: sudo dnf install libxdp" >&2
        fi
        exit 1
        ;;
    *)
        echo "warning: Stem could not be asked about an unfinished update (status $unfinished), so it could not finish one either. Removing it all the same." >&2
        ;;
    esac
    trap - EXIT HUP INT TERM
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

#!/bin/sh
set -e

is_purge=0
is_final_remove=0
close_firewall=0
case "$1" in
    purge)
        is_purge=1
        is_final_remove=1
        close_firewall=1
        ;;
    remove)
        is_final_remove=1
        ;;
    # rpm has no purge, so its removal keeps the data, as dpkg's remove does.
    0)
        is_final_remove=1
        close_firewall=1
        ;;
esac

if [ "$is_final_remove" -eq 1 ]; then
    rm -f /etc/systemd/system/stem.service.d/10-af-xdp-capability.conf
    rmdir /etc/systemd/system/stem.service.d 2>/dev/null || true
fi

if [ "$1" = purge ] && [ -e /usr/share/debconf/confmodule ]; then
    . /usr/share/debconf/confmodule
    db_purge
    db_stop
fi

if [ "$close_firewall" -eq 1 ]; then
    if command -v ufw >/dev/null 2>&1; then
        ufw delete allow 8444/tcp >/dev/null 2>&1 || true
    fi
    if command -v firewall-cmd >/dev/null 2>&1 && systemctl is-active --quiet firewalld 2>/dev/null; then
        firewall-cmd --permanent --remove-port=8444/tcp >/dev/null 2>&1 || true
        firewall-cmd --reload >/dev/null 2>&1 || true
    fi
fi

if [ "$is_purge" -eq 1 ]; then
    if getent passwd stem >/dev/null 2>&1; then
        userdel stem >/dev/null 2>&1 || true
    fi
    if getent group stem >/dev/null 2>&1; then
        groupdel stem >/dev/null 2>&1 || true
    fi

    rm -rf /etc/stem /var/lib/stem /var/log/stem
    # What the updater keeps beside the data, copies of it included.
    rm -rf /var/lib/.stem-rollback /var/lib/.stem-update-* /var/lib/.stem-taken-* /var/lib/.stem-moving /var/lib/.stem-updating
elif [ "$is_final_remove" -eq 1 ]; then
    echo "Stem removed. Its data is kept in /var/lib/stem, its settings in /etc/stem and its logs in /var/log/stem."
fi

if command -v systemctl >/dev/null 2>&1; then
    systemctl daemon-reload || true
fi

exit 0

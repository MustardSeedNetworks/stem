#!/bin/sh
set -e

# dpkg takes back an upgrade that failed after preinstall.sh. The next one notes afresh
# how the operator has the units.
if [ "$1" = abort-upgrade ]; then
    rm -f /run/stem.before-install
fi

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
    # What the updater keeps beside the data, copies of it included: only its exact
    # names, only root's own and no links, and nothing that is, or has in it, another
    # file system or a bind mount. Where the mounts cannot be read, nothing is deleted.
    updater_files() {
        LC_ALL=C find /var/lib -regextype posix-extended -mindepth 1 -maxdepth 1 -user 0 \
            \( -type d -regex '.*/\.stem-(rollback|moving|updating|update-([A-Z2-7]{26}|[0-9]{1,10}|replaced-data(\.new)?)|taken-[0-9a-f]{16}-old)' \
            -o -type f -regex '.*/\.(stem-taken-[0-9a-f]{16}|\.stem-taken-[0-9a-f]{16}\.tmp-[A-Z2-7]{26})' \) "$@"
    }
    updater_files -exec grep -q / /proc/self/mountinfo \; \
        ! -exec grep -q ' {}[/ ]' /proc/self/mountinfo \; \
        -exec rm -rf --one-file-system --preserve-root=all {} + || true
    left=$(updater_files -print) || true
    if [ -n "$left" ]; then
        echo "warning: could not delete all the updater kept; look at these and delete them yourself:" >&2
        echo "$left" >&2
    fi
elif [ "$is_final_remove" -eq 1 ]; then
    echo "Stem removed. Its data is kept in /var/lib/stem, its settings in /etc/stem and its logs in /var/log/stem."
fi

if command -v systemctl >/dev/null 2>&1; then
    [ ! -d /run/systemd/system ] || systemctl daemon-reload || true
fi

exit 0

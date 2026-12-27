#!/bin/sh
set -e

# dpkg calls this when preremove.sh refused the removal. Nothing was stopped,
# and starting the service again would run it on a half-finished update.
if [ "${1:-}" = abort-remove ]; then
    exit 0
fi

BINARY=/usr/bin/stem
CONFIG_DIR=/etc/stem
AF_XDP_DROPIN_DIR=/etc/systemd/system/stem.service.d
AF_XDP_DROPIN="$AF_XDP_DROPIN_DIR/10-af-xdp-capability.conf"

# RPM passes 1 on a fresh install and 2 or more on an upgrade; dpkg passes
# "configure" plus the previously configured version, empty on a fresh install.
fresh_install=no
case "${1:-}" in
    1) fresh_install=yes ;;
    configure) [ -z "${2:-}" ] && fresh_install=yes ;;
esac

# A .deb asks at install whether to turn automatic updates on
# (debconf-config.sh). A choice already saved from Settings or the CLI wins.
# Load the confmodule before anything is echoed: until db_stop, stdout is the
# debconf protocol.
automatic_updates=off
if [ "${1:-}" = configure ] && [ -e /usr/share/debconf/confmodule ]; then
    . /usr/share/debconf/confmodule
    answer=false
    if db_get stem/automatic-updates; then
        answer="$RET"
    fi
    db_stop
    if [ "$answer" = true ] && [ ! -e /var/lib/stem/update.json ]; then
        if "$BINARY" update --mode automatic >/dev/null; then
            automatic_updates=on
        else
            echo "warning: could not turn automatic updates on; turn them on in Settings > Updates."
        fi
    fi
fi

if [ ! -f "$CONFIG_DIR/environment" ]; then
    cat > "$CONFIG_DIR/environment" <<'EOF'
# Stem environment variables
# The administrator account is not set here: as root, `stem setup link` prints
# the first-run link, or stop the service and run `stem setup --generate-password`.
# STEM_LICENSE_KEY=your-license-key
EOF
    chown root:stem "$CONFIG_DIR/environment"
    chmod 600 "$CONFIG_DIR/environment"
fi

# The daemon refuses an approvals file someone other than root could have
# written, and its contents may not be an administrator's: set it aside, so the
# service starts with an empty list that Settings > Daemon > Interfaces fills.
APPROVALS="$CONFIG_DIR/interfaces"
if [ -L "$APPROVALS" ] || [ -n "$(find "$CONFIG_DIR" "$APPROVALS" -prune \( ! -user 0 -o -perm -020 -o -perm -002 \) 2>/dev/null)" ]; then
    chown root:stem "$CONFIG_DIR"
    chmod 750 "$CONFIG_DIR"
    if [ -L "$APPROVALS" ] || [ -e "$APPROVALS" ]; then
        mv -f "$APPROVALS" "$APPROVALS.untrusted"
        echo "warning: $APPROVALS was writable by an account other than root, so it is now $APPROVALS.untrusted."
        echo "  Approve the interfaces again in Settings > Daemon > Interfaces."
    fi
fi

if command -v setcap >/dev/null 2>&1; then
    capabilities=cap_net_raw,cap_net_admin,cap_net_bind_service
    if ldd "$BINARY" 2>/dev/null | grep -q libbpf && \
        command -v capsh >/dev/null 2>&1 && capsh --has-b=cap_bpf >/dev/null 2>&1; then
        capabilities="$capabilities,cap_bpf"
        install -d -m 755 "$AF_XDP_DROPIN_DIR"
        printf '%s\n' '[Service]' 'AmbientCapabilities=CAP_BPF' > "$AF_XDP_DROPIN"
    else
        rm -f "$AF_XDP_DROPIN"
    fi
    setcap "$capabilities=+ep" "$BINARY" || \
        echo "warning: could not set capabilities on $BINARY"
else
    rm -f "$AF_XDP_DROPIN"
    echo "warning: setcap not found; install libcap/libcap2-bin for non-root packet tests"
fi

if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
    ufw allow 8444/tcp comment 'Stem WebUI HTTPS' >/dev/null 2>&1 || true
fi

if command -v firewall-cmd >/dev/null 2>&1 && systemctl is-active --quiet firewalld 2>/dev/null; then
    firewall-cmd --permanent --add-port=8444/tcp >/dev/null 2>&1 || true
    firewall-cmd --reload >/dev/null 2>&1 || true
fi

running=no
if command -v systemctl >/dev/null 2>&1; then
    [ ! -d /run/systemd/system ] || systemctl daemon-reload || true
    SERVICE=stem
    # shellcheck source=deploy/nfpm/service-units.sh
    . /usr/share/stem/service-units.sh
    # Missing on dpkg only, if it finishes an upgrade after a restart.
    [ -z "${2:-}" ] || note_again stem.service stem-update.timer stem-update.path stem-update-boot.timer stem-interface-approve.socket
    keep_unit stem.service enable || true
    state=$(service_state)
    # Such as in a system image that is being built: the units are enabled for its first
    # boot, and there is nothing to start.
    [ -d /run/systemd/system ] || state=image
    # The root helper that records interface approvals for the stem account
    # (ADR-0013): socket-activated, so nothing runs until one is asked for.
    keep_unit stem-interface-approve.socket enable --now || true
    # The daily update run and the Install trigger exit before any network
    # call until an operator turns updates on, so a first install enables both:
    # Settings > Updates then needs no root.
    keep_unit stem-update.timer enable --now || true
    # The service starts this one. enable only adds links; reenable makes them match
    # the [Install] section of the unit installed now.
    keep_unit stem-update.path reenable || true
    # Finishes an update that was cut off. It runs at once when it is started, so
    # that comes last.
    keep_unit stem-update-boot.timer enable || true
    if [ "$state" = start ] && systemctl is-active --quiet stem.service 2>/dev/null; then
        systemctl stop stem.service || true
    fi
    # The service creates its setup-code directory afresh, under its own
    # account, when it starts: this repairs one an earlier manual run left
    # with the wrong owner.
    [ "$state" = masked ] || [ "$state" = image ] || "$BINARY" setup reset >/dev/null || true
    [ "$state" != start ] || systemctl start stem.service || true
    restart_timer stem-update-boot.timer

    # `systemctl start` returns as soon as a Type=simple process forks, so an
    # immediate is-active reads `active` for the moment before an unconfigured
    # daemon exits 1. Give it a beat, then report what is actually true --
    # saying "installed successfully" over a unit that is respinning is how a
    # crash-looping install went unnoticed for 34,763 restarts.
    # Integer sleeps only: this runs under whatever /bin/sh the distro ships.
    i=0
    [ "$state" = start ] || running="$state"
    while [ "$state" = start ] && [ "$i" -lt 5 ]; do
        if systemctl is-active --quiet stem.service 2>/dev/null; then
            running=yes
        else
            running=no
            break
        fi
        i=$((i + 1))
        sleep 1
    done
else
    running=unknown
fi

echo ""
echo "=============================================="
if [ "$running" = yes ]; then
    echo "  Stem is installed and running"
elif [ "$running" = unknown ]; then
    echo "  Stem is installed (no systemd on this host)"
elif [ "$running" != no ]; then
    echo "  Stem is installed"
else
    echo "  Stem is installed but NOT RUNNING"
fi
echo "=============================================="
echo ""

if [ "$running" = no ]; then
    echo "The service could not start. The end of its log:"
    journalctl --unit=stem.service --lines=4 --output=cat --no-pager 2>/dev/null || true
    cat <<'EOF'

More of it:
  journalctl -u stem -n 20 --no-pager

Settings are in /etc/stem/environment. Fix what the log names, then restart
the stem service.

EOF
elif [ "$running" = image ]; then
    if systemctl is-enabled --quiet stem.service 2>/dev/null; then
        echo "systemd is not running here, so Stem was not started. It starts at the next boot."
        echo "Then \`sudo stem setup link\` prints the link that finishes setup."
        echo ""
    fi
elif [ "$running" = stopped ] || [ "$running" = masked ]; then
    say_state "$running"
    echo ""
else
    # The first-run link carries the one-time setup code, which only root and
    # the stem account can read, so the operator never has to. Once the account
    # exists there is nothing to set up: point at the sign-in page instead.
    link_status=1
    if [ "$running" = yes ]; then
        link_status=0
        link=$("$BINARY" setup link --wait 30s 2>/dev/null) || link_status=$?
    fi
    case "$link_status" in
        0)
            echo "Finish setup in your browser (the link works once, for 15 minutes):"
            echo "  $link"
            echo "From another computer, use this host's name or address in place of localhost."
            ;;
        3) echo "Sign in at https://localhost:8444" ;;
        *)
            echo "Web interface: https://localhost:8444 (self-signed certificate)"
            echo "The setup page explains how to finish setup once the stem service is running."
            ;;
    esac
    echo ""
    echo "Browser warns the connection is not private? In the web UI open"
    echo "  Settings > Daemon > Trust this certificate (or the link under the"
    echo "  sign-in form) on the computer you browse from, and install the download there."
    echo ""
    if [ "$automatic_updates" = on ]; then
        echo "Automatic updates are on: new releases install daily."
        echo "  Turn them off in Settings > Updates."
        echo ""
    elif [ "$fresh_install" = yes ]; then
        echo "Updates are off: Stem makes no update request. To be told about new"
        echo "  releases, or to install them daily, open Settings > Updates."
        echo ""
    fi
fi

cat <<'EOF'
Commands:
  View logs:  journalctl -u stem -f
  CLI help:   stem --help

EOF

rm -f /run/stem.before-install

exit 0

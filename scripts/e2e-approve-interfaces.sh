#!/bin/sh
# e2e-approve-interfaces.sh DIR — write DIR/interfaces approving every
# interface this host has, for a daemon the browser suites start with
# --interface-policy-file DIR/interfaces (D-STEM-95). The suites test runs,
# not the approval gate; e2e/interface-approval.spec.ts covers the prompt.
set -eu
if [ "$#" -ne 1 ]; then
  printf 'usage: %s DIR\n' "$0" >&2
  exit 2
fi
if [ -d /sys/class/net ]; then
  names=$(ls /sys/class/net)
else
  names=$(ifconfig -l | tr ' ' '\n')
fi
(umask 022 && printf '%s\n' "$names" >"$1/interfaces")

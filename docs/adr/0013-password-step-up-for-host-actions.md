# ADR-0013: Password step-up for actions that change the host

**Status:** Accepted (2026-12-14)

## Context

The owner wants every normal setup and use task done from the web UI by a
signed-in administrator, never `sudo stem …` in a terminal (msn-owner-decisions
§29, 2026-12-09). A browser cannot raise operating-system privileges, so the
daemon does the privileged work and Stem has to decide who may ask for it.
Until now a live browser session was enough for every action. A session
cookie left in an unlocked browser, or stolen, would then be enough to restart
the service or, once interface approval lands, send test traffic on a new
network.

NIAC decided the same question first (niac-go ADR 0010). The mechanism moved
to foundation as `pkg/stepup` (F-24, v0.44.0); this records stem's policy.

## Decision

Actions that change the host, rather than Stem's own configuration, need a
**password step-up**:

1. The browser sends the administrator's password to
   `POST /api/v1/auth/step-up` (session, CSRF, auth rate limiter). The check
   is the sign-in guard's, so wrong passwords count toward the same
   five-failure, fifteen-minute lock. A correct password does not clear that
   count: a step-up is not a completed sign-in.
2. A correct password returns a random 256-bit token, held only as its
   SHA-256, **bound to the calling session**, valid for **five minutes** and
   **spent on first use**, matching or not.
3. The guarded request carries the token in `X-Stem-Step-Up`. `requireStepUp`
   refuses a mutating request without a valid token with 403
   `permission_denied`, field `X-Stem-Step-Up`. Safe methods pass. The UI asks
   for the password inside the action's own dialog, trades it for a token and
   sends the action at once. Neither request is retried: the UI's `authFetch`
   does not repeat a 403 that names a field.
4. A wrong password is 403 on the `password` field, **not 401**, so the UI
   neither refreshes nor ends a session that is still valid.
5. Who can use it:
   - **Browser session:** needs a step-up for every guarded request.
   - **Local CLI credential:** passes without one. Reading it already takes
     the daemon's account or root on the host, the proof `sudo` asks for.
   - **Anything else:** refused. It has no password to re-enter, and
     automation should not change the host unattended.
6. A step-up is logged as `event=auth.step_up` and a refusal as
   `event=auth.forbidden`; the password is never logged. The guarded action
   logs its own event.

**Guarded today:** restarting Stem (`POST /api/v1/service/restart`) and
approving a host interface for test traffic
(`POST /api/v1/interfaces/approvals`, D-STEM-95, below). Each later host
action is added here when it lands. Trusting the certificate needs no step-up: it is a download of the
public certificate that the browser's own computer installs. Ordinary
configuration (settings, mode, runs, the reflector) changes Stem, not the
host, and is not guarded.

## Consequences

- A stolen session cookie alone cannot restart the service or change what the
  host sends on.
- Grants live in memory, so a restart ends every outstanding token along with
  every session.
- The UI's password field is per action; there is no "remember for five
  minutes" mode, because a token is spent on its first request.

## Amendment 2026-12-15: interface approval (D-STEM-95)

Stem sends test traffic only on host interfaces an administrator approved
(owner §28 and §29). The approvals are one interface name per line in a file
only the operator can write: `/etc/stem/interfaces` on Linux,
`/usr/local/stem/interfaces` on macOS and `%ProgramData%\stem\interfaces` on
Windows. The mechanism (trust, locking, the root helper's protocol) is
foundation's `pkg/ifpolicy` (F-29, v0.51.0) with its `Names` grammar; the
path, socket, service account and copy are stem's (`internal/ifapproval`).
niac-go's attachment policy was the design reference, not its grammar.

- **What is gated.** Every run checks the file just before it opens an
  interface: a test plan step, the reflector and the reflector's autostart.
  `POST /api/v1/test/start` checks first too, after the dataplane check, so
  the refusal arrives before a run is reserved. The daemon reads the file on
  every check, so a new approval applies to the next run without a restart and
  a withdrawn one stops it. A missing file approves nothing; a file Stem does
  not trust or cannot parse approves nothing and the refusal names the file and
  the fix.
- **Listing.** `GET /api/v1/interfaces` lists every interface the host offers
  for testing and marks each `approved`. The pickers label the rest "needs
  administrator approval"; choosing one opens the approval dialog.
- **Approving.** `POST /api/v1/interfaces/approvals` (session, CSRF, API rate
  limiter, `requireStepUp`) checks the interface exists, records it, and logs
  `event=interface.approved` with the administrator, the interface and the
  outcome (`added`, or `present` when it was already approved); a failure logs
  `event=interface.approval_failed`.
- **Who may approve.** Stem has one account, the administrator, and no
  permission roles: reflector and test_master are the daemon's mode, not a
  role. So "operators and viewers see it needs approval" is the label every
  user sees, and the administrator gate is the step-up. A signed-in browser
  session approves only with a fresh step-up token; the local CLI credential
  passes without one, as for a restart, because reading it already takes the
  daemon's account or root on the host; an API token is refused. The terminal
  path is `sudo stem interface approve NAME`.
- **Who writes the file.** The macOS (launchd, root) and Windows (SYSTEM)
  daemons write it themselves. The Linux package runs the daemon as the `stem`
  account, which cannot write a root-owned file, so it asks a root helper:
  `stem-interface-approve.socket` listens on `/run/stem-interface-approve.sock`
  (`root:stem`, `0660`, `Accept=yes`), and each connection starts one
  `stem-interface-approve@.service` running `stem interface record-approval` as
  root under a sandbox: only `/etc/stem` writable, `AF_UNIX AF_NETLINK` only,
  `IPAddressDeny=any`, `@system-service` minus `@privileged @resources`, and a
  bounding set that keeps the file capabilities `postinstall.sh` puts on
  `/usr/bin/stem` (the kernel refuses to exec it otherwise). The helper serves
  only the `stem` uid (`SO_PEERCRED`), accepts one canonical `add NAME` line,
  checks the interface exists and the file stays consistent, and journals every
  request with the peer and the outcome. `postinstall.sh` enables the socket;
  `preremove.sh` disables it.
- **No helper.** A daemon run by hand, in a container, or with the socket
  turned off refuses with the exact command: `sudo stem interface approve
  NAME`, plus `sudo systemctl enable --now stem-interface-approve.socket` on
  Linux. `stem interface list|approve|remove` edits the file directly as root.
  A daemon run with `--interface-policy-file PATH` keeps its approvals in a
  file its own account owns (the browser suites and a developer's foreground
  daemon); it is a flag, not an environment variable, so the operator who
  writes the command line chooses it.

The `stem` account can now ask root to approve any real interface. That adds
no authority it lacked: the daemon already holds `CAP_NET_RAW` and
`CAP_NET_ADMIN` on every interface, and the file constrains API clients, not a
compromised daemon. Other local accounts cannot connect, a request without the
step-up never reaches the helper, and nothing but one well-formed name for a
real interface reaches a fixed root-owned file. Withdrawing an approval is
`sudo stem interface remove NAME` until Settings manages approvals.

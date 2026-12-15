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

**Guarded today:** restarting Stem (`POST /api/v1/service/restart`). Each later
host action, such as approving an interface (D-STEM-95), is added here when it
lands. Trusting the certificate needs no step-up: it is a download of the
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

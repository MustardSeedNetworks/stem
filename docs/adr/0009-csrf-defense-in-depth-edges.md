# ADR 0009: Accepted CSRF defense-in-depth edges (refresh, trial)

**Status:** Accepted (2026-06-11); amended 2026-09-14 and 2026-12-22

## Context

A cross-repo security-invariant audit (seed/stem/niac) confirmed Stem's core
posture from ADR-0004 holds: every mutating `/api` route goes through the
capability registry (ADR-0001) and the global per-session `CSRFManager`
(`server.go`, wrapping `s.mux`), and the `check-route-policy.sh` CI gate bans
direct mux registration. The audit surfaced two _defense-in-depth_ edges where
the global CSRF middleware does not actively validate a token. Both are blocked
against browser-driven CSRF by `SameSite=Strict` on the auth cookies; neither is
an invariant violation, but both deserve a recorded decision so a future audit
does not re-flag them as gaps.

1. **`POST /api/v1/auth/refresh`** — `CSRFMiddleware` derives the session id via
   `GetSessionIDFromRequest`, which reads the **access**-token cookie. The
   canonical refresh scenario is an expired access token: once it expires the
   browser stops sending the cookie, so `sessionID == ""` and the middleware
   takes its skip-on-empty-session path (which preserves the UI's "401 if
   unauthenticated, 403 if CSRF-missing" contract). The result is that refresh —
   a state change on a session-scoped credential — runs without an active CSRF
   check in exactly its normal case.

2. **`POST /api/v1/license/trial`** — starts a trial clock. It is intentionally
   pre-session (self-serve trial activation before an account exists), so
   `sessionID == ""` and CSRF is skipped, and it uses the general `apiLimiter`
   (100/min) rather than `authLimiter` (5/min).

## Decision

- **Both are accepted as-is; no behavior change.** `SameSite=Strict` on the
  refresh and auth cookies blocks the browser-driven CSRF vector for refresh,
  and trial activation is self-serve by design with low abuse impact (it only
  starts a trial clock — no credential, no persistent escalation).
- The mitigations are load-bearing and recorded here and in code comments at
  both sites so the decision is discoverable from the source.

## Consequences

- Refresh's CSRF protection rests on `SameSite=Strict` rather than an active
  token check. The defensive token-validation path remains for the case where a
  (non-expired) access-token cookie is present.
- Trial activation stays frictionless for the self-serve flow.
- A future audit that re-discovers either edge should land here, not re-open it.

## Alternatives considered

- **Key the refresh CSRF check off the refresh-token session.** The clean
  defense-in-depth fix, but it changes session-identity derivation and risks the
  documented 401-vs-403 UX contract the UI relies on. Not justified while
  `SameSite=Strict` already closes the browser vector. Revisit if cookie
  `SameSite` posture is ever relaxed.
- **Require auth / a setup token on trial activation.** Breaks the self-serve
  trial flow for no real security gain (no credential is exposed). Rejected.
- **Tighten trial to `authLimiter` (5/min).** Marginal; deferred — 100/min on a
  start-a-trial-clock endpoint is not a meaningful abuse vector.

## Related

- ADR-0001 (capability registry), ADR-0004 (auth + CORS posture)
- Cross-repo security-invariant audit, 2026-06-11

### Amendment 2026-09-14 — the CSRF manager moved to `roots` (2026-07-10)

The accepted edges are unchanged: `/auth/refresh` and `/license/trial` still
skip the token check when the request carries no session, and `SameSite=Strict`
is still what protects them. What moved is the manager: token storage,
generation, validation and expiry, keyed by `sha256(bearer)`, live in
`github.com/MustardSeedNetworks/roots/pkg/csrf`, imported by
`internal/auth/csrf.go`. The exempt list and the response format stay local.

### Amendment 2026-09-17 — the trial exemption is withdrawn (#1317)

Edge 2 is reversed. `/api/v1/license`, `/api/v1/license/activate` and
`/api/v1/license/trial` now carry `auth: true` in the route registry, so an
unauthenticated request is 401 and the CSRF middleware has a session to key on.
Edge 1 (`/auth/refresh`) is unchanged.

Three things this ADR relied on turned out not to hold:

- **`SameSite=Strict` was doing nothing here.** It blocks a browser sending
  _cookies_ cross-site. These routes required no credential at all, so there was
  nothing for `SameSite` to withhold: a POST carrying only `stem_refresh` was
  answered 200 on the wire, and a request carrying nothing at all started a
  trial in a unit test.
- **The self-serve flow it protected does not exist.** The only caller of all
  three routes is `LicenseSection`, mounted in `SettingsDrawer` behind
  `AuthGate`, and it already reaches them through `authFetch` (bearer plus
  `X-Csrf-Token`). First run forces setup, so there is no "no account yet"
  state in which the trial button is reachable. The exemption cost the UI
  nothing to give up.
- **"No persistent escalation" was wrong.** `StartTrial` writes entitlement
  state, and roots D-FDN-2 showed it would overwrite an expired _paid_
  activation. An unauthenticated caller could therefore change what the product
  is licensed to do.

Stem has no user roles — a single operator account — so `auth: true` is the
role gate the standing invariant asks for on a persistent write; no tier was
invented for it.

`TestLicenseRoutesRequireAuth` (`internal/api/handlers_license_test.go`) asserts
the 401 on the wire and `TestRoutePolicyManifest` asserts `auth: true` in the
manifest, so a future registration cannot drop the flag quietly. The test that
previously asserted the opposite, `TestHandleLicenseNoAuth`, is gone.

### Amendment 2026-09-25 — CSRF is declared per route (STM-FDN-1, #1337)

There is no global `CSRFMiddleware` and no exempt list any more. Each route in
`internal/api/routes.go` declares `CSRF`, and roots' route `Registrar`
applies `csrf.ProtectKeyed` to it, keyed by the same `GetSessionIDFromRequest`.
`TestCSRFRoutePolicy` reads the served `/__capabilities` manifest and fails if
any route taking a state-changing method omits it, except the four pre-session
sign-in steps. Edge 1 is unchanged: refresh declares CSRF, and a request with no
session still passes it and relies on `SameSite=Strict`.

### Amendment 2026-12-22 — only a live session is checked (#2582)

`csrfSessionKey` now gives a key only when the access token names a live
session. A browser keeps the cookies of a session that a restart or a password
change ended, and a refresh carrying them was answered 403 for want of a CSRF
token, although it had no session to protect. The page treats only a 401 as the
end of a session, so the daemon has to say 401. A refresh of a live session
still needs the token.

### Amendment 2026-12-22 — API tokens carry no CSRF token

Stem Pro includes a REST API, so a script needs a credential that outlives a
browser session. An administrator creates API tokens for it. This amendment
records why a request with one skips the CSRF check, and what stands in its
place.

**Why it is safe.** CSRF abuses a credential the browser attaches by itself. An
API token is sent only in an `Authorization` header, which a browser never adds
to a request on its own, and a page that does not have the token cannot add it.
There is nothing to forge.

**What makes that hold.**

1. **A token replaces the session, never adds to it.** When a request carries a
   value starting `stem_pat_` in any `Authorization` header, its cookies are
   ignored, whether or not the token is valid. The CSRF check is skipped only
   once the token has been accepted, never because a header looks like one.
2. **Tokens are refused by default.** A route opens to them only by declaring a
   scope, `read` or `run`, in `internal/api/routes.go`. Every other route refuses
   them, the public sign-in, setup and recovery steps included. No token reaches
   sign-in, license, settings, pairing, update, restart or the tokens
   themselves. `TestRouteTableAgainstAPITokens` walks the served route table with
   a token of each scope, so a new route is covered when it is added.
3. **No answer gives a token holder a secret.** The same test plants secrets and
   looks for them in every answer and in the log. The license key is shown by its
   last four characters, to the administrator too.
4. **A secret stays with its destination.** Stem has no setting that holds a
   secret for another system. If one is added, a changed destination is not saved
   until the secret is entered again, so a mistyped host loses nothing. The field
   refuses a value that is already encrypted.

**The tokens.** 256 random bits, shown once, stored as a SHA-256 in
`api-tokens/tokens.json`, mode 0600. Creating one needs a browser session, its
CSRF token and the password again (ADR-0013), because it outlives the session.
The form suggests an expiry of 90 days. A `run` token has to expire, within 365
days: one that did not would be, once leaked, a standing traffic generator. The
list shows when each token was created, when it expires and when it was last
used. Names are unique among the tokens in force, and a run records the name and
the ID of the token that started it.

**Revoking a token** takes effect on the next request and stops the run it
started, and so does its expiry.

**The local command-line credential creates tokens without the password.** Only
root, an administrator on Windows, or the service can read its file, and each of
those already controls Stem. ADR-0013 lets it past the password for the same
reason.

**Without a Pro license** every token is refused, and none is deleted: they work
again once the license is renewed. Listing and revoking them never needs a
license.

**A revoked token stays revoked.** A backup leaves the token file out, and a
restore removes the tokens on the machine. An update's rollback leaves the file
as it is. A Stem that does not know the file's format refuses every token.

**Passwords.** Recovering the password, by either way, revokes every token
before the new password is stored. Changing it keeps them, so that a routine
change does not break scripts: the form says how many stay active and offers to
revoke them all, which is not ticked.

**Refusals** are logged as `event=auth.forbidden`: `credentials` for a token
that is unknown, revoked or expired, `scope` for one used where it may not be.
The per-address rate limits apply as they do to a browser.

**Alternatives considered**

- **Require a CSRF token from API clients too.** It adds a request and stops
  nothing, because the attack needs a credential the browser sends by itself.
- **Let a token fall back to the cookies.** One header would then decide whether
  a session request is checked for CSRF. Rejected.
- **An `admin` scope.** Nothing needs it yet, and it would put sign-in and update
  within reach of a leaked file.

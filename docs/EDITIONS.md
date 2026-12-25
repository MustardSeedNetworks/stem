# Editions

**Product:** Stem
**Status:** Current
**Owner:** Mustard Seed Networks
**Last updated:** 2026-12-22

Stem ships as **one binary on two tiers**. There is no separate build and no
edition string: what a deployment can do is decided by the key it holds, and by
nothing else. This file is the charter check the v1 plan calls for (STM-10) —
every catalog string below is a capability that exists and is enforced, and
every Free capability is ungated.

## 1. Tiers

| Tier | Price | Key required |
| --- | --- | --- |
| **Free (Reflector)** | — | No. A Reflector token (product code 1001) is accepted but not needed |
| **Pro** | $1,999/yr | Yes (a Professional token, product code 2001) |
| **Trial** | free, 14 days | No — `stem license --trial` grants the Pro catalog |

`Tier` is defined in [`internal/license/policy.go`](../internal/license/policy.go)
as `TierInvalid` / `TierReflector` / `TierProfessional`. The retired tier 3 (product code 3001) is rejected, with no
grandfathering. Commercial
arrangements — custom terms, volume licensing, net-30 — are not a third tier.

## 2. What each catalog string unlocks

`ProFeatures()` in `internal/license/policy.go` is the catalog. Stem prices
whole standards, and every test names its type in the body of one route, so the
gate is at the point the test type is resolved rather than at route
registration: `handleTestStart` maps the type through
[`featureForTestType`](../internal/api/features.go) and answers
422 `precondition` when the licence does not cover it. What is not a test is
gated on its route instead, with the same answer.

| Feature | Tier | Capability | Test types it gates | Gate |
| --- | --- | --- | --- | --- |
| `reflector` | Free | Serving as a test endpoint | `reflect` | None, by design — see §3 |
| `rfc2544` | Pro | RFC 2544 benchmarking | the six `rfc2544_*` types, `two_way_throughput` | `handleTestStart` |
| `y1564` | Pro | Y.1564 service activation | `y1564`, `y1564_config`, `y1564_perf` | `handleTestStart` |
| `mef` | Pro | MEF service tests | `mef`, `mef_config`, `mef_perf` | `handleTestStart` |
| `y1731` | Pro | UDP probe: round-trip delay and loss | `udp_probe` | `handleTestStart` |
| `rfc2889` | Pro | RFC 2889 switch benchmarking | `rfc2889_forwarding`, `rfc2889_broadcast` | `handleTestStart` |
| `rfc6349` | Pro | TCP throughput and UDP path checks | `rfc6349_throughput`, `pathcheck_throughput`, `pathcheck_rtt` | `handleTestStart` |
| `tsn` | Pro | TSN round-trip latency | `tsn_latency` | `handleTestStart` |
| `trafficgen` | Pro | Custom traffic streams | `custom_stream` | `handleTestStart` |
| `api_tokens` | Pro | Creating and using API tokens | none | `POST /api/v1/tokens`, and every request that carries a token |
| `campaigns` | Pro | A saved list of devices, and one test plan run against several of them | none | `POST /api/v1/campaigns`, `POST /api/v1/devices`, `PUT /api/v1/devices/{id}`, `PUT /api/v1/devices/{id}/pairing`, `POST /api/v1/devices/{id}/probe` |
| `reports` | Pro | Signed PDF reports of stored runs and campaigns | none | `POST /api/v1/runs/{id}/report`, `POST /api/v1/campaigns/{id}/report` |

There is exactly one entitlement decision, and the daemon makes it. The CLI
used to carry a second, coarser check (`checkTestLicense`); STM-20 made
`stem test` a client of the daemon and
[`cmd/stem/cmd_testmaster.go`](../cmd/stem/cmd_testmaster.go) now forwards the
run and reports the daemon's refusal — deliberately, because a second decision has
to be kept in step and the old local check started a trial as a side effect of
running a test.

`internal/api/features_test.go` fails the build if a Pro catalog string is
required by no test type and no route, or if a registered test type requires no feature.
That is what stops the table above from drifting into a list of claims.

## 3. What is deliberately ungated

- **Reflection.** Free is the reflector, so `reflect` requires no entitlement.
  A gate here would make an unlicensed install useless as the thing the Free
  tier is sold as.
- **The web UI and the REST API it runs on.** Stem is operated through its API
  at every tier; gating it would gate the Free reflector's own console. What Pro
  sells is access without a browser session, with API tokens, and signed PDF
  reports.
- **Seeing and revoking API tokens.** Taking access away never needs a licence.
- **Seeing and removing saved devices, and seeing and ending campaigns.** What an
  operator entered or measured stays theirs.
- **Stopping a run and reading a result.** Stored runs, their CSV and JSON export
  and `stem report verify` need no licence.

## 4. Removed from the catalog (2026-09-08)

Two strings were in `proFeatures()` with nothing behind them:

- **`api`** — see §3. The API itself is not sold. `api_tokens`, added
  2026-12-22, is a different grant with a gate behind it.
- **`multiuser`** — Stem has no second user. The `users` table was dropped
  (`migrationDropUsers`, "Drop the unused users table"); authentication is one
  operator account, set in first-run setup or with `stem setup`.

Both were removed from the catalog and from the README's Pro column rather than
given gates, because gating a capability that does not exist is not
enforcement. `trafficgen` was added: `custom_stream` existed and ran unlicensed.

## 5. Validation is local

Keys are validated **offline**, against a device fingerprint, using the shared
crypto in [`roots/pkg/license`](https://github.com/MustardSeedNetworks/roots).
Stem does not contact a licence server, at startup or ever — a requirement, not
a preference: air-gapped industrial and government deployments are a target.

- No grace window, because there is nothing to be unreachable.
- Rebinding a key to new hardware is an operator action, not something the
  daemon negotiates.
- `/__version` reports build metadata only. It does not report the tier, and a
  client must not infer entitlement from anything it can read unauthenticated.

## 6. An unusable licence fails closed

A licence Stem cannot read is not a licence. `license.Load` reports the state
on disk as `loaded`, `missing`, `unreadable` or `malformed`, and everything
that is not `loaded` or `missing` grants the Free features only:

Both CLI commands are daemon clients, so both columns below are that same
daemon verdict as the operator sees it — not a second check:

| On disk | API | CLI `stem test` | CLI `stem reflect` |
| --- | --- | --- | --- |
| Valid Pro key or active trial | Pro catalog | runs | runs |
| No file (`missing`) | Free only | refused for a Pro type | runs |
| Present, cannot be opened (`unreadable`) | Free only | refused for a Pro type | runs |
| Present, will not decrypt or parse (`malformed`) | Free only | refused for a Pro type | runs |
| Read, past its end date | Free only | refused for a Pro type | runs |

A paid license that ends is announced on every page, by `stem license` and by
`GET /api/v1/license` (`term`, `expiresAt`, `daysRemaining`) from 30 days before
its end. After it, all three say when it expired, that saved results and the
reflector still work, and how to renew. A PDF report of a saved
result needs a license. The trial is offered only to a host that has no key or
trial saved (`trialAvailable`).

A saved license or trial that is not in force is announced on every page too,
with the reason (`reason`) and the next step, until it is replaced or repaired.
An ended trial is announced until someone closes the notice, once in each browser.
If the license file is missing, Stem runs as the free edition and says nothing.

Starting a trial is now only ever an explicit `stem license --trial`; no test
run and no reflector start does it as a side effect.

Two consequences worth stating, because both were live defects (#1068):

- Only a `missing` state starts a trial, and only `stem license --trial` asks
  for one. A damaged file used to become a 14-day Professional trial, and
  starting one overwrote the operator's file.
- `stem reflect` never starts a trial. Reflecting is the Free grant; spending
  the trial to run it was wrong on a healthy install too.

A manager that could not be built at all — a host whose device fingerprint
cannot be computed — is treated the same way: `hasFeature` grants the Free
list, so the host is still a reflector and not a brick. The reason is logged
once at startup under `event=license.unusable`, not per request.

A license is bound to the operating system's machine identity: `/etc/machine-id`
on Linux, the hardware `IOPlatformUUID` on macOS and `MachineGuid` on Windows. A
new address, interface or host name does not end it. It binds the saved file and
does not limit how many computers a key is used on. A copied machine that keeps
the identity keeps the license too, or its trial and the trial's end. A host
without a valid identity runs Free, and Settings > License says how to give it
one; so does every page if a license is saved there. If the identity is new at
every start (a diskless host, or a read-only root), give it a lasting one, or the
license ends at each start.

The trial can be used once per installation. Removing a license or a trial does
not bring it back. A purge deletes the license and this record with all other
data, so keep the license key. `stem backup` holds the license as it was at
that time; a settings backup does not include it.

## 7. Open questions

| Question | Owner | Needed by |
| --- | --- | --- |
| ~~Whether Free should work with no key at all~~ — it does: `reflect` requires no feature (§3), pinned by `TestReflectorIsUngated` | Product | closed |
| ~~Whether the CLI check should be per-standard like the API's~~ — answered by STM-20: the CLI has no check of its own, so it is per-standard by construction | Eng | closed 2026-09-14 |

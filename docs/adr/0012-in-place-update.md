# ADR-0012: In-place update — verification, install and rollback

**Status:** Proposed
**Date:** 2026-10-16

## Context

The owner decided on 2026-09-12, and amended on 2026-09-17, that stem updates
itself in place "just like iOS, macOS, Android". The update is opt-in and off by
default, the installer offers it, a Settings toggle can change it later, and an
air-gapped install never attempts a callout. It is in v1.0 (STM-21, #1796). The
work has two slices:

1. an operator-invoked `stem update` verb that verifies, stages, restarts and
   rolls back;
2. a scheduled check, default off, built on top of slice 1.

Three constraints shape it:

- **Fail closed.** seed's old updater checked a downloaded binary against a
  checksum served by the same host. That proves nothing, and it was deleted
  (seed#2354). Trust has to come from the release's signing identity, never from
  where the bytes came from.
- **The upgrade path has to be trustworthy first.** niac-go#2092 was a stale
  state file that survived an upgrade and broke every later start while
  deploy-validate passed. An updater would have applied that silently. STM-23
  proved stem's upgrade path, and the updater must not add a new way to strand
  state.
- **Stem is a measurement instrument.** An update between two runs makes them
  non-comparable. A result must record the version that produced it, and no
  update may start while a test is running.

Every release already publishes what verification needs (checked on v0.27.12):

- a sigstore bundle (`application/vnd.dev.sigstore.bundle.v0.3+json`) for
  `checksums.txt` and for each artifact, signed keylessly with the certificate
  identity
  `https://github.com/MustardSeedNetworks/stem/.github/workflows/release.yml@refs/tags/vX.Y.Z`,
  issuer `https://token.actions.githubusercontent.com`;
- `stem-provenance.intoto.jsonl`, one DSSE bundle of SLSA v1 provenance.
  Its nine subjects are the archives and packages. Its workflow parameters name
  the repository, `.github/workflows/release.yml` and `refs/tags/vX.Y.Z`.

## Decision

### Verification: sigstore-go, offline, with an embedded trust root

Bundles are verified in-process with `github.com/sigstore/sigstore-go`. The
Sigstore public-good trusted root (`trusted_root.json`: the Fulcio CAs and the
Rekor keys) is embedded in the binary. Verification makes **no network call**:
the bundle carries the certificate, the Rekor inclusion proof and the
integrated timestamp. A probe built against v1.3.0 verified the real v0.27.12
`checksums.txt` bundle and refused the same file with one byte appended.
`strace -e trace=connect,socket` saw zero socket or connect calls.

An artifact is accepted only when **all** of these checks pass. A missing file
counts as a failure. There is no flag that skips a check.

1. The `checksums.txt` bundle verifies with the exact certificate identity for
   the **target** tag (SAN equality, not a prefix or regex), the GitHub Actions
   issuer, one transparency-log entry and one integrated timestamp.
2. The artifact's own `.cosign.bundle` verifies with the same policy.
3. The artifact's SHA-256 equals its line in `checksums.txt`.
4. The provenance bundle verifies with the same identity, its predicate type is
   `https://slsa.dev/provenance/v1`, one subject has the artifact's exact name
   and SHA-256, and its workflow parameters name this repository,
   `.github/workflows/release.yml` and the target tag.

Pinning the SAN to the target tag means a source cannot pass off one release's
artifact as another's. Pinning the release workflow means an artifact signed by
any other workflow in the repository is refused.

The embedded root changes only when Sigstore rotates its keys. A scheduled
fleet CI check fetches the TUF-published root and fails when it differs from the
embedded copy, so a rotation becomes a PR. A stem built before a rotation
cannot verify releases signed after it, and the error says so and points to a
manual reinstall. An operator-supplied root is not accepted: it would be a
fail-open switch.

**Downgrade is refused.** Any older signed release verifies, so a source could
otherwise freeze or roll a site back. `stem update` installs only a version
newer than the running one. Rollback (below) is internal and never goes through
the resolver.

### Sources

The `--source` flag sets where releases come from. It is persisted for the
scheduled layer in slice 2.

- `github` (the default) uses the GitHub releases API for this repository.
- An `https://` base URL is a mirror. An absolute directory path is an
  air-gapped drop. Both use one layout: `<base>/vX.Y.Z/<asset>`, with the assets
  kept under their release names. For a directory, "latest" is the highest
  semver subdirectory. HTTPS has no portable directory listing, so a mirror
  names its newest tag in a `<base>/latest` file instead (amended 2026-10-17,
  as built in `roots/pkg/release` v0.10.0).

Verification does not depend on the source. A mirror can withhold a release,
but it cannot alter one.

### Who installs: a privileged verb, never the daemon

The daemon runs as `stem` under `NoNewPrivileges`, `ProtectSystem=strict` and a
capability set. It cannot replace `/usr/bin/stem`, and it should not be able
to. `stem update` runs as root, or Administrator on Windows, and refuses
otherwise. Slice 2's scheduled layer is a root-owned timer that runs the same
verb: a systemd timer, a launchd `StartCalendarInterval` daemon, or a Windows
scheduled task. It exits before any network call unless the persisted opt-in is
on. The Settings toggle changes that persisted setting, and the daemon stays
unprivileged.

The scheduled layer, amended 2026-10-17 as built:

- The opt-in is `<state dir>/update.json`, `{"automatic": false}` when the
  file is missing (two opt-ins since the 2026-12-16 amendment below). It is given the data directory's owner, so the Settings
  toggle writes it without root, and `stem update --automatic on|off
  [--source …]` writes it from the CLI. The timer reads it inside the data
  directory only (a symlink out of it is refused), as strict JSON of at most
  4 KiB, because it runs as root over a file the service account can write.
  That account can therefore turn updates on or name a source. It gains
  nothing by it: only a newer release that passes every check is installed.
- `stem update --scheduled` loads the opt-in before anything else and exits
  0 while it is off. It takes no `--source`; the saved one applies. A held run
  lock is a skip, not a failure: the next day's check tries again.
- The timers fire daily around 03:00 local time: `stem-update.timer`
  (`RandomizedDelaySec=1h`, `Persistent=true`), enabled by the `.deb` and
  `.rpm`; the `com.stem.update` LaunchDaemon, loaded by the macOS `.pkg`; and
  on Windows, where the zip has no installer, a scheduled task the operator
  registers once (`docs/DEPLOYMENT.md`).
- The `.deb` offers the opt-in at install with a debconf question,
  `stem/automatic-updates`, at priority high and default false. Debconf falls
  back to its noninteractive frontend without a terminal, so an unattended
  install takes the default and never waits for an answer; it can preseed
  `true` instead. A yes writes the opt-in only when `update.json` does not
  exist yet, so a choice saved from Settings or the CLI outlives every upgrade.
  The `.rpm` cannot prompt (rpm scriptlets have no terminal) and prints the
  command that turns it on. The macOS `.pkg` offers it as an "Automatic
  updates" choice that starts unselected: a payload-less component whose
  postinstall turns the opt-in on, again only when `update.json` does not
  exist. `installer -pkg` from a script takes the default, and
  `-applyChoiceChangesXML` selects it, the `.pkg`'s preseed.

The install method follows how the running binary was installed. The
operator never chooses it.

| Install | Detected by | Apply | Restart |
| ------- | ----------- | ----- | ------- |
| `.deb` | `dpkg -S` owns the binary | `dpkg -i` | `systemctl restart stem` |
| `.rpm` | `rpm -qf` owns the binary | `rpm -U` | `systemctl restart stem` |
| macOS tarball | `/usr/local/stem` prefix | replace the binary from the tarball | `launchctl kickstart -k` |
| Windows `.msi` | Windows Installer has Stem on record and the binary is in its folder | `msiexec /i` | the package starts the service (amended 2026-12-24) |
| Windows zip | anything else on windows | rename the running `.exe` aside, place the new one | none: Windows ships no service |

An install that matches none of these, such as a binary run from a build tree,
is refused with a message that names the reason.

Two refinements, amended 2026-10-17 as built in `internal/update`:

- On macOS `/usr/local/stem` is also the daemon's data directory, so only the
  binary is replaced (written beside it and renamed into place). The state
  copy covers the rest of the tree.
- On Linux the unit allows three starts a minute, so a refused start cannot
  respin forever. An update that rolls back starts the service four times:
  the package's postinst and the updater's own restart, twice. The updater
  therefore runs `systemctl reset-failed stem` before each deliberate restart.
  A crash loop is still caught by the restart-count check.

### Sequence and rollback

1. Take the run lock (below), or refuse if a test holds it.
2. Resolve the target, then download and verify it.
3. Download and verify the **running** version's artifact too. With no
   verified rollback artifact, nothing is touched. Rollback must never depend
   on the network after the point of no return.
4. Stop the service and copy the state directory (`/var/lib/stem`, or the
   platform equivalent) to a staging directory beside it. A database migration
   made by the new version must be undoable along with the binary. This is the
   niac-go#2092 lesson.
5. Apply and restart.
6. Health check, with a 60 s deadline: the service is active, its restart count
   is unchanged, and `https://127.0.0.1:<port>/__version` reports the target
   version with a non-empty `uiBuildHash`. On Windows, `stem version` from the
   new binary reports the target.
7. On failure: stop the service, restore the state copy, reapply the previous
   artifact (`dpkg -i`, `rpm -U --oldpackage`, or the tree or binary swap),
   restart, and confirm the previous version is healthy. Exit non-zero, naming
   the failed check.
8. On success, remove the staging copy and the rollback artifact.

Every step is logged as a structured event (`event=update.*`) that names the
from- and to-versions.

### Never mid-run, and every result names its version

While any test, session or reflector run is active, the daemon holds an
advisory lock on `<state dir>/run.lock`: `flock` on Unix, `LockFileEx` on
Windows. `stem update` takes the lock non-blocking and refuses while the daemon
holds it. It keeps holding the lock through the install, so no run can start
against a binary that is being replaced. A daemon that the update restarts
therefore finds the lock held at boot: a reflector set to start at boot waits
for the lock in the background while the API serves, because the health check
reads the API (amended 2026-10-17). Slice 1 also records stem's version
and commit with every stored result. That is what makes results from either
side of an update distinguishable.

### Where the code lives

Verification, source resolution and the trust root go in a new
`roots/pkg/release`. That is the same split as `pkg/license`: the security
core lives once in roots, and each product supplies its policy. Stem's
policy is its repository and workflow identity, its asset names and its install
table. seed (S-U1) and niac (U1) have the same row for v1.1 and should not
re-implement bundle verification. The install, rollback, lock, opt-in and
check mechanism moved to `roots/pkg/update` (F-28, amended 2026-12-16,
STM-24), shared with seed and niac. Stem keeps its policy: `internal/updatepolicy`
names its packages, service and paths, `internal/api` decides what holds the
run lock (every test and reflector run), and `cmd/stem` gives the verb's
flags, words and health check to roots `update.CLI`, which runs it (F-42,
amended 2026-12-22).

### Amendment 2026-12-16: a check opt-in, a notice and Install (STM-24)

Owner decision §34 (2026-12-14) splits the one opt-in into two, as seed and
niac ship it. `update.json` is `{"check": false, "automatic": false}` when
missing; automatic needs check, and a file with automatic but not check is
refused (no migration: pre-1.0, an old opt-in is turned on again from
Settings). While check is off nothing makes an update request.

- With check on, the daemon asks the source for its newest tag every 6 hours
  (roots `update.Checker`) and `GET /api/v1/update` reports it with the
  release notes link and the last attempt's outcome (`update-status.json`,
  written by the verb).
- **Install** (`POST /api/v1/update/install`, CSRF, password step-up per
  ADR-0013) writes `update-request.json`. It names no version: the verb
  resolves and verifies the newest release itself, so the service account can
  ask for an install but never choose what is installed.
- `stem-update.path` (Linux) and `WatchPaths` on `com.stem.update` (macOS)
  run `stem update --scheduled` when that file is written. Windows has no
  path trigger, so the service starts the `Stem Update` task itself. The
  service first asks the system whether the trigger is there and switched on.
  If it is not, or does not start, the service leaves no request behind, and
  Settings > Updates says what helps.
- `--scheduled` decides from the data directory alone before any network
  call. A request while a run holds the run lock stays in place and records
  `run_active`; the daemon rewrites the request when its last run ends, so
  the trigger fires again then.
  Since roots v0.69.0 (F-105, amended 2026-12-22) an automatic install that a
  run blocks is kept the same way, as an install request by
  `stem (scheduled)`, so it runs when the run ends instead of at the next
  daily run. It never replaces an administrator's request.
  Since roots v0.70.0 (F-107) that request says it is automatic. It honours a
  rollback hold and is dropped once the mode is no longer automatic, and it is
  kept only for a known newer release, which it names. The daemon raises a
  waiting request again as it read it, changing only the time.

### Amendment 2026-12-20: update modes, changelog and operator rollback (FR-F4)

Owner decision §36 (2026-12-19) makes updates on by default and adds the
release notes and an operator rollback, from roots v0.64.0 (`pkg/update`,
FR-F4). It supersedes the two opt-ins of the 2026-12-16 amendment.

- `update.json` is `{"mode": "off" | "check" | "automatic", "source": …}`. A
  missing file is **check** (look and notify, install on request). A file
  with the old `check`/`automatic` keys is refused, which fails closed: the
  install calls out nowhere until an operator saves a mode, which rewrites it
  (pre-1.0, no migration). `PUT /api/v1/update/settings` takes `{"mode": …}`;
  `stem update --mode off|check|automatic` replaces `--check` and
  `--automatic`.
- **First-run setup records the choice.** `POST /api/v1/setup/complete`
  requires `updates: "on" | "off"`, and `stem setup` takes
  `--updates on|off` (default on). On is check, off is off. The choice is
  saved before the install is claimed, so an Off install never has a moment
  in which the missing file reads as check. Nothing calls out before setup is
  complete, whatever the mode (FR-F1's callout gate).
- **Changelog.** `GET /api/v1/update/changelog` returns the notes of every
  release newer than the running one, up to the release the last check found,
  newest first. The target is that release, never the caller's choice. The
  daemon fetches it once per target, because the unauthenticated GitHub API
  allows 60 requests an hour per address. A mirror or directory publishes no
  notes, and the list is empty. The notes are unsigned text and the UI shows
  them as text, never as HTML.
- **Rollback.** After a successful update the verb keeps the previous
  release's verified artifacts and the state copy from before the update in
  `.stem-rollback/` beside the data directory (0700, root-owned), and writes
  `update-rollback.json` for the daemon. `POST /api/v1/update/rollback`
  (CSRF, password step-up per ADR-0013) writes a rollback request; the verb
  verifies both kept artifacts again, offline, and restores that release with
  that state, so everything saved since the update is discarded except the
  update mode. Settings says so before it asks for the password. The verb
  handles a rollback request before any gate or Off check, because it makes
  no network request. An automatic run does not reinstall the release that
  was rolled back; an Install request does. This deliberately replaces step 8
  of the sequence above, which removed the rollback artifact.

### Amendment 2026-12-22: an update may pause an idle reflector (D-STEM-111)

A reflector-only host holds the run lock all the time, so an install request
there would wait forever. The daemon now pauses a reflector for an install,
and never a test run:

- It pauses only when all of these hold: an install request is pending, the
  checker shows a newer release, the reflector is the run lock's only hold,
  and the dataplane's reflected-packet counter has not moved for 60 seconds.
  A rollback request does not pause it.
- Before it releases the hold, it writes a resume marker,
  `reflector-resume.json` (securedir, 0600). The marker names an update ID, the
  from- and to-versions and the reflector's interface, profile and filters. The
  daemon then stops the reflector and logs `update.reflector_paused`.
  Releasing the last hold raises the request again, so the trigger installs.
- The daemon the install starts, or the old one that a failed install
  restarts, reads and removes the marker at boot. It starts the reflector
  from the marker and skips autostart. It honours the marker only if it is
  the from-version or not older than the to-version, and only within 30
  minutes of the pause. Any other marker is removed and logged as
  `update.resume_marker_stale`, including one that a later rollback restores
  from the pre-update state copy.
- An install that does not restart the daemon (nothing newer, a held
  release, a failure before the install) leaves the reflector paused until
  the request is gone and the run lock is free. The daemon then starts it
  again in-process and logs `update.reflector_resumed` with the outcome. If
  nothing takes the request within 10 minutes, the daemon drops the request
  and resumes the reflector.
- While a request waits, the daemon starts no new test, device probe, campaign
  or reflector (409), so that short runs one after the other cannot keep the
  trigger from the run lock. An install counts only while updates are on, and an
  automatic one only while they are automatic and it names a newer release. If
  nothing takes the request within 10 minutes of the last run's end, and of when
  the daemon first saw it by its own monotonic clock, the daemon drops it, logs
  `update.request_dropped` and records the outcome `not_taken`. A request left by
  a crash is raised again once at startup.
- While the reflector holds a newer install back, `GET /api/v1/update`
  reports `waitingFor`, and Settings > Updates says what the install waits
  for.
- A remote generator that pauses for more than 60 seconds may see one brief
  interruption. That is accepted because automatic installs are opt-in and an
  Install is an administrator's choice.

## Alternatives considered

- **Shell out to `cosign`.** Rejected. Customer hosts do not have it, and it
  would be one more binary for the update path to trust.
- **Verify the bundle by hand** (the Fulcio chain, the Rekor SET, DSSE).
  Rejected. That is security-critical parsing we would own forever, and
  sigstore-go is the reference implementation.
- **Checksums only.** Rejected for the reason seed's updater was deleted.
- **The daemon updates itself.** Rejected. The daemon would need root, which
  undoes the hardened unit.
- **Rollback by re-downloading the old version after a failure.** Rejected. A
  failed upgrade on a site whose source just went away would be stranded.

## Consequences

- **Dependency cost.** In the probe module, sigstore-go v1.3.0 pulls about 290
  extra modules into the graph (368 against stem's 79 today), and the probe
  binary alone is 27 MB. govulncheck reported no reachable vulnerability in the
  probe. This is the largest single dependency addition stem would make, and it
  is the main thing for the owner to accept or reject.
- **Hard Rule 3, as amended by §36.** No install makes an update callout
  before first-run setup completes, and an install set to off never makes one.
  Updates are on by default after setup (the 2026-12-20 amendment).
- **Doc change before release.** `NIAC_V1_SUPPORT_AND_COMMERCIAL.md` §3.2 has to
  be reworded before a release ships the verb (support row D-DOC-3).
- **Sigstore rotation.** A stem built before a Sigstore key rotation needs one
  manual reinstall after it.
- **Unknown install methods.** An install that matches no row in the table is
  refused, never guessed at.

### Amendment 2026-12-22: what an undone update leaves as it is

Undoing an update restores the data directory from before it, with exceptions
(`KeepOnRollback` in `internal/updatepolicy`): who may sign in (`auth`, `setup`,
`recovery`), the API tokens, the approved interfaces, the license, and the logs. A
changed password, a removed passkey or a revoked token stays that way, a license key
entered since the update stays too, and the failed version's log says why it was
undone.

- **The older release reads the newer files.** The credential store has kept its
  format since roots v0.72.0, which 0.54.0 uses. A release that changes the format
  has to carry the changes over instead (`update.Updater.AfterRestore`), and may
  not keep the directory.
- **There is no older copy of the store.** If a newer release damages it, undoing
  the update does not repair it. Stem then refuses to start and never offers setup
  again. The way out is on the machine: restore a backup made with `stem backup`,
  or, with a readable store, reset the password with the recovery file that
  `docs/DEPLOYMENT.md` describes.
- **A command does not change data an update still has to finish with.** `stem
  setup`, `stem restore` and an offline `stem license` refuse and name the command
  that finishes the update.

### Amendment 2026-12-23: a rollback never waits

A rollback asked for during a run used to be kept until the run ended. It would
then run with nobody watching, and discard what was saved in between, so it no
longer waits. Roll back answers 409 while a test or the reflector runs. A
request that a run overtakes, or that is left when Stem starts, is dropped, and
Settings shows that it did not run (`rollback_refused`).

The request names the version the administrator was shown, and is refused when
the verb keeps another one by then. Install and Roll back answer 409 while a
request waits, where the second used to replace the first.

### Amendment 2026-12-24: an MSI install is updated with the MSI (D-STEM-185)

When this ADR was written, Windows had only a zip, with no installer and no service.
The `.msi` came on 2026-12-21 (FR-F3), and an update went on replacing `stem.exe` from
the zip. Windows then listed the version that was first installed, and the service, the
tasks and the folder access stayed that version's.

`internal/updatepolicy` now names the package, and roots `pkg/update` installs the
release's `.msi` over an install that Windows Installer has on record. Going back
removes the newer package and installs the older one. A copy from the zip, which is
all there is on arm64, is still updated from the zip.

An update carried out by 0.56.0 or older still uses the zip, because the installed
release does the work.

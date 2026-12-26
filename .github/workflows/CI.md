# CI/CD Pipeline

The CI pipeline runs on every pull request and merge-queue group. A push to main runs
`ci-smoke.yml` instead of this suite: the merge group already tested that commit, and
release-please only needs a successful workflow on main.

**All checks must pass.**

Every job except `changes` is gated on the `changes` job's path filters, so a
docs-only PR does not pay for a Go build. `ci-complete` is the single required
status check — it depends on every other job, so adding a job to `ci.yml`
without adding it to `ci-complete`'s `needs:` list makes that job advisory.

## Light PR runs, full suite in the queue

A pull request runs lint, typecheck, unit tests, the required security scans,
build verification and the PR title/body lint. `race` (the race detector), `e2e`
(browser tests and smoke) and `dataplane-root` run only in the merge queue, so a PR
gets feedback sooner and the full suite still runs once, on the exact commit that lands.

- On a PR those jobs show as skipped, and `CI Complete` treats a skip as success.
- In the merge queue `CI Complete` requires them to have succeeded. A skip there
  fails it, so a broken `if:` cannot let code land untested.
- A PR that changes `ci.yml`, `.github/actions/` or the browser tests' setup
  (`ui/e2e/` helpers and fixtures, the Playwright configs) runs the full suite by
  itself. One that changes product code or a `*.spec.ts` file does not, so run the
  specs you changed before you push: `./scripts/run-e2e.sh <spec>`, or
  `./scripts/run-e2e-dataplane.sh` for the ones that need a reflector.
- For any other PR, run the browser and race tests your change touches yourself.
  Add the `full-ci` label only after the queue has ejected the PR once. The label
  is read from the event, so close and reopen the PR after adding it.
- `gh workflow run ci.yml --ref <branch> -f full=true` runs every job on a branch.
  Without `full` a dispatch checks only what the last commit changed.

## The nightly full suite

The first merge after 08:00 UTC starts `ci.yml` on main with every job, whatever
changed (`nightly-start.yml`). GitHub starts scheduled runs hours late, so the
schedule there is only the backup for a night without a merge. A failure opens
the issue "Nightly full suite failed on main", and no release goes out on its own
while it is open. The first merge or scheduled start after 14:00 UTC opens it for
a night without a run. The next nightly run that passes closes it; a run started
by hand does not.

- Every fully tested commit carries a `Full Suite` status, from the nightly run or
  from the merge queue. `release.yml` refuses a tag whose commit has no passing one.

## GitHub Actions Workflows

### ci.yml - Main CI Pipeline

| Job | Description | Checks |
| --- | --- | --- |
| `changes` | Path filtering | Shared `ci-changes.yml`. Decides which downstream jobs run |
| `build-ui` | Shared UI build | Builds `internal/api/ui/` once for `backend`/`race`/`e2e` to download |
| `backend` | Go checks | Shared `ci-backend.yml`: Linux gates, plus macOS and Windows off pull requests |
| `lint-windows` | Windows lint | Local. `only-new-issues` on pull requests; the shared job cannot express that |
| `race` | Go race detector | Shared `ci-race.yml`. Still `-short` and `GOEXPERIMENT=nogreenteagc` |
| `frontend` | React/TS checks | Shared `ci-frontend.yml`: tsc, Biome, Vitest, coverage ratchet |
| `storybook` | Storybook | Shared `ci-storybook.yml`: interactions, accessibility, injected-defect contract |
| `c-lint` | C dataplane lint (C23) | clang-format, clang-tidy |
| `dataplane-safety` | C memory safety | ASAN, cppcheck and XDP tests, plus three fuzz targets, one leg each |
| `dataplane-root` | Dataplane tests as root | The Go tests that need root: veth pairs, XDP programs, link settings. A test that skips itself fails the job |
| `security` | Security scans | Shared `ci-security.yml`: govulncheck, npm audit over every lockfile, and Trivy all gate; gosec reports to code scanning (the gosec that gates runs inside golangci-lint) |
| `short-checks` | The short Linux gates | One job, and every step runs even if an earlier one failed. The shared `short-checks` action (secret scan, opaque errors, actionlint, zizmor blocking on High, CI conformance), the shared repo checks listed on the job, sensitive files, unsafe logging, release notes, markdown lint of changed files, this repo's script self-tests, and i18n. Steps keep their own path filters |
| `build` | Build verification | Multi-arch binaries with full ldflags |
| `darwin-compile-check` | macOS cross-compile | arm64 compile only |
| `e2e` | Browser tests | Shared `ci-e2e.yml`: sharded chromium and webkit, plus `@smoke`, in the Playwright image. A pull request that changes the UI runs `@smoke` alone unless it runs the full suite. Needs only `build-ui`, so it runs beside `backend` |
| `ci-complete` | Aggregate gate | Local job named `CI Complete`. The required status check |

`changes`, `backend`, `race`, `frontend`, `storybook`, `security` and `e2e` call the
reusable workflows in `MustardSeedNetworks/.github`, pinned to one
release commit (the `# vX.Y.Z` comment on each `uses:` line). Caller jobs grant the permissions
those workflows declare (`id-token: write` for path filters, `actions: read`
to download the UI). That commit
pins `apt-install` and `flake-budget` to the called repository, so this repo
does not vendor them. Jobs that already call `apt-install` keep the remote
`v1.13.0` ref.

`ci-complete` stays in this file. The shared aggregator would publish the
check as `ci-complete / CI Complete`, and branch protection plus `release.yml`
require the plain name `CI Complete`. The local job still runs on
`if: ${{ !cancelled() }}` and fails unless every needed job succeeded or was
skipped.

These gates stay local because the shared workflows have no input for them:
C lint, dataplane safety, the reflect-path benchmark, security scanning,
the repo-specific steps of `short-checks`, the release-shaped builds,
the darwin cross-compile, phone width, and the CodeQL alert gate. Windows lint
stays local so it can keep `only-new-issues` on pull requests only.

### Other Workflows

| Workflow | Purpose |
| --- | --- |
| `nightly-start.yml` | Starts the nightly full suite, and reports a night without one |
| `ci-smoke.yml` | Push to main: one-step success signal so release-please still runs |
| `codeql.yml` | CodeQL security analysis (Go, JS/TS) |
| `docs-link-check.yml` | Weekly external link check (split out of `ci.yml`) |
| `label-sync.yml` | Sync label definitions |
| `license-check.yml` | Verify dependency licenses |
| `merge-queue-ejection.yml` | Stop a PR the merge queue keeps ejecting |
| `pr-hygiene.yml` | PR and issue title lint, the PR body template, auto-labels (one job per rule) |
| `release-please.yml` | Automated version management and release PRs |
| `release.yml` | goreleaser release builds, signing, provenance; publishes once the acceptance run on the draft's files passes |
| `scorecard.yml` | OpenSSF Scorecard |

## Workflow security

`short-checks` runs two scanners over `.github/workflows/` itself:

- **actionlint** — syntax, expression and shell errors inside `run:` blocks.
  It catches things a plain YAML parse does not, including duplicate `with:`
  keys, which `yaml.safe_load` accepts silently by keeping the last one.
  `SC2129` is ignored as a pure style preference; every correctness rule stays on.
- **zizmor** (pinned 1.30.1) — Actions security scanner, run against the whole
  `.github/workflows/` directory. **Blocks on High findings.** The repo sits
  at zero High. One finding elsewhere in the directory (`release-please.yml`)
  survived review and carries a `# zizmor: ignore[...]` comment with the
  reasoning inline; anything else that reaches High fails the build.
  Low/Informational are reported but not yet enforced.

Permissions follow least privilege: workflows declare `permissions: {}` (or
`contents: read`) at the top level and grant scopes per job. A new job that
needs a write scope declares it on the job, never workflow-wide. `release.yml`
deliberately runs without npm caching, because its output is published and
attested and a restored cache entry could land inside a signed artifact; it
opts out by passing `cache: ""` to the `setup-node` composite action.

## The Node.js pin lives in one file

`.nvmrc` is the single source of truth for the Node version. Every workflow that
needs Node uses the shared `MustardSeedNetworks/.github/.github/actions/setup-node`,
and that composite reads
`.nvmrc` via `node-version-file` — it has **no `node-version` input**, so no
caller can override it and no second copy of the version can exist.

That input used to default to a literal, and it drifted: Renovate bumps the
manifests it can see and cannot see a default buried inside a composite, so CI
ran 26.7.0 against manifests demanding 26.8.1 and logged EBADENGINE on every
job for weeks. "Must stay in step" was the previous rule here, and a rule that
depends on someone remembering is not a mechanism.

The remaining pair that can disagree is `.nvmrc` and the `engines` field in
`package.json`. Making that a hard failure (`engine-strict=true`) is the obvious
next step and is deliberately **not** taken yet: Homebrew's newest `node` is
26.7.0, so 26.8.1 is not installable through the fleet's normal channel, and
turning the mismatch fatal would block local development in all four repos. See
the linked issue.

The npm version is still declared in the composite; `packageManager` in
`package.json` is what `engines` checks it against.

## Releases

release-please opens the release PR and arms it at most once a day: only
when the latest release is at least 20 hours old. Until then the PR keeps
accumulating merged changes.

To ship a security fix sooner, merge the release PR by hand once its checks
are green:

```bash
pr=$(gh pr list --head release-please--branches--main \
  --json number --jq '.[0].number')
gh pr merge --auto "$pr"
```

To hold a release, label the release PR `release: hold`; the daily arm step
then leaves it alone.

## CI Must Pass Before Merge

`main` is protected. Push a feature branch, open a PR, and let CI gate it:

```bash
gh pr create --fill
gh pr merge --auto --squash
```

**Not `--delete-branch`.** `main` has a merge queue, and gh refuses outright:

```text
X Cannot use `-d` or `--delete-branch` when merge queue enabled
```

The command fails, auto-merge is not enabled, and the PR sits there looking
ready. Delete the branch after it lands, or leave it to the repo's
auto-delete setting.

### When a PR is queued but nothing happens

Reading the state, in order — each answers a different question:

```bash
gh pr checks <N>                      # PR-level checks (deduped to the latest run)
gh pr view <N> --json state,mergeStateStatus,autoMergeRequest
gh api graphql -f query='{repository(owner:"MustardSeedNetworks",name:"stem"){
  mergeQueue(branch:"main"){entries(first:20){nodes{position state pullRequest{number}}}}}}' \
  --jq '.data.repository.mergeQueue.entries.nodes[]|"\(.position) \(.state) #\(.pullRequest.number)"'
```

Two readings that look alarming and are not:

- **`autoMergeRequest` is null while the PR is in the queue.** That is how it
  reports; it does not mean auto-merge was cleared. Check the queue before
  concluding anything.
- **`gh pr view --json statusCheckRollup` shows an old FAILURE** alongside a
  newer SUCCESS for the same check name. The rollup lists every run; `gh pr
  checks` dedupes to the latest, and branch protection uses the latest.

The one that is real: **the PR is `CLEAN`, its checks are green, and it is not
in the queue.** It left without merging. Re-enqueue it with

```bash
gh pr merge <N> --auto --squash
```

which works — `already queued to merge` only comes back when the PR is still
in the queue, in which case there is nothing to recover.

### Why the queue can crawl

Every merge-group batch runs the **full** suite (path filtering is disabled for
`merge_group` on purpose — the queue exists to test the merged result). The
queue also builds several entries speculatively at once, so N batches in flight
means N full CI runs competing with the CI runs of every open PR. With enough
PRs open at the same time, merge-group runs sit in `queued` and never start,
and entries age out of the queue.

If the queue is not draining, check whether anything is actually running before
assuming a queue defect:

```bash
gh run list --limit 40 --json status --jq '.[].status' | sort | uniq -c
```

`queued` far outnumbering `in_progress` is runner saturation, not a stuck
queue. The remedy is fewer PRs in flight at once.

Fix issues locally first:

```bash
make all       # Full local verification
make verify    # lint, test, security, build
make test-e2e  # Playwright E2E (requires the backend running)
```

## Running CI Checks Locally

### Backend

```bash
make lint-go           # golangci-lint at ci.yml's golangci-lint-version
make test-backend      # Go tests
make test-coverage     # Coverage report
make security-backend  # gosec (blocking via golangci-lint; G103/G204/G304/G702 SARIF-only) + govulncheck
```

### Frontend

```bash
make lint-frontend     # Biome
make test-frontend     # Vitest
make ui                # Vite build into internal/api/ui/
```

### C dataplane

```bash
make lint-c            # clang-tidy (Linux only)
make c-test            # C unit tests
make c-test-asan       # AddressSanitizer + UBSan
make c-fuzz            # libFuzzer + ASAN over the packet parser
```

### Security

```bash
make security          # All security scans
make security-secrets  # gitleaks
make security-trivy    # Trivy
```

### Workflows

```bash
actionlint -ignore 'SC2129'
zizmor --min-severity high .github/workflows/
```

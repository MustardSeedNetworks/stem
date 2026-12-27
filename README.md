# Stem

> Standards-based network performance testing — reflector and traffic generator in one binary.

[![CI](https://github.com/MustardSeedNetworks/stem/actions/workflows/ci.yml/badge.svg)](https://github.com/MustardSeedNetworks/stem/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/MustardSeedNetworks/stem?logo=github)](https://github.com/MustardSeedNetworks/stem/releases/latest)
[![CodeQL](https://github.com/MustardSeedNetworks/stem/actions/workflows/codeql.yml/badge.svg)](https://github.com/MustardSeedNetworks/stem/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/MustardSeedNetworks/stem/badge)](https://scorecard.dev/viewer/?uri=github.com/MustardSeedNetworks/stem)
[![Go Reference](https://pkg.go.dev/badge/github.com/MustardSeedNetworks/stem.svg)](https://pkg.go.dev/github.com/MustardSeedNetworks/stem)
[![Go Report Card](https://goreportcard.com/badge/github.com/MustardSeedNetworks/stem)](https://goreportcard.com/report/github.com/MustardSeedNetworks/stem)
[![License: BSL 1.1](https://img.shields.io/badge/License-BSL%201.1-blue.svg)](LICENSE)

Stem is a network performance testing tool from **Mustard Seed Networks**.
It packages a high-performance reflector and test modules based on RFC, ITU-T and MEF methods
into a single Go binary with a CLI and a React web UI. It reports results against limits; it does not certify.

Run it as a service-level loopback target, generate traffic against another
endpoint, or drive a full RFC 2544 / Y.1564 test suite — all from
the same install.

**The tests and the reflector run only on x86_64 Linux, from the `.deb` or
`.rpm`.** A test needs two such computers: one runs it, the other reflects.
On macOS, Windows and arm64 Linux, and from the Linux tarballs, Stem serves its
web UI and CLI but cannot run a test or reflect.

## Features

### Reflector (free, no key required)

- High-performance packet reflection on AF_PACKET or AF_XDP
- Reflects tests from NetAlly testers and from other Stems
- Profile presets: NetAlly, MSN, All, Custom
- Filter by signature, OUI or UDP port

### Test modules

Most tests send UDP frames to a reflector and measure what comes back. Two need a
paired reflector and measure each direction by itself: the TCP throughput test opens
TCP connections, and the two-way test has both ends send at once, each at its own
rate. Every delay is a round trip.

Each module is a page under **Tests** in the web UI, where its tests are
picked, configured and run. The module id is what the CLI and API use.

| Module (web UI) | Module id | Standard | Test Types |
| --- | --- | --- | --- |
| **Throughput (RFC 2544)** | `benchmark` | RFC 2544 | throughput, latency, frame loss, back-to-back, system recovery, reset |
| **Service activation (Y.1564)** | `servicetest` | ITU-T Y.1564, MEF 48.1 metrics | config + performance test at the CIR, EIR and traffic policing tests, full service test |
| **Traffic generator** | `trafficgen` | custom | one stream at a set frame size, rate and duration |
| **UDP probe** | `measure` | none | round-trip delay and loss |
| **Compliance (RFC 2889 / TSN)** | `certify` | RFC 2889 (forwarding, broadcast), RFC 6349 (TCP throughput); the other tests follow no standard | Two-port switch forwarding, broadcast forwarding, TCP throughput, two-way throughput, UDP path checks, round-trip latency against TSN limits |

### Interfaces

- **CLI** — scriptable `stem <cmd>` for CI integration
- **Web UI** — React/TypeScript control plane on port 8444, HTTPS only (a
  plaintext request on that port gets a 308 to `https://` and nothing else)
- **REST API** — start runs and read their results; `/api/v1/stats` reports a
  running test's progress, and the web UI asks it once a second

## Install

Releases publish a macOS `.pkg`, a Windows `.msi`, `.deb` and `.rpm` packages,
Linux and macOS tarballs and Windows zips at
<https://github.com/MustardSeedNetworks/stem/releases>.

Supported Linux systems: Ubuntu 24.04 LTS or later, Debian 13 or later, RHEL 10
and its rebuilds (Rocky, AlmaLinux), and the Fedora releases that Fedora still
supports; x86_64 and ARM64.

macOS is **Apple silicon only** (arm64); there is no Intel build. Download
`stem-<version>-darwin-arm64.pkg` and double-click it. The package is signed
and notarized.

It puts Stem in `/usr/local/stem` and starts it as the `com.stem` launchd
daemon, with the daily update check as `com.stem.update`. Installing a newer
`.pkg` over an existing install upgrades it and keeps
`auth/`, `certs/`, `data/` and `cli/`. To remove Stem, run
`sudo /usr/local/stem/uninstall.sh`; add `--purge` to delete its data too.

The `darwin-arm64` tarball is the alternative: unpack it (it has no top-level
directory) and run `sudo ./install.sh`, `./upgrade.sh` or `./uninstall.sh`. See
[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md).

On Windows (x64), run the release `.msi`: it installs Stem to
`C:\Program Files\Stem`, registers and starts the `Stem` service, opens port
8444 to domain and private networks, trusts Stem's certificate and opens the
setup page. Installing a newer `.msi` upgrades in place and keeps the data in
`C:\ProgramData\stem`. See
[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md#windows-service).

## Quick Start

```bash
# Build from source (Linux/macOS, requires Go 1.27+)
git clone https://github.com/MustardSeedNetworks/stem
cd stem
make build

# The daemon runs every test and the reflector (HTTPS by default). A source
# build has no service account or file capabilities, so it needs root to open
# raw sockets; the packages run it as the `stem` service instead.
sudo ./bin/stem web -p 8444 &
# → open https://localhost:8444 (self-signed cert)
# → Settings › Daemon › Trust this certificate stops the browser warning
# → the Reflector page starts a reflector; the test pages run tests. Choosing
#   an interface for the first time asks for your password to approve it.

# The same from a script on this host. These are clients of the daemon and
# read its local credential (mode 0600), so they run as root or as `stem`.
sudo ./bin/stem reflect -i eth0
# (test type names are exact — see `stem list-tests`)
sudo ./bin/stem test -t rfc2544_throughput -i eth0 --peer <reflector-host>
# → the web UI shows this run, with the same run ID the CLI printed

# List every test type, grouped by module
./bin/stem list-tests
```

Every command that needs root, with the web UI action that replaces it or the
reason it stays a command, is listed in
[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md#commands-that-need-root).

## Commands

| Command | Purpose |
| --- | --- |
| `stem version` | Show version + build metadata |
| `stem reflect -i <iface>` | Start the reflector in the running daemon |
| `stem test -t <type> -i <iface> --peer <host>` | Run one or more tests (comma-separated) in the running daemon against the reflector at `<host>` |
| `stem web -p <port>` | Start the web UI + REST API |
| `stem service install\|start\|stop\|status\|uninstall` | Manage the Windows service that runs the web daemon (Windows only) |
| `stem license --status` | Show license tier + activation state |
| `stem list-tests` | Catalogue all supported tests, grouped by module |
| `stem help modules` | Module + test type reference |

Run `stem <cmd> --help` for flags. End-to-end workflows, safety limits and
result interpretation: [docs/PERFORMANCE_TESTING.md](docs/PERFORMANCE_TESTING.md).

To run tests from a script (Pro): [docs/API_GUIDE.md](docs/API_GUIDE.md).

## Architecture

```text
ui/src/             → React/TypeScript control plane (Vite)
                          ↓ npm run build
internal/api/ui/    → Built assets (embedded via go:embed)
                          ↓
cmd/stem/           → CLI entry point
internal/
├── services/       → Test module implementations
│   ├── reflector/
│   ├── benchmark/  (RFC 2544)
│   ├── servicetest/(Y.1564, MEF)
│   ├── trafficgen/
│   ├── measure/    (UDP probe)
│   ├── certify/    (RFC 2889, path checks, TSN)
│   └── orchestrator/  test execution + lifecycle
├── api/            → HTTP handlers + WebUI embed
├── auth/           → JWT authentication
├── license/        → Tiered licensing
├── netif/          → Interface discovery
├── reflector/      → Reflector kernel-bypass plumbing
└── version/        → Build metadata (injected via ldflags)
src/dataplane/      → C dataplane (C23, Linux-only): AF_XDP / AF_PACKET
include/            → C headers
```

Only the **Linux amd64 `.deb`/`.rpm`** build links the C dataplane
(`CGO_ENABLED=1`, `.goreleaser.yml`). The Linux tarballs, Linux arm64, macOS
and Windows builds are portable `CGO_ENABLED=0` binaries with **no dataplane**:
they serve the web UI and the API, but the reflector and every test refuse to
start with `CGO dataplane not available on this platform`. Ask the running
daemon rather than guessing — `GET /api/v1/capabilities` reports it, and the
UI gates on that answer.

## Licensing

Two tiers, plus a 14-day trial of the paid one. Free needs no key.

| Tier | Price | What it unlocks |
| --- | --- | --- |
| Free (Reflector) | free | Reflector only — the host serves as a test endpoint for another Stem or a hardware tester |
| Pro | $1,999/yr | Reflector plus RFC 2544, Y.1564, RFC 2889, MEF, TSN latency, TCP throughput, UDP path checks, a UDP probe, custom traffic streams, API tokens and signed PDF reports |
| Trial | free, 14 days | Pro features, no key required |

Every entry in that Pro column is a feature the binary enforces, and
[docs/EDITIONS.md](docs/EDITIONS.md) maps each one to the code that gates it.
The web UI, and the REST API it runs on, work at every tier. What Pro adds is
using the API from a script, with an API token.

Licenses are Ed25519-signed tokens (`MSN1.<payload>.<signature>`, see
[ADR-0007](docs/adr/0007-ed25519-signed-licenses.md)) verified entirely
offline — there is no phone-home — and bound to three devices by default via a
hardware fingerprint. The binary embeds only the public key, so a Stem build
cannot mint a license.

Start a trial from the web UI (Settings → License & updates → Start Trial), or:

```bash
stem license --trial
```

`stem license --status` prints the tier, trial days remaining, device ID and
enabled features; `--activate <token>` activates a key and `--deactivate`
releases the device. While `stem web` is running the command is a client of
that daemon rather than a second writer of the licence file, so a change made
here is in force immediately and needs no restart.

## Build

| Command | Purpose |
| --- | --- |
| `make build` | Full build (frontend + Go backend; C dataplane on Linux) |
| `make test` | Go tests + frontend Vitest (run `npm ci` in `ui/` first) |
| `make lint` | golangci-lint + Biome + clang-tidy + cppcheck |
| `make lint-go` | Go only |
| `make lint-c` | C only (Linux) |
| `make fmt` | Format all (Go + TS + C) |
| `make quick` | Backend-only dev iteration (do **not** ship) |

Packaging has no `make` target: `.deb`, `.rpm`, the Linux/macOS tarballs and
the Windows `.zip` are produced only by GoReleaser in
`.github/workflows/release.yml`. The macOS `.pkg` is built by that workflow's
`macos-pkg` job from the `darwin-arm64` archive with
`deploy/macos/build-pkg.sh`, which also builds one locally for testing.

Verified versions: **Go 1.27.5**, Node.js 26.13.1 (`.nvmrc`), npm 12.2.2.
golangci-lint is the version `.github/workflows/ci.yml` pins; `make lint-go`
installs it.

## REST API (selected)

| Endpoint | Method | Purpose |
| --- | --- | --- |
| `/__version` | GET | Build metadata (no auth) |
| `/api/v1/health` | GET | Server liveness |
| `/api/v1/capabilities` | GET | Platform capabilities (is a dataplane present) |
| `/api/v1/interfaces` | GET | List network interfaces |
| `/api/v1/modules` | GET | List test modules |
| `/api/v1/modules/{name}` | GET | Module details + supported test types |
| `/api/v1/test/start` | POST | Start a run plan |
| `/api/v1/test/stop` | POST | Stop the running test |
| `/api/v1/test/result` | GET | Latest result |
| `/api/v1/stats` | GET | Live run status |
| `/api/v1/auth/login` | POST | Issue JWT |
| `/api/v1/license` | GET / DELETE | License status / remove the activation |
| `/api/v1/license/activate` | POST | Activate a license key |
| `/api/v1/license/trial` | GET / POST | Trial status / start trial |
| `/api/v1/reflector/config` | GET / POST | Reflector configuration |
| `/api/v1/reflector/stats` | GET | Reflector counters |

Every API route is under `/api/v1/`; `/__version`, `/health/live`,
`/health/ready` and `/__capabilities` are unversioned introspection endpoints
registered outside the capability registry. Test execution, settings, mode,
interfaces and the reflector routes require a JWT issued by
`/api/v1/auth/login`, as do the license routes — licence state is entitlement
state (#1317). First-run setup and password recovery are deliberately
pre-session (there is no account yet); `internal/api/server.go`
carries the reason per route and `scripts/check-route-policy.sh` fails the
build if a route bypasses that policy.

## Versioning & Releases

Conventional commits drive [release-please](https://github.com/googleapis/release-please).
Release tags trigger `release.yml` which cross-builds binaries
(Linux amd64/arm64, macOS arm64 — Intel was dropped fleet-wide 2026-06-08 —
and Windows amd64/arm64), `.deb`, `.rpm`, the Linux/macOS tarballs and the
Windows `.zip` — all signed via cosign keyless OIDC and shipped with SLSA-3
provenance + Syft SBOM.

## License

Stem is source-available under the Business Source License 1.1. It converts
to Apache-2.0 on the change date in [LICENSE](LICENSE), which also names the
licensor and the additional use grant.

## Security

See [SECURITY.md](SECURITY.md) for the vulnerability-disclosure policy.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## Related projects

Stem is the performance-testing tool. Two sibling projects round out
the Mustard Seed Networks toolkit:

- **[seed](https://github.com/MustardSeedNetworks/seed)** — portable network diagnostic appliance
- **[niac-go](https://github.com/MustardSeedNetworks/niac-go)** — network device simulator

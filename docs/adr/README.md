# Architecture Decision Records

Durable record of significant architectural decisions for The Stem. Each ADR
captures the Context, the Decision, and its Consequences so the reasoning
survives the people and the diffs. Format mirrors the sibling repos (seed/niac).

| ADR | Title | Status |
| ----- | ------- | -------- |
| [0001](0001-capability-registry.md) | Capability registry for route policy | Accepted |
| [0002](0002-module-registry-single-source.md) | Single source of truth for module metadata + executor | Accepted |
| [0003](0003-dependency-direction-depguard.md) | Dependency direction enforced by depguard | Accepted |
| [0004](0004-auth-and-cors-posture.md) | Single-admin auth model + CORS posture | Accepted |
| [0005](0005-background-component-lifecycle.md) | Background-component lifecycle holder | Accepted |
| [0006](0006-at-rest-encryption-device-keyed.md) | At-rest encryption device-keyed; DEK/JWT separation N/A | Amended |
| [0007](0007-ed25519-signed-licenses.md) | Ed25519-signed license tokens | Amended |
| [0008](0008-dataplane-parser-memory-safety.md) | Memory-safety gate for the C dataplane packet parser | Amended |
| [0009](0009-csrf-defense-in-depth-edges.md) | CSRF defense-in-depth at the edges | Amended |
| [0010](0010-json-wire-casing-convention.md) | JSON wire-casing convention (camelCase API) | Accepted |
| [0011](0011-internal-api-sub-package-decomposition.md) | internal/api sub-package decomposition (ratelimit + sse leaves) | Accepted |
| [0012](0012-in-place-update.md) | In-place update: verification, install and rollback | Proposed |
| [0013](0013-password-step-up-for-host-actions.md) | Password step-up for actions that change the host | Accepted |
| [0014](0014-xdp-default-packet-path.md) | XDP as the default packet path, a latency-first wait policy, and a reported fallback | Accepted |
| [0015](0015-macos-bpf-reflector.md) | A macOS reflector on BPF with Mach real-time workers; no Apple framework layer | Proposed |
| [0016](0016-windows-reflector-packet-path.md) | The Windows reflector packet path | Accepted |
| [0017](0017-paired-reflector-session.md) | A paired session between a test master and a reflector | Accepted |

Status values: Proposed · Accepted · Amended · Superseded.

Fleet decisions recorded outside this repository: the API style. Seed, stem and
niac serve REST/JSON over roots' shared route registrar, and trellis
serves Connect-RPC over its proto contract
(`msn-docs-internal/05-Engineering/API_STYLES.md`, owner decision 10,
2026-09-17; revisit at trellis v1).

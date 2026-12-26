# ADR-0011: internal/api sub-package decomposition

**Status:** Accepted
**Date:** 2026-06-16

## Context

`internal/api` is a single ~6 000-line package that contains the HTTP server,
all route handlers, middleware, the SSE broadcaster, and the rate limiter in
one flat namespace. Cross-cutting concerns (rate limiting, SSE) have no formal
boundary: any file can import any symbol, and the dependency direction from
leaf concerns back into the HTTP transport is invisible to static analysis.

The first decomposition slice (PR #451) extracted the rate-limiter into
`internal/api/ratelimit`. This ADR records the second slice and the general
decomposition plan.

## Decision

Extract isolated, self-contained concerns from `internal/api` into **leaf
sub-packages** of the form `internal/api/<concern>`. A leaf:

- imports ONLY stdlib and other inward packages (never the api transport layer)
- exports a constructor (`New(...)` or equivalent) returning an exported type
- is depguard-gated: a rule named `api-<concern>-isolated` prevents accidental
  upward imports in CI

The api transport layer wires leaves at construction time; no leaf knows about
`internal/api`.

### Completed slices

| Slice | Package | PR |
| ------- | --------- | ----- |
| Rate limiter | `internal/api/ratelimit` | #451 |
| SSE broadcaster | `internal/api/sse` | #452; removed 2026-12-26 with the unused event stream |
| TLS utilities | `internal/api/tlsutil` | #453 |
| CORS origin classification | `internal/api/cors` | this ADR; removed with roots v0.54.0 (`route.CORS`) |

### SSE slice (this ADR)

> **Removed 2026-12-26.** Nothing in Stem read the event stream, so the package,
> its endpoint and the `api-sse-isolated` rule are deleted. The paragraphs below
> record the slice as it was cut.

`internal/api/sse` holds the `Broadcaster` type (fan-out engine), `Frame`
(wire type + `Encode`), and the subscriber bookkeeping. It has zero HTTP
imports. The HTTP handler (`handleSSEEvents`), the publisher loop
(`runReflectorStatsPublisher`), and the endpoint wiring stay in `internal/api`.

The `sse.HeartbeatInterval` constant is exported so the transport layer can
reference it without duplicating the value; the api-layer file (`sse.go`)
re-derives its own constant from the same numeric literal to avoid an import
dependency in the other direction.

### TLS slice (this ADR)

> **Amended by STM-FDN-1 (stem#1337).** The listener, TLS configuration,
> self-signed certificate and port fallback are now roots'
> `pkg/httpserver`, and the never-enabled ACME path was deleted with them.
> `tlsutil` is gone: since roots v0.67.0 the `httpserver.Listener` reloads
> its certificate (on SIGHUP and when the files change) and its
> `Fingerprint` answers `/__version` and the CLI descriptor;
> `activeCertPath` mirrors `httpserver`'s certificate choice for the
> download. The paragraphs below record the slice as it was cut.

`internal/api/tlsutil` holds the TLS material provisioning: the `Config`/
`ACMEConfig` settings structs, `ServerConfig` (the TLS 1.3 [tls.Config]
template), `EnsureSelfSignedCert` (self-signed cert generation), the ACME
manager constructors (`NewACMEManager`, `ACMETLSConfig`), and the
`FingerprintCache` (active-cert SHA-256 fingerprint, exposed via `/__version`).
It depends only on the standard library, `golang.org/x/crypto` (ACME), and
`internal/logging`.

The HTTP serving lifecycle stays in `internal/api`: `startTLS`/`startTLSWithACME`
(listener binding + the port-80 HTTP-01 challenge server) and the two `Server`
methods that bridge the cache to the request path — `activeCertPath` (resolves
the served cert path mirroring `startTLS`'s priority order) and
`tlsFingerprintForResponse`. `DefaultCertsDir` is exported so the api layer
resolves the self-signed default path without duplicating the literal.

Two constants that lived in the old `tls.go` const block but are unrelated to
TLS were rehomed to the api layer rather than dragged into the leaf:
`refreshMultiplier` (auth cookie lifetime → `handlers_auth.go`) and
`acmeReadHeaderTimeoutSec` (transport-layer challenge-server timeout →
`server.go`).

### CORS slice (this ADR)

`internal/api/cors` holds the Origin-header classification used by the CORS
policy: `IsLocalhostOrigin`, `IsSameOrigin`, and `IsRFC1918Origin` (with the
strict, complete-IP-structure validation that rejects bypass tricks like
`localhost.evil.com` and `192.168.1.1.evil.com`). It depends only on stdlib
(`net/url`, `strings`).

The HTTP middleware that consumes the classifiers (`corsMiddleware`), the opt-in
env read (`corsAllowPrivateEnabled`, which logs the credentialed-LAN-origin
warning), and the response-header wiring stay in `internal/api`.

Superseded by roots v0.54.0: `route.CORS` classifies origins, so the
package and its `api-cors-isolated` depguard rule are deleted. Only the opt-in
env read stays in `internal/api`.

### Future slices (candidates)

| Concern          | Notes                                                                                                                                      |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| Handler grouping | the 15 `handlers_*.go` are Server-coupled transport code, not stdlib leaves — needs a naming/grouping decision rather than the leaf recipe |

## Consequences

- The leaf boundary is statically enforced by depguard (`api-ratelimit-isolated`,
  `api-tlsutil-isolated` rules in
  `.golangci.yml`).
- `go vet` + `golangci-lint` catch upward imports at CI time.
- `internal/api` package size decreases incrementally with each slice.
- No behaviour change: endpoints, event types, and publish sites are identical.

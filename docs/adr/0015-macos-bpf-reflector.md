# ADR-0015: A macOS reflector on BPF with Mach real-time workers; no Apple framework layer

**Status:** Proposed (2026-12-17; on hold for hardware)

## Context

The owner wants Stem's reflector to be as fast and as steady as each platform
allows, accepting that macOS is the most limited. They hold an Apple Developer
account and asked whether Swift and Apple frameworks would help.

The [macOS findings](../audits/MACOS_REFLECTOR_2026-12-17.md) change the
question:

- **There is no macOS reflector today.** The darwin build is pure Go with a
  stub dataplane (stem#1650). The `__APPLE__` branches in
  `src/reflector/core.c` call a `get_bpf_platform_ops()` that no commit in
  this repository has ever defined, and log an unsourced "10-50 Mbps" limit. So this decision is
  whether to **build** a macOS path, not how to tune one.
- **Only BPF can reflect an ITO frame.** `NWEthernetChannel` refuses
  IPv4. `NEFilterPacketProvider` can only allow, drop or delay. DriverKit
  replaces the NIC driver and needs an entitlement Apple grants per hardware
  vendor. None of them can carry the frame, so Swift has no part in the
  packet path.
- **Mach time-constraint scheduling is the lever that matters.** On an M2 a
  blocked worker wakes with p99 19–27 µs, against 0.67–6.5 ms at default
  policy (three runs). QoS classes do not help.
- **A loopback BPF spike works.** `feth` needs root, which this session did
  not have. On `lo0`, BPF read/write at RT reflected 64–1518 B with zero loss
  up to the probe's ~110–160k pps limit. At 100 Mbps the p99 was 37–38 µs.
  At default policy the p99 at 1 Mbps was 2.5–6 ms. Immediate mode is
  required, and it costs about 44 % of a core at ~110k pps. So small-frame
  line rate is out of reach (an assumption the hardware run tests).
  `lo0` is not Ethernet, so the Ethernet write path is still untested.
  No published macOS BPF throughput figures were found. The findings tag
  each claim as measured, primary source or assumption, and list the open
  questions only hardware can settle.

## Options, ranked by gain for cost

| # | Option | Gain | Cost | Verdict |
| --- | --- | --- | --- | --- |
| 1 | **BPF C backend + Mach RT workers.** A `bpf_platform.c` behind the existing `platform_ops_t` seam. The workers are pthreads blocking in `kevent()` at `THREAD_TIME_CONSTRAINT_POLICY`. It uses a 16 MiB `BIOCSBLEN`, `BIOCIMMEDIATE` and `BIOCSHDRCMPLT`, and `BIOCSSEESENT=0` to skip its own transmits. Batched reads; batched writes via `BIOCSBATCHWRITE` only when the private ioctl is accepted. | The only working path. Measured scheduling gain: p99 from milliseconds to ~20–30 µs | About 1–1.5 weeks: one backend file (~450 lines, like `packet_platform.c`; the rest of the C reflector already compiles on macOS); replace the GCD worker scaffolding in `core.c`; Apple branches in `util.c`; darwin moves from `CGO_ENABLED=0` to a cgo build on the existing `macos-latest` release job; a macOS CI job for the C build and unit tests | **Build, if the gates below pass** |
| 2 | Pure-Go BPF backend (`x/sys/unix` ioctls) | Keeps the darwin build cgo-free | Cannot set Mach thread policy without cgo. The GC adds tail. It also duplicates the C reflection logic (`netally.c`, signature filters) in Go | Reject: loses the main lever and forks the parser |
| 3 | Swift helper over XPC (Network.framework or NetworkExtension) | None: neither can carry IPv4 at L2 | System extension, entitlements, an operator approval step, an XPC contract | Reject |
| 4 | DriverKit dext | Possibly a lower-overhead path on one NIC model | Vendor entitlement Apple grants on request; a driver per chipset; replaces Apple's driver | Reject |
| 5 | Do nothing: macOS stays "reflector not supported" (already reported truthfully since stem#1650) | — | Zero; plus delete the dead `__APPLE__` code and fix ADR-0014's wording | **Fallback if the gates fail** |

## Feature-scope gate

1. **Problem.** A technician with a MacBook and a USB or Thunderbolt Ethernet
   adapter wants to be the far end of a NetAlly ITO test without a Linux box.
   Evidence: the owner's request, and stem#1650 (the darwin daemon advertised
   a reflector it could not run). **There is no customer report.** This is the
   weakest point.
2. **In strategy.** Yes. The reflector is Stem's free tier, and macOS is a
   supported platform (master rules: features work the same on all three, or
   the limit is written down).
3. **Cost vs value.** Build cost is 1–1.5 weeks. The permanent cost is a
   darwin cgo build, a macOS CI leg, and one more packet backend to keep in
   step with ADR-0008's parser gate. It serves a free-tier user on one
   platform. The ratio is acceptable only as a bounded build with the kill
   criteria below.
4. **Cheapest thing.** Option 5 already tells the user the truth. Running the
   Linux reflector in a VM on the Mac is not cheaper for the user, and a VM
   adds its own jitter. Option 1 is the cheapest thing that actually reflects.

**Verdict: reshape smaller.** Option 1 only: no Swift, no system extension,
no private-ioctl dependency, reflector only (no test master on macOS).

## Marketability gate

1. **Who pays.** Nobody directly; the reflector is free. The value is a funnel:
   a NetAlly shop already on Macs installs Stem free, then buys Stem Pro for a
   Linux test master.
2. **Willingness to pay vs cost to serve.** No revenue attaches. The cost is
   bounded at ~1.5 weeks plus a CI leg.
3. **Differentiation.** Stem's Linux reflector does not run on a Mac. Whether
   NetAlly offers a Mac-native reflector is unverified. A signed, notarized
   `.pkg` that reflects ITO on a Mac is at best a narrow difference.
4. **Distribution.** The macOS `.pkg` already ships (Developer ID signed,
   notarized, stapled).
5. **Kill criteria.** Stated below.

**Verdict: deliberate non-market build**, a funnel / parity item. Reason: the
owner wants every platform at its best. Time budget: 1.5 weeks including the
spike. No market rationale is to be backfilled later.

## Decision (proposed)

**Hold (owner, 2026-12-17).** Nothing is built until the hardware exists. The
owner is getting a Thunderbolt 10GbE adapter for the Mac.

1. **Prerequisite: hardware.** The Thunderbolt 10GbE adapter is on the Mac,
   on the same L2 as a Linux prober host (dev-srv-fedora). Connecting it is
   the owner's step. No CLI is needed from the operator.
2. **Step 1 after approval: the BPF spike plus measurement (2–3 days, outside
   the product).** Bring the loopback spike in the findings onto the wire.
   - The reflector uses immediate mode always, a batch write when a read
     returns more than one frame, and Mach RT workers blocking on the fd.
   - Measure it with the Linux ITO prober across the full matrix: 1 Mbps,
     100 Mbps, 1 Gbps, 10 Gbps and max; 64, 512 and 1518 B; p50/p99/p99.9,
     IPDV, loss and CPU.
   - Measure a Linux-to-Linux baseline on the same switch, and an ICMP echo
     to the Mac as the stack reference.
   - The same run settles the open questions in the findings: ceiling,
     driver latency, batch write on a real driver, MAC privacy, RT demotion,
     offloads, ICMP, chipset, long-run stability.
3. **Kill or ship.** Kill criteria, at 512 B on the wired adapter:
   - at 100 Mbps: loss above 0.01 %, or p99 more than 200 µs above the Linux
     baseline;
   - at 1 Mbps: IPDV above 50 µs.

   If any is hit, take option 5 and record the numbers here. Otherwise build
   option 1 in the product. On loopback the absolute numbers are encouraging:
   512 B at 100 Mbps showed 0 loss and p99 38 µs, and 1 Mbps showed IPDV
   9–13 µs. The p99 criterion needs the Linux baseline, which only the wire
   run gives.

   **Record, don't kill, on throughput.** Write down the highest zero-loss
   rate per frame size. A macOS reflector that is steady but cannot do
   small-frame line rate still ships, with that limit shown in the UI.
4. **Either way**, delete the dead `__APPLE__` scaffolding in `core.c`: the
   GCD queues, the missing `get_bpf_platform_ops()` and the unsourced banner.
   ADR-0014's "macOS (BPF) keeps its own path" is wrong today; the stem-afxdp
   work corrects that line. Under option 1 the sentence becomes true; under
   option 5 there is no macOS path.
5. **Operator experience.** No new approval step.
   - The `.pkg` already installs `com.stem` as a system LaunchDaemon with no
     `UserName`, so it runs as root and can open `/dev/bpf*`.
   - The interface is chosen in the web UI, as on Linux.
   - The dataplane reports "macOS BPF" as its path, in the same way ADR-0014
     reports the rung reached.
6. **Private ioctls are optional.** `BIOCSBATCHWRITE`, `BIOCSWRITEMAX` and
   `BIOCSDIRECTION` are not in the public SDK. The backend probes for them at
   start and falls back to single writes and `BIOCSSEESENT=0`.

## Consequences

- No Swift and no Apple framework in the packet path. This is not a gap: the
  frameworks cannot do the job.
- The darwin release becomes a cgo build on `macos-latest`. The goreleaser
  job on Linux stops building darwin.
- macOS reflection stays a functional endpoint, not a precision one: there is
  no core isolation, and the max stays in milliseconds under load. The UI says
  so beside the path name.
- Windows is decided in [ADR-0016](0016-windows-reflector-packet-path.md).
  If it needs a C backend (its Npcap rung), that backend lands behind the same
  `platform_ops_t` seam, so each platform is one backend file.

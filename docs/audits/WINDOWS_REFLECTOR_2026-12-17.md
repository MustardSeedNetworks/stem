# Windows reflector: current state and reference techniques (2026-12-17)

**Ask:** make Stem's Windows reflector as fast as Windows allows. The
reference is NetAlly's Windows reflector, which the owner reports at about
8.5 Gbps. No baseline for it is recorded, and it was not reproduced here.

**Result:**

- **Stem has no Windows packet path.** Windows builds use `CGO_ENABLED=0`, so
  the reflector compiles to `internal/reflector/dataplane/dataplane_stub.go`
  (`!cgo || !linux`). `New` returns `ErrNotSupported`, and the capability
  reason reads "CGO + Linux required".
  - Npcap was never implemented. The only mentions are a CI comment (#836,
    "the runner has no Npcap") and ADR-0014.
  - macOS is in the same position. ADR-0014 §2 said "macOS (BPF) and Windows
    (Npcap) keep their own paths", and that was not true of the code.
- So there is nothing of Stem's to tune or measure. The question is **which
  Windows path to build first**, and ADR-0016 answers it.
- **No measurements were run.** The benchmark host named in the brief
  (`dev-srv-windows2025`) does not answer, and the lab has no running Windows
  Server VM. Loading the reference driver also needs test signing in that VM,
  which waits on the owner. The matrix below is the plan, not a result.

## 1. Techniques behind a driver-based Windows reflector

This is from a read-only study of the reference. It records techniques only,
and no code was taken.

| Question | Technique |
| --- | --- |
| Capture/inject path | An NDIS 6 lightweight filter (modifying, optional, Ethernet only), not Npcap or any user-mode packet I/O. |
| Where reflection runs | In the filter's receive handler at DISPATCH_LEVEL, inside the NIC's receive DPC. A matched frame goes straight back down with `NdisFSendNetBufferLists`, never up the stack or into user mode. This turnaround is the source of the throughput. |
| Match | Cheapest test first: destination MAC is the adapter's own, then IPv4, then UDP, then the ITO signature. Non-matches pass up unchanged. |
| Reflection | Swaps MAC, IPv4 addresses and UDP ports, and recomputes no checksums. A one's-complement sum doesn't depend on order, so both checksums stay valid. Stem's `REFLECT_MODE_ALL` already does the same. |
| Batching and buffers | None. Every reflected frame is copied into a fresh allocation, which is the remaining cost a driver would remove (lookaside list, pre-allocated NBL pool, or rewriting in place). |
| Threading, priority, CPU placement | None of its own. It runs on whichever core RSS steers the receive DPC to, so it scales with RSS and costs nothing when idle. |
| Signing and install | An INF of class `NetService` installed through `INetCfg`, wrapped in an MSI. Shipping one means signing the driver (section 2). |

**What transfers to Stem:**

1. Reflect at the lowest layer and turn the frame around there. On Linux that
   is `XDP_TX` (ADR-0014 §3). On Windows it is a filter driver or an XDP hook.
2. Don't recompute checksums. Stem already doesn't.
3. Let RSS spread the work rather than pinning one worker.
4. Cost nothing when idle. This matches ADR-0014's blocking wait policy.

## 2. Windows facts checked against primary sources

| Fact | Source |
| --- | --- |
| The free Npcap edition may not be redistributed and has no silent installer. Shipping it in a product needs the OEM Redistribution License: the enterprise tier is $79,980 perpetual plus $19,980 a year, and smaller tiers exist. | [npcap.com/oem/redist](https://npcap.com/oem/redist) |
| Windows Server 2016 and later loads no attestation-signed driver. Server needs a dashboard-signed driver that passed the HLK (WHCP). Attestation, which needs an EV certificate, is enough for Windows 10/11 client. | [Driver signing offerings](https://learn.microsoft.com/windows-hardware/drivers/dashboard/driver-signing-offerings) |
| XDP for Windows (MIT) v1.4 (2026-07-29) supports **Windows Server 2022 and 2025, x64**. It installs from a NuGet runtime (`xdp-setup.ps1 -Install xdp`). Its docs distinguish "official production-signed" releases from test builds. Whether the v1.4 NuGet package is production-signed has not been checked on a host. | `microsoft/xdp-for-windows` `docs/usage.md`, `docs/release.md` |
| Built-in rule actions are DROP, PASS, REDIRECT (to an AF_XDP socket) and L2FWD. **L2FWD swaps only the Ethernet addresses** and transmits. Matches reach UDP ports and IP/port tuples, but not payload bytes. | `published/external/xdp/program.h`, `src/xdp/programinspect.c` `XdpL2Fwd` |
| An eBPF program on XDP's hook (`xdp_ebpf`) could match the signature and transmit in the kernel. However, eBPF for Windows binaries "are not yet signed by Microsoft": they load only with test signing or a kernel debugger. Native eBPF programs are also built as driver files that need signing of their own. | `microsoft/ebpf-for-windows` `docs/GettingStarted.md` |

## 3. Measurement plan (not run)

Once a Windows host exists, each cell runs against Stem's chosen path and
against the NetAlly reflector, on the same host and NIC:

| Rate | Frame sizes | Per cell |
| --- | --- | --- |
| 1 Mbps, 100 Mbps, 1 Gbps, max | 64, 512, 1518 B | p50 / p99 / p99.9 RTT, IPDV, loss, reflector CPU |

The rig needs:

- a Windows host: a VM, or bare metal for the max column;
- test signing turned on for the reference driver;
- a generator that sends ITO frames at 1 Gbps and above: a NetAlly tester or
  Stem's Linux dataplane. The jitter study's Python prober tops out around
  12 kpps, but its kernel-timestamped RTT is reused for the latency cells;
- 10G to see the reference's ceiling.

| Reflector | Every cell |
| --- | --- |
| Stem (Windows) | **no path**: the build has no Windows reflector |
| NetAlly filter driver | **not run**: no Windows host, and test signing waits on the owner |

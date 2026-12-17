# Windows reflector: current state, techniques and validated facts (2026-12-17)

**Ask:** make Stem's Windows reflector as fast as Windows allows. The
reference is NetAlly's Windows reflector, which the owner reports at about
8.5 Gbps.

**Status: on hold until hardware exists (owner, 2026-12-17).** This report
collects what can be established without hardware, so that the bench work
starts from facts.

Each claim carries one of three tags:

- **[measured]**: we measured it. Nothing in this report is, because there is
  no Windows bench.
- **[source]**: a primary source, with a link. "Stem source" means this
  repository at the PR's base commit.
- **[assume]**: inference or assumption, to be tested on hardware.

## 1. Stem today

| Claim | Tag |
| --- | --- |
| The Windows release build uses `CGO_ENABLED=0`, so the reflector compiles to `internal/reflector/dataplane/dataplane_stub.go` (`!cgo \|\| !linux`), and `New` returns `ErrNotSupported`. | [source] Stem source, `.goreleaser.yaml` (`stem-windows`), `dataplane_stub.go` |
| Stem has never had an Npcap path. The only mentions are a CI comment (#836) and ADR-0014. macOS is the same; ADR-0015 covers it. | [source] `git log -S npcap` |
| The C reflector's portable core is the parse and swap in `packet.c`, behind a `platform_ops_t` (`recv_batch` / `send_batch` / `release_batch`). | [source] `include/reflector.h`, `src/reflector/core.c` |
| Porting the C reflector to Windows breaks in three places. (1) `core.c` threads: `pthread_*`, `pthread_setaffinity_np`, `sched.h`, `signal.h`, `unistd.h`. (2) `util.c`: Linux ioctls and ethtool. (3) No Windows backend exists, so a new `npcap_platform.c` or XSK backend would be needed. `packet.c` needs only `ntohs`/`htons` and `pthread_once`. | [source] Stem source (include survey) |
| Any C path on Windows turns on cgo for the Windows release. That needs a mingw-w64 cross toolchain for amd64, and llvm-mingw for arm64, in GoReleaser. Today every non-Linux target builds with `CGO_ENABLED=0`. | [source] `.goreleaser.yaml`; toolchain need [assume] |
| A compile-only proof against the Npcap SDK was not run. mingw-w64 is not installed here, and downloading the SDK was out of scope while work is on hold. | — |

## 2. How a driver-based Windows reflector works (techniques)

These come from a read-only study of the reference. Techniques only; no code
was taken. A fuller study is kept outside this public repo.

| Technique | Tag |
| --- | --- |
| An NDIS 6 lightweight filter (modifying, optional, Ethernet only) reflects inside its receive handler and sends straight back down with `NdisFSendNetBufferLists`. No user mode, no IP stack, no threads of its own. | [source] reference driver source |
| In the receive handler: when the miniport lends buffers (`NDIS_RECEIVE_FLAGS_RESOURCES`), the filter must copy anything it keeps and return quickly. Otherwise it owns the NBLs until it returns them. | [source] [Receiving data in a filter driver](https://learn.microsoft.com/en-us/windows-hardware/drivers/network/receiving-data-in-a-filter-driver) |
| Per receive indication, all of its reflections go down in one send call. When buffers are lent, it sends one per frame. | [source] reference driver source |
| Each reflected frame is copied into a fresh allocation, MDL and NBL, and freed on send-complete. The reference's own plan names this as its main remaining cost. | [source] reference driver source and docs |
| Match is cheapest test first: own MAC, IPv4, UDP, then the signature at a fixed offset. Untagged frames with 20-byte IP headers only. The three pairs are swapped and checksums are not recomputed. | [source] reference driver source |
| It has no RSS or queue logic: it runs on whichever CPU the miniport indicates on. A single test flow hashes to one queue and therefore one CPU. | [source] absence in reference source; the one-CPU consequence is [assume] |
| A hand-written NDIS filter carries real robustness risk. The reference has an allocation-failure path that can bug-check the host, and a pause handler that does not wait for its own in-flight sends. | [source] reference driver source |
| Install is an INF of class `NetService` through `INetCfg` from an MSI custom action. The build produces an unsigned catalog. An optional `-TestSign` makes a throwaway self-signed certificate for test-signing mode. | [source] reference repo build and installer |
| An LWF that does not opt out makes NDIS disable UDP receive coalescing (URO) on the miniport at bind. | [source] [UDP RSC offload](https://learn.microsoft.com/en-us/windows-hardware/drivers/network/udp-rsc-offload) |
| Microsoft's starting point is the `network/ndis/filter` sample, a pass-through NDIS 6 filter under MS-PL. | [source] [Windows-driver-samples](https://github.com/microsoft/Windows-driver-samples/tree/main/network/ndis/filter) |

**What transfers to Stem**, by principle:

- reflect at the lowest layer the platform allows, and turn the frame around
  there;
- never recompute checksums;
- let RSS spread the work;
- cost nothing when idle.

## 3. The options, from primary sources

### Npcap

| Claim | Tag |
| --- | --- |
| Latest release 1.90 (2026-10-21). Supports every Windows version Microsoft supports, on x86, x64 and ARM64. | [source] [releases](https://github.com/nmap/npcap/releases), [Users' Guide](https://npcap.com/guide/npcap-users-guide.html) |
| Send queues (`pcap_sendqueue_alloc/queue/transmit`) batch frames into one buffer. `sync=0` sends as fast as possible. `sync=1` follows timestamps, busy-waiting only for gaps under 50 µs. | [source] `docs/npcap-api.xml`, `CHANGELOG.md` in [nmap/npcap](https://github.com/nmap/npcap) |
| Since 1.7x the send path is "significantly streamlined" (no copy), and a handle can have concurrent sends. | [source] `CHANGELOG.md` |
| The kernel buffer defaults to 1 MB (`pcap_setbuff`). Min-to-copy defaults to 16,000 bytes (`pcap_setmintocopy`): larger means fewer reads, smaller means lower latency. Read timeout defaults to 1 s. Immediate mode delivers each packet on arrival. | [source] `docs/npcap-api.xml`, `docs/npcap-internals.xml`, [pcap(3)](https://npcap.com/guide/wpcap/pcap.html) |
| One read returns many packets once min-to-copy is reached. | [assume] implied by the min-to-copy design |
| Free licence: five copies, and no redistribution without consent. Free-software authors may "ask your users to download and install Npcap themselves". | [source] [LICENSE](https://github.com/nmap/npcap/blob/master/LICENSE) |
| OEM Redistribution, perpetual plus maintenance per year (quarterly term in brackets): Small $39,980 + $11,980 ($6,980); Mid-sized $59,980 + $14,980 ($8,980); Enterprise $79,980 + $19,980 ($11,980). | [source] [npcap.com/oem/redist](https://npcap.com/oem/redist) |
| Fleet policy is never to bundle Npcap: the installer launches the official installer for the user (owner decisions §36.3). A Stem customer with more than five reflector hosts would exceed the free licence on their side. | [source] owner decisions §36.3; the licence consequence is [assume], for counsel to confirm |
| Published Npcap throughput figures. | not found |

### XDP for Windows

| Claim | Tag |
| --- | --- |
| v1.4.0 (2026-07-29) is current, after v1.3 (2026-02-23). Each release is supported for 18 months, and release branches are for stable products. | [source] [docs/release.md](https://github.com/microsoft/xdp-for-windows/blob/main/docs/release.md) |
| Officially supported on Windows Server 2022 and 2025. Usage docs say x64, and CI also runs Server 2025 arm64. There is no statement on client Windows 10/11. | [source] [docs/faq.md](https://github.com/microsoft/xdp-for-windows/blob/main/docs/faq.md), [docs/usage.md](https://github.com/microsoft/xdp-for-windows/blob/main/docs/usage.md), v1.4.0 release notes |
| The runtime ships as a NuGet package (`xdp-setup.ps1 -Install xdp`), and the MSI is gone. The docs contrast "official production-signed" releases with test builds, but whether the v1.4 NuGet runtime is production-signed was not confirmed. | [source] docs/usage.md; signing status is open |
| AF_XDP is header-only: inline functions issue ioctls to `xdp.sys`. The API is `XskCreate`, `XskBind`, `XskNotifySocket` (poke, optionally wait) and single-producer single-consumer rings. | [source] docs/usage.md, [docs/afxdp.md](https://github.com/microsoft/xdp-for-windows/blob/main/docs/afxdp.md) |
| Generic XDP works on any NDIS interface. Native XDP needs an updated miniport, and no list of native-capable NICs is published. | [source] docs/usage.md; native NIC list not found |
| **The rules API (`XDP_RULE`, `XdpCreateProgram`) is "deprecated and planned for removal", and users should move to eBPF.** The rules API's L2FWD action swaps only MAC addresses. | [source] docs/faq.md, `src/xdp/programinspect.c` `XdpL2Fwd` |
| eBPF on the XDP hook can return `XDP_TX`, which bounces the frame out the same NIC. | [source] [docs/ebpf.md](https://github.com/microsoft/xdp-for-windows/blob/main/docs/ebpf.md) |
| **eBPF for Windows is "not yet signed by Microsoft"**: test signing or a kernel debugger only. Its 1.6 to 1.8 releases are pre-releases. Release builds have neither interpreter nor JIT on HVCI systems. | [source] [ebpf-for-windows GettingStarted](https://github.com/microsoft/ebpf-for-windows/blob/main/docs/GettingStarted.md), README, releases |
| Published XDP for Windows throughput figures. | not found |

### A driver of our own: signing

| Claim | Tag |
| --- | --- |
| Since Windows 10 1607, kernel drivers must be dashboard-signed, and opening the dashboard (Partner Center) account needs an EV code-signing certificate. | [source] [Kernel-mode code signing policy](https://learn.microsoft.com/en-us/windows-hardware/drivers/install/kernel-mode-code-signing-policy--windows-vista-and-later-), [Code signing requirements](https://learn.microsoft.com/en-us/windows-hardware/drivers/dashboard/code-signing-reqs) |
| Attestation signing is "for testing purposes only", is not published to Windows Update for retail, and covers Windows 10/11 desktop only. | [source] [Driver signing offerings](https://learn.microsoft.com/en-us/windows-hardware/drivers/dashboard/driver-signing-offerings) |
| Windows Server 2016 and later does not accept attested filter drivers. It needs HLK-passed, dashboard-signed (WHCP) drivers. | [source] Driver signing offerings |
| An attestation-signed driver installed by our own MSI loads on retail Windows 11 with Secure Boot and HVCI on. | [assume]: widely done, but the Microsoft page reads as test-only, so verify on hardware |
| EV certificate price. | not found on Microsoft pages (vendor pricing) |

### Winsock Registered I/O (RIO)

| Claim | Tag |
| --- | --- |
| `RIOReceive`/`RIOSend` batch with `RIO_MSG_DEFER` plus `RIO_MSG_COMMIT_ONLY`. `RIODequeueCompletion` returns many completions per call. Queues have no locks, so it is one queue per thread. | [source] [RIOReceive](https://learn.microsoft.com/en-us/windows/win32/api/mswsock/nc-mswsock-lpfn_rioreceive), [RIODequeueCompletion](https://learn.microsoft.com/en-us/windows/win32/api/mswsock/nc-mswsock-lpfn_riodequeuecompletion) |
| RIO is available since Windows 8 and Server 2012. | [assume]: the Microsoft pages fetched don't state a minimum |
| Third-party measurement on a Server 2012 release candidate over 10G: about 492k datagrams/s with RIO vs 384k with IOCP. | [source] [serverframework.com (2012)](https://serverframework.com/asynchronousevents/2012/08/winsock-registered-io-io-completion-port-performance.html), third party and old |
| USO (send offload) is in Windows 10 2004 and later. URO (receive coalescing) is in Windows 11 24H2 and Server 2022 and later, and only coalesces same-flow, same-size datagrams. | [source] [USO](https://learn.microsoft.com/en-us/windows-hardware/drivers/network/udp-segmentation-offload-uso-), [URO](https://learn.microsoft.com/en-us/windows-hardware/drivers/network/udp-rsc-offload), [NDIS 6.89](https://learn.microsoft.com/en-us/windows-hardware/drivers/network/introduction-to-ndis-6-89) |
| A socket responder answers only on the ports it binds. The stack rewrites IP ID and TTL. A NetAlly tester accepts stack-built replies. | port and rewrite [assume] (standard socket behaviour); tester acceptance is **unknown** |

## 4. Open questions, and the hardware test that answers each

| # | Question | Test |
| --- | --- | --- |
| Q1 | What does the reference actually sustain, at which frame sizes, and with what latency? | Baseline matrix (section 5) on 10G with the test-signed reference driver |
| Q2 | Does a NetAlly tester accept stack-built replies (new IP ID/TTL), in `mac-ip` and `all` modes? | LinkRunner 100G (owned) against a minimal Winsock responder |
| Q3 | RIO: pps and latency per core at 64/512/1518 B; does it reach 1 Gbps line rate, and how far toward 10G? | RIO spike on the same host |
| Q4 | Does RIO work from cgo-free Go (function table through `WSAIoctl`, completion handling)? | The spike itself; no hardware needed beyond a Windows box |
| Q5 | Is the v1.4 XDP NuGet runtime production-signed, and does it load with Secure Boot on? | Install on the Windows Server bench VM, check `Get-AuthenticodeSignature` |
| Q6 | Generic vs native XDP on the bench NIC: throughput and CPU | XSK redirect sample on Server 2025 with the passed-through NIC |
| Q7 | Npcap: pps and latency with send queues, a larger buffer and immediate mode | Npcap path on the same host (only if RIO fails Q2/Q3) |
| Q8 | Does an attestation-signed LWF load on retail Windows 11 with Secure Boot and HVCI on? | Only if option 3 is ever reopened |
| Q9 | Single-flow scaling: does one test flow pin to one CPU under RSS, for each path? | Per-CPU utilisation during Q1/Q3/Q6 |

## 5. Measurement plan (not run: waiting for hardware)

| Rate | Frame sizes | Per cell |
| --- | --- | --- |
| 1 Mbps, 100 Mbps, 1 Gbps, max | 64, 512, 1518 B | p50 / p99 / p99.9 RTT, IPDV, loss, reflector CPU |

| Reflector | Every cell |
| --- | --- |
| Stem (Windows) | **no path**: the build has no Windows reflector |
| NetAlly filter driver | **not run, waiting for hardware** |

**Hardware direction (owner, 2026-12-17):** a real x86 Windows machine, or a
Proxmox VM with a 10G NIC passed through over PCIe (the whole device or an
SR-IOV VF).

- UTM on the Apple Silicon Mac is out. It runs Windows on ARM with no PCIe
  passthrough, and the reference's x64 driver won't load there.
- The lab owns no 10G host NIC today. The 10G ports it has are on the core
  switch.
- The buy list holds the parts for this bench: two Minisforum MS-01 and one
  ConnectX-4 Lx 25G. The owned NetAlly LinkRunner 100G is the generator.
  Source: msn-lab equipment lists, 2026-12-17.
- Starting a VM and turning on test signing remain the owner's call.

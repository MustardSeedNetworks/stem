# macOS reflector: packet path and scheduling findings (2026-12-17)

Feeds [ADR-0015](../adr/0015-macos-bpf-reflector.md).

Every claim carries one tag:

- **[M]** measured on this Mac (Mac14,2, M2 4P+4E, macOS 27.2.1, on AC power);
- **[P]** primary source: Apple SDK header, xnu source or Apple documentation, cited;
- **[A]** assumption, not yet checked.

## Summary

1. **Stem has no macOS reflector.** **[P]** The darwin release is
   `CGO_ENABLED=0` (`.goreleaser.yml`, `stem-darwin`), so it gets
   `internal/reflector/dataplane/dataplane_stub.go`, which returns
   `ErrNotSupported`. `/api/v1/capabilities` reports this (stem#1650).
2. **Dead Apple code in the C reflector.** **[P]** `src/reflector/core.c`
   calls `get_bpf_platform_ops()` under `__APPLE__`. No such function exists,
   and no commit tree in this repository, from the root commit on, has ever
   held a BPF backend.
   - The same branch logs an unsourced "10-50 Mbps maximum" banner, which the
     loopback spike below contradicts.
   - ADR-0014's "macOS (BPF) keeps its own path" is wrong.
3. **The rest of the C reflector already builds on macOS.** **[M]** `core.c`,
   `packet.c`, `netally.c`, `util.c` and `nic_detect.c` pass
   `clang -std=c2x -fsyntax-only` with no errors. Only the packet backend is
   missing.
4. **BPF is the only public macOS API that can reflect an ITO frame**
   (Ethernet II / IPv4 / UDP). **[P]** Every Apple framework either cannot
   carry EtherType 0x0800 or cannot transmit (table below).
5. **Scheduling is the main lever.** **[M]**
   - At default policy, a BPF reflector has a millisecond tail even at 1 Mbps.
   - At Mach `THREAD_TIME_CONSTRAINT_POLICY` the tail is tens of microseconds.
6. **Immediate mode is required; it costs CPU at high rates.** **[M]**
   - Without `BIOCIMMEDIATE` the p50 is 1.5–6 ms.
   - With it, a read returns about one frame, so the reflector spends about
     44 % of a core at ~110k pps.
   - Batch writes cut CPU about 5×, but this was measured only with
     immediate mode **off**. In the chosen config (immediate on) they made no
     difference. **[A]** At line rate on a NIC, reads will carry several
     frames and batching should pay off. Open question 3 tests this.
7. **No ceiling found yet.** **[M]**
   - On loopback the reflector held ≥160k pps with 0–0.018 % loss at 5.5 %
     CPU (immediate off, batch on). The probe, not the reflector, was the
     limit.
   - For scale, line rate is 1.49M pps at 64 B on 1 Gbps and 14.9M pps on
     10 Gbps. **[A]** One BPF worker at ~44 % of a core per ~110k pps in
     immediate mode will not reach small-frame line rate even at 1 Gbps.
     Expect a macOS reflector to be latency-good at low and medium rates and
     throughput-limited at small frames. Open question 1 measures it.
8. **Nobody has published macOS BPF throughput figures that we could find**
   (see "Published numbers").

## Frameworks: can it see and send raw L2 frames?

The test for each: can it receive **and** transmit a full Ethernet frame
carrying IPv4/UDP on a physical NIC, at line rate?

| Lever | ITO reflection | Evidence | Entitlement | Notarization / approval | Interface to Stem |
| --- | --- | --- | --- | --- | --- |
| BPF `/dev/bpfN` | **Yes** | **[P]** xnu `bsd/net/bpf.c`: with `BIOCSHDRCMPLT` a write goes out as given. **[M]** read, write and the ioctls below work here, but only on `lo0` (`DLT_NULL`). Writing a full Ethernet header is not yet exercised (open question 11) | None. Node permission only | None beyond the existing Developer ID `.pkg`. The daemon runs as root (**[P]** `deploy/launchd/com.stem.plist` has no `UserName`) | C backend behind `platform_ops_t` |
| Network.framework [`NWEthernetChannel`](https://developer.apple.com/documentation/network/nwethernetchannel) | **No** | **[P]** SDK `Network.framework/Headers/ethernet_channel.h`: the EtherType "cannot be an EtherType already handled by the system, such as IPv4" | `com.apple.developer.networking.custom-protocol` (same header and doc page) | — | — |
| [`NEFilterPacketProvider`](https://developer.apple.com/documentation/networkextension/nefilterpacketprovider) | **No** | **[P]** SDK `NetworkExtension.framework/Headers/NEFilterPacketProvider.h`: the handler gets `const void *packetBytes` and returns Allow, Drop or Delay. There is no inject or modify call | `com.apple.developer.networking.networkextension` (packet filter, system extension) | System extension approval: System Settings → General → Login Items & Extensions on macOS 15+ ([Apple support 120363](https://support.apple.com/en-us/120363)). **[A]** Developer ID + notarization (Apple TN3134, not fetched) | XPC to a Swift app |
| [`NEPacketTunnelProvider`](https://developer.apple.com/documentation/networkextension/nepackettunnelprovider) / [`NEAppProxyProvider`](https://developer.apple.com/documentation/networkextension/neappproxyprovider) | **No** | **[P]** SDK `NEPacketTunnelFlow.h`: it is used "to tunnel IP packets". App proxies carry TCP/UDP flows (`NEAppProxyFlow`), not frames | `com.apple.developer.networking.networkextension` | As above | — |
| NetworkingDriverKit ([`IOUserNetworkEthernet`](https://developer.apple.com/documentation/networkingdriverkit/iousernetworkethernet)) | **Not as an add-on** | **[P]** DriverKit 27.3 SDK `NetworkingDriverKit.framework`: Tx/Rx submission and completion queues for **writing the NIC driver**. `IOUserNetworkEthernetNicProxy.h` is a sleep-proxy keepalive offload, not a tap | `driverkit.family.networking` plus a transport entitlement scoped to vendor IDs, requested from Apple ([requesting DriverKit entitlements](https://developer.apple.com/documentation/driverkit/requesting-entitlements-for-driverkit-development)) | System extension approval, as above | IOUserClient |
| Mach `THREAD_TIME_CONSTRAINT_POLICY` | Scheduling | **[M]** below; **[P]** xnu `osfmk/kern/thread_policy.c` | None; unprivileged **[M]** | — | C, in the worker |
| QoS classes | Scheduling, no gain | **[M]** below | None | — | — |
| CPU placement | Not available | **[P]** There is no affinity API on Apple silicon; [os workgroups](https://developer.apple.com/documentation/os/workgroups) are documented for real-time audio | — | — | — |

The one route below BPF is a dext that _replaces_ the driver for one 10GbE
chipset and reflects inside its receive path.

- **[A]** It would need Apple to grant a transport entitlement for that
  vendor's IDs, and it would have to out-match Apple's in-box driver.
- It means owning a NIC driver, so it is not a realistic option.
- For scale, one forum report has a third-party RTL8127 10GbE dext at
  9.4 Gbit/s TCP ([forum 845512](https://developer.apple.com/forums/thread/845512)).
  That is a driver, not BPF.

## BPF ioctls, verified here

**[M]** Bound to `en0` without root (user in `access_bpf`), nothing sent:

| ioctl | Result |
| --- | --- |
| `BIOCSBLEN` 16 MiB (before `BIOCSETIF`) | Accepted; `BIOCGBLEN` reads back 16,777,216 |
| `BIOCIMMEDIATE`, `BIOCSHDRCMPLT`, `BIOCSSEESENT=0` | ok (public SDK `net/bpf.h`) |
| `BIOCSDIRECTION` = `BPF_D_IN` | ok (**private**, xnu `bpf_private.h`) |
| `BIOCSWRITEMAX` 1 MiB | ok (**private**) |
| `BIOCSBATCHWRITE` | ok (**private**): several `bpf_hdr`-prefixed frames per `write(2)` |

**[P]** The private ioctls are not in the public SDK and can change without
notice. The backend must work without them, by probing for them at start.

**[P]** macOS 27 reports local MACs as `02:00:00:00:00:00` without the
`topology-observation` entitlement (Apple DTS,
[forum 841958](https://developer.apple.com/forums/thread/841958)).
**[A]** The reflector does not need its own MAC, since it swaps the addresses
in the received frame. Confirm this on a wire (open question 4).

## Loopback BPF spike (measured)

**Setup.** `feth` pairs need root (`SIOCIFCREATE2: Operation not permitted`),
and this session has none. So the spike runs BPF on `lo0`.

- A C probe sends real UDP datagrams 127.0.0.1:3843 → :3842.
- A C reflector reads them through BPF (filter: UDP dst 3842), swaps addresses
  and ports, and writes them back through BPF.
- A never-read guard socket owns port 3842, so the kernel sends no ICMP
  port-unreachable. Stem's AF_PACKET path uses the same trick.
- RTT = the kernel receive stamp (`SO_TIMESTAMP_MONOTONIC`) minus the user
  send stamp.
- CPU is the reflector's own `getrusage` over the cell.
- Frame sizes are Ethernet-equivalent: UDP payload = frame − 46 B. Rates count
  20 B of preamble and gap per frame.
- Negative control: with no reflector the probe gets 0 replies.

**Caveats.**

- **[M]** Probe and reflector share the same 8 cores.
- **[M]** The probe's single sender tops out near 110–190k pps, so "1 Gbps" at
  64/512 B and "max" are probe-limited.
- **[A]** `lo0` has no NIC, driver or interrupt path. On a wire those add
  latency and change the ceiling.
- **[M]** `lo0` frames carry a 4-byte address-family header, not Ethernet, so
  the Ethernet write path (`BIOCSHDRCMPLT` with a full header) is not
  exercised.
- **[M]** One run per cell. The wake bench showed default-policy results vary
  about 5× between runs, so read the default rows as an order of magnitude.
- **[M]** The probe's sender spins at RT priority on the same cores. Above
  1 Mbps it starves a default-priority reflector. So the default-policy rows
  at 100 Mbps and above are a loopback artifact, not evidence about macOS
  defaults. The 1 Mbps rows are valid.
- **[M]** RTT uses the kernel receive stamp: 0 of 2,000 replies fell back to
  user time in a check run.

**Reflector at RT policy vs default, and a socket-echo reference (RT).**
Config: 16 MiB buffer, immediate on, single writes. Latencies in µs.

| Frame | Rate | Path | tx pps | Loss | p50 | p99 | p99.9 | IPDV | CPU |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 64 | 1 Mbps | **BPF, RT** | 1,488 | 0 | 32.8 | 85.5 | 126.8 | 9.4 | 0.9 % |
| 64 | 1 Mbps | BPF, default | 1,488 | 0 | 51.8 | 6,082 | 10,085 | 289.7 | 1.5 % |
| 64 | 1 Mbps | socket echo, RT | 1,488 | 0 | 54.9 | 110.1 | 164.0 | 8.9 | 1.9 % |
| 64 | 100 Mbps* | **BPF, RT** | 116,007 | 0 | 61.7 | 1,180 | 2,732 | 6.3 | 40.5 % |
| 64 | 100 Mbps* | BPF, default | 149,055 | 0 | 7,327 | 190,055 | 205,979 | 8.5 | 33.9 % |
| 64 | 100 Mbps* | socket echo, RT | 129,122 | 5.35 % | 301,222 | 403,669 | 407,183 | 7.3 | 91.7 % |
| 64 | max | **BPF, RT** | 118,777 | 0 | 54.3 | 1,311 | 2,812 | 6.3 | 44.0 % |
| 64 | max | BPF, default | 192,745 | 31.7 % | 4.6 s | 6.6 s | 6.6 s | 11.8 | 23.3 % |
| 512 | 1 Mbps | **BPF, RT** | 234 | 0 | 61.3 | 114.6 | 204.1 | 13.0 | 0.2 % |
| 512 | 1 Mbps | BPF, default | 234 | 0 | 65.1 | 2,563 | 4,763 | 183.0 | 0.5 % |
| 512 | 100 Mbps | **BPF, RT** | 23,506 | 0 | 11.5 | 38.4 | 109.0 | 3.1 | 10.4 % |
| 512 | 100 Mbps | BPF, default | 23,506 | 0 | 21.8 | 101,471 | 123,138 | 31.5 | 11.7 % |
| 512 | 100 Mbps | socket echo, RT | 23,506 | 0 | 21.4 | 50.5 | 249.0 | 2.8 | 21.3 % |
| 512 | 1 Gbps* | **BPF, RT** | 110,507 | 0 | 79.5 | 1,370 | 2,099 | 6.7 | 42.3 % |
| 512 | 1 Gbps* | BPF, default | 181,902 | 57.6 % | 953,068 | 1.6 s | 1.7 s | 15.0 | 21.0 % |
| 1518 | 1 Mbps | **BPF, RT** | 81 | 0 | 89.2 | 140.2 | 331.4 | 11.3 | 0.2 % |
| 1518 | 1 Mbps | BPF, default | 81 | 0 | 93.3 | 5,562 | 10,388 | 322.0 | 0.3 % |
| 1518 | 100 Mbps | **BPF, RT** | 8,127 | 0 | 13.2 | 37.1 | 71.4 | 3.3 | 4.1 % |
| 1518 | 100 Mbps | BPF, default | 8,127 | 0 | 24.2 | 7,141 | 11,432 | 67.8 | 6.2 % |
| 1518 | 1 Gbps | **BPF, RT** | 81,356 | 0 | 24.9 | 178.4 | 744.1 | 6.3 | 33.1 % |
| 1518 | 1 Gbps | BPF, default | 81,356 | 0 | 38,660 | 196,648 | 220,875 | 16.5 | 24.9 % |
| 1518 | 1 Gbps | socket echo, RT | 81,356 | 0 | 127.2 | 3,672 | 5,728 | 7.8 | 71.4 % |
| 1518 | max | **BPF, RT** | 111,681 | 0 | 81.2 | 1,467 | 2,783 | 7.2 | 44.2 % |

\* The targets were 148,810 pps at 64 B / 100 Mbps and 234,962 pps at
512 B / 1 Gbps. The probe reached the tx pps shown. Raw results for all 36
cells are in the spike folder named below. One socket-echo cell
(1518 B / 100 Mbps) reached only 876 pps of its 8,127 target, cause unknown;
it is left out.

**Reading.** **[M]**

- At RT, BPF reflects with zero loss in every cell. Its p99 at 100 Mbps
  (37–38 µs) is close to the RT socket echo's.
- At default policy the same code has a 2.5–6 ms p99 at 1 Mbps. The
  default rows at higher rates are the probe-starvation artifact noted
  above.
- With the reflector busy, RT throttles the same-host probe: tx was
  ~110–120k pps at RT against ~150–190k at default. That is CPU sharing on
  loopback. **[A]** It will not carry over to a separate prober on a wire.

**Tuning variants (all RT, 512 B; 11 of 16 runs shown, all in `variants.jsonl`).** Latencies in µs.

| Buffer | Immediate | Batch write | Rate | tx pps | Loss | p50 | p99 | p99.9 | IPDV | CPU |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 32 KiB | off | off | 100 Mbps | 23,506 | 0 | 1,474 | 2,695 | 2,706 | 79.5 | 3.2 % |
| 32 KiB | off | **on** | 100 Mbps | 23,506 | 0 | 1,477 | 2,721 | 2,773 | 80.5 | 1.0 % |
| 32 KiB | **on** | off | 100 Mbps | 23,506 | 0 | 12.6 | 24.6 | 56.5 | 2.6 | 11.1 % |
| 32 KiB | **on** | **on** | 100 Mbps | 23,506 | 0 | 12.4 | 20.6 | 42.2 | 2.1 | 11.0 % |
| 16 MiB | off | off | 100 Mbps | 23,506 | 0 | 6,124 | 12,269 | 12,567 | 79.8 | 4.1 % |
| 16 MiB | **on** | off | 100 Mbps | 23,506 | 0 | 12.7 | 26.2 | 57.7 | 2.7 | 11.6 % |
| 32 KiB | off | off | max | 150,641 | 0 | 327 | 1,339 | 2,501 | 8.9 | 25.7 % |
| 32 KiB | off | **on** | max | 162,396 | 0.018 % | 268 | 1,017 | 1,967 | 9.1 | 5.5 % |
| 16 MiB | off | **on** | max | 159,163 | 0 | 7,780 | 14,007 | 14,489 | 9.8 | 7.2 % |
| 32 KiB | **on** | off | max | 109,662 | 0 | 122 | 1,261 | 2,512 | 8.2 | 46.7 % |
| 16 MiB | **on** | **on** | max | 99,579 | 0 | 89.7 | 1,183 | 2,579 | 8.3 | 44.8 % |

**Reading.** **[M]**

- Immediate mode is needed for latency. Without it a read waits for the
  buffer to fill or for the 1 ms read timeout, so latency grows with buffer
  size.
- In immediate mode a read returns about one frame, so batch writes have
  nothing to batch: CPU is the same with and without them. They pay off
  only when reads return many frames, which here meant immediate mode off:
  CPU went from 25.7 % to 5.5 % at max.
- **[A]** Proposed design: immediate mode always, plus a batch write whenever
  a read returns more than one frame. Whether reads on a busy 10GbE NIC
  return several frames is open question 3.

## Scheduling bench (measured)

**[M]** Separately from BPF: a thread blocked in `kevent()` on a pipe, woken
at a fixed rate. Three runs of 20,000 wakes per cell; ranges in µs. "Load" is
8 busy threads.

| Rate | Load | Policy | p50 | p99 | p99.9 | IPDV |
| --- | --- | --- | --- | --- | --- | --- |
| 2 kHz | none | default | 4.2–7.6 | 665–4,619 | 4,216–10,610 | 29–286 |
| 2 kHz | none | QoS user-interactive | 6.5–10.5 | 3,709–5,149 | 7,627–15,306 | 161–318 |
| 2 kHz | none | **Mach time-constraint** | 5.0–7.9 | **20–27** | **38–90** | **2.9–5.6** |
| 2 kHz | 8 busy | default | 4.7–6.4 | 1,986–6,505 | 6,079–22,964 | 45–336 |
| 2 kHz | 8 busy | **Mach time-constraint** | 6.7–7.5 | **21–26** | **42–87** | **2.8–4.6** |
| 20 kHz | none | default | 4.0–4.6 | 760–3,943 | 5,327–13,215 | 22–139 |
| 20 kHz | none | **Mach time-constraint** | 4.8–5.6 | **20–24** | **35–43** | **2.2–4.2** |
| 20 kHz | 8 busy | default | 3.6–4.2 | 1,526–5,297 | 5,665–19,974 | 53–191 |
| 20 kHz | 8 busy | **Mach time-constraint** | 4.5–5.1 | **19–24** | **30–55** | **2.2–4.9** |

Time-constraint policy details:

- **[M]** Parameters: period 500 µs, computation 100 µs, constraint 200 µs.
  A 20 µs computation was refused with `KERN_INVALID_ARGUMENT`.
- **[P]** xnu `thread_policy.c` raises computation to at least half the
  constraint, and RT threads can be demoted by a fail-safe.
- **[A]** A worker that blocks between batches will not trip the fail-safe.
  Open question 5 tests this.

## Published numbers

**None found.** A search for published macOS `/dev/bpf` or libpcap
capture/injection throughput (pps, Gbps, drops, CPU) found no measurement on
any Mac, and none on Apple silicon. It also found no comparison against Linux
AF_PACKET, FreeBSD BPF or netmap. That is absence after searching, not proof
that none exist.

The nearest items, none of them a BPF benchmark:

- [tcpreplay FAQ](https://tcpreplay.appneta.com/faq/): lists BPF as a send
  method on macOS and recommends `--timer=abstime` there. It states no macOS
  throughput or ceiling.
- [Apple macnetworkprog, 2014](https://lists.apple.com/archives/macnetworkprog/2014/Feb/msg00010.html):
  a qualitative note that libpcap's BPF path is slow without batching, on old
  hardware. Search snippet only, so **[A]**.
- [Apple forum 845512 (2026)](https://developer.apple.com/forums/thread/845512):
  an RTL8127 10GbE **DriverKit** driver reaching 9.4 Gbit/s TCP with TSO, and
  saturating one core near 160k pps of ~3 KB TSO packets. It is not BPF and
  names no method.

So the loopback spike above is the only BPF figure we have. The hardware run
will be the first real one.

## Open questions and the hardware test that settles each

All need the Thunderbolt 10GbE adapter on the Mac, on the same L2 as a Linux
prober host (dev-srv-fedora).

| # | Unknown | Tag now | Test |
| --- | --- | --- | --- |
| 1 | BPF reflector pps ceiling and loss on a real NIC, at 64 / 512 / 1518 B | [A] above 160k pps (loopback floor, probe-limited) | A Linux sender at line rate per size (AF_XDP master or pktgen). Count reflected frames, and read BPF drops with `BIOCGSTATS` |
| 2 | Latency the NIC driver adds (interrupt moderation; macOS has no `ethtool`) | [A] | 1 Mbps ITO probe vs ICMP echo to the Mac on the same path; reflector − ICMP is the reflector's cost |
| 3 | Whether `BIOCSBATCHWRITE` cuts per-frame cost on a real driver, or only syscalls | [A] | The max-rate cell with batch write on and off: CPU and loss |
| 4 | macOS 27 MAC privacy: does BPF on a wired NIC see real MACs, and do reflected frames leave with the right source MAC? | [A] | Capture the reflected frames on Linux and check src/dst MACs in MAC and MAC-IP modes |
| 5 | RT fail-safe demotion under sustained high load | [A] | 10 minutes at max rate; watch p99 drift and the thread's policy |
| 6 | Checksum and offload behaviour of BPF-injected frames (TX checksum offload, VLAN stripping) | [A] | The Linux probe validates IP/UDP checksums of reflected frames; repeat with an 802.1Q tag |
| 7 | Does macOS's own stack also answer ITO frames sent to its IP (ICMP port unreachable), and does the guard socket stop it? | [M] on loopback, the guard socket stops it | Capture ICMP on Linux during an ITO run in MAC-IP mode |
| 8 | Behaviour of the in-box Thunderbolt 10GbE driver (Aquantia or Intel chipset) | [A] | Record the adapter's chipset and driver (System Information → Ethernet), then rerun 1–3 |
| 9 | Long-run stability: sleep, App Nap, battery power state | [A] a root LaunchDaemon is not subject to App Nap | A 1-hour run on battery and on AC; latency drift |
| 10 | NetAlly interoperability (ITO PROBEOT reflection, TOS wiggle) | [A] same C reflection code as Linux | A real NetAlly test against the Mac |
| 11 | The Ethernet write path: a BPF write of a full Ethernet frame with `BIOCSHDRCMPLT` | [P] xnu source says yes; not exercised | A `feth` pair (needs root, no NIC) or the 10GbE adapter: reflect, then capture on the peer |

## Evidence files

Spike sources and raw results are outside the repository, in
`side-session-notes/local_ceb86fd9-…/macos-reflector/`:

- `spike.c` and `run.py`;
- `matrix.jsonl` and `variants.jsonl`;
- `wakebench.c`, `bpfprobe.c` and the wake matrices.

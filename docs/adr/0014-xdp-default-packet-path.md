# ADR-0014: XDP as the default packet path, a latency-first wait policy, and a reported fallback

**Status:** Accepted (2026-12-17, owner)

## Context

Two things are true at once, and both are in
[the jitter findings](../audits/REFLECTOR_JITTER_2026-12-17.md).

**1. Jitter.** The owner sees unstable latency and jitter when a NetAlly tests
the reflector at 1 Mbps. Measured cause, ranked:

1. The AF_PACKET worker sleeps in `poll()` between frames. On an idle host,
   every frame then pays a thread wake plus the core's idle-state exit: about
   85 µs of residence and most of the jitter. With C-states held off, the
   sleep itself costs only about 8 µs. So this is the code and the host's
   power settings interacting, not the code alone.
2. Scheduling on shared CPUs gives the millisecond tail.
3. Host C-states set the floor.

A worker that never sleeps reaches the kernel's own echo on a quiet host: AF_XDP
gets p50 8.2 µs and IPDV 2.5 µs. It costs a full core even when idle, and **under
CPU contention spinning is worse than sleeping**: p90 2.1 ms and IPDV 309 µs,
because CFS penalises the spinner. A blocking worker at SCHED_FIFO is the only
measured policy that holds the tail under contention: p99 42 µs, p99.9 118 µs,
IPDV 5.1 µs.

**2. The packet path.** The owner wants XDP to be the default packet path, so
Stem can test at 25G and 100G (CRS504, ConnectX-4 Lx, MS-01, a LinkRunner 100G).
Much of that already exists:

- The C reflector (`src/reflector`) and the test master (`src/dataplane`) try
  AF_XDP first and fall back to AF_PACKET.
- The kernel picks driver or generic XDP, and zero-copy or copy, on its own.
- The deb/rpm postinstall grants CAP_BPF.
- Fuzz targets cover the reflector frame path (ADR-0008, STM-22).

What is missing:

- **The UI cannot say which path is active, or why it fell back.** The reason
  exists only as an 18-line log banner, and on CT307 the banner names the
  wrong cause.
- **Stale knobs remain.** `platform.use_af_xdp` and `platform.use_dpdk` are
  still in the configuration.
- **The path is unknown in containers.** An unprivileged LXC or incus
  container, which is how both lab reflectors run, can never load BPF. The
  kernel checks CAP_BPF in the initial user namespace, so no installer step
  inside the container can change it.
- **Nothing reaches 25G with one flow.** A NetAlly stream is one flow, so RSS
  puts it on one queue and one core. Moving each frame to userspace and back
  is the ceiling there.

## Decision

### 1. One wait policy for every userspace receive path: block, at real-time priority

This is the fix for the reported tail and most of the jitter. It is independent
of the packet path.

- **The worker blocks when its ring is empty:**
  - AF_PACKET in `poll()`, as today;
  - AF_XDP in `poll()` on the XSK descriptor with `XDP_USE_NEED_WAKEUP`.

  The XDP worker stops spinning, which gives back the core it burns today
  even when idle.
- **The worker thread runs SCHED_FIFO at priority 10.** That is high enough to
  preempt every CFS task on its CPU and low enough to stay below kernel RT
  threads. Blocking keeps it well inside the kernel's RT throttle (95%).
  - The service unit grants this with `LimitRTPRIO=10`. No capability is
    needed.
  - Inside an LXC or incus container the host's hard limit is 0, so
    `sched_setscheduler` fails with EPERM. The container needs `rtprio` raised
    host-side, the way CT307 already raises `memlock`. Measured: with that
    limit, container root sets SCHED_FIFO.
  - When it fails, the worker runs SCHED_OTHER and the status reports
    `realtime: false` with the reason.
- **No spinning.** Spinning wins only on an idle host (p50 7 vs 142 µs) and
  loses badly under load. A spinning RT thread is throttled and then stalls
  (p99.9 2.2 ms). On an idle host, the median left over from sleeping is the
  host's idle-state exit. That belongs to the host (below) or is removed by
  in-kernel reflection (section 3).
- **There is no setting.**
- **The policy applies to the reflector and to the test master's receive
  loop.**

**Worker placement.** `get_queue_cpu_affinity` stops asking for `queue_id % nproc`:

- With one worker there is no pin. The scheduler places it within the
  container's cpuset.
- With several workers, each pins to a distinct CPU from `sched_getaffinity`,
  preferring the CPU that services the queue's interrupt. It avoids CPU 0 when
  any other is allowed.
- A failed pin is logged as failed.

**Socket busy-poll.**

- `SO_BUSY_POLL` on AF_PACKET measured no effect on the veth path (p50 146 vs
  149 µs with `net.core.busy_poll` 0 or 50). It stays only where a physical NIC
  shows a NAPI ID on the socket (`SO_INCOMING_NAPI_ID`), and the
  "low latency mode" log line goes.
- On a physical NIC with a NAPI ID, the XSK socket sets `SO_PREFER_BUSY_POLL`,
  `SO_BUSY_POLL` and `SO_BUSY_POLL_BUDGET` (kernel ≥ 5.11). The application's
  own loop then drives NAPI and the interrupt stays off while a test runs.

**Host power is not the product's to change.** Host readiness reports when
the host limits latency. It is a card on the Reflector page, served by the
authenticated `GET /api/v1/host/readiness`, not a setup-wizard step: the
readings disclose host details, and the setup payload is served before
sign-in. It reads, without changing anything:

- the cpufreq governor;
- the deepest enabled C-state's exit latency;
- whether this is an unprivileged container;
- whether the service may take real-time priority (`RLIMIT_RTPRIO`) and lock
  the XDP buffers (`RLIMIT_MEMLOCK`);
- the interrupt coalescing (rx-usecs) of each approved interface.

It shows one sentence, for example: "This host's CPU power saving adds about
50 µs to every reply. For latency tests, set the host to its performance
profile." No command is shown (§29/§36).

### 2. XDP is the default path, chosen by a fixed ladder

On Linux the dataplane tries, in order, and records the first that works.
The attach is the explicit part: native, then generic, stopping when the
interface is busy. Zero-copy versus copy is the kernel's choice on a single
bind with no mode flag, because rebinding a queue after a failed zero-copy
bind fails with EBUSY (stem#1532); the dataplane reads the result back with
`XDP_OPTIONS`.

| Rung | Attach | Socket bind | When it applies |
| --- | --- | --- | --- |
| 1 | Native XDP (`XDP_FLAGS_DRV_MODE`) | `XDP_ZEROCOPY` | The driver has XDP and AF_XDP zero-copy: mlx5 (ConnectX-4 Lx and later), ice, i40e, ixgbe, igc |
| 2 | Native XDP | `XDP_COPY` | The driver has XDP but not zero-copy, or zero-copy setup fails: veth, virtio-net in most hosts |
| 3 | Generic XDP (`XDP_FLAGS_SKB_MODE`) | `XDP_COPY` | The driver has no XDP: USB Ethernet, tg3, many laptop NICs |
| 4 | AF_PACKET, TPACKET_V2 | — | XDP is unavailable (reasons below) |

The attach mode is explicit, not left to the kernel's default, so the rung
reached is a fact the dataplane reports. The macOS and Windows builds are
CGO_ENABLED=0 and have no reflector dataplane today (stem#1650): they, and
every other pure-Go build, report `not_built`. Their packet paths are
ADR-0015 (macOS, BPF) and ADR-0016 (Windows).

**Zero-copy vs copy.**

- Zero-copy needs a native-mode driver with AF_XDP ZC support, and owns a
  queue: the UMEM is DMA-mapped to that queue.
- Copy mode works on every XDP-capable driver and costs one memcpy per frame.
  At a single flow below about 10 Gbps that copy is not the limit; the wait
  policy and the per-frame round trip are.

**UMEM and sockets.**

- One XSK socket and one UMEM per receive queue, with no shared UMEM between
  queues.
- Frames are 4 KiB. Each UMEM holds 4,096 frames (16 MiB per queue). The fill
  ring and the completion ring hold 2,048 entries each, matching today's
  `NUM_FRAMES / 2`.
- Workers = the interface's combined queue count, capped at the CPUs allowed.
- The container `memlock` limit (CT307 has 64 MiB) is checked before setup. A
  shortfall is a reported reason, not a crash.

### 3. The reflector answers in the kernel when it can (`XDP_TX`)

For the reflector, the XDP program itself does the work and answers `XDP_TX`:

- recognise a frame Stem reflects (NetAlly PROBEOT / DATA:OT / LATENCY at
  payload offset 5, Stem signatures at offset 0, on the configured port);
- swap MAC/IP (and ports, by mode);
- apply the NetAlly TOS wiggle, with an incremental IP checksum update;
- answer `XDP_TX`.

A frame the program cannot handle goes to the stack, which is the
program's job today: everything that isn't the reflector's.

- No userspace hop per frame, so there are no wakeups, no spinning core, and
  no copy.
- On veth, check whether native `XDP_TX` needs NAPI on the peer (GRO or an XDP
  program there) before trusting the veth benchmark for this path.
- Reflection runs in the NAPI poll that received the frame.
- This is the path that can reach 25G on one flow (section 6).
- The BPF verifier proves the parser's memory safety on attacker-controlled
  frames before it can load.
- Counters (received, reflected, per-signature, drops) are per-CPU array maps.
  The Go dataplane reads them once a second, as it reads worker stats today.

AF_XDP stays as the general mechanism for:

- the test master, which must see every reply in userspace to time it;
- reflector modes the program doesn't cover.

This is a refinement of "AF_XDP is the default" that needs the owner's
agreement. It needs the same capabilities, attach and fallback ladder, and adds
no permission.

**Language.** The program is BPF C, compiled with clang at build time and
embedded as a skeleton (`bpftool gen skeleton`), so nothing is read from disk
at run time. The existing hand-assembled redirect program
(`stem_xsk_prog.h`) moves to the same source.

**No Rust.**

- The kernel half must be BPF C, or Aya.
- The userspace half is the existing C, under ADR-0008's ASan and fuzz gate.
- Rust would add a second toolchain to the cgo build and buys no throughput
  here: the per-frame cost is the kernel boundary, not the language.

### Amendment 2026-12-19 — in-kernel reflection as built (D-STEM-103 item 3)

Where the build differs from section 3 above, this is what shipped:

- **Embedding.** The object is built by `make bpf` (clang `-target bpf`) and
  embedded with `.incbin`, then opened with `bpf_object__open_mem`. There is
  no bpftool skeleton: bpftool is not on the CI images or the dev hosts, and
  the loader needs only one program and two maps by name. The build gains
  clang, not bpftool.
- **The redirect program stays.** `stem_xsk_prog.h`'s hand-assembled
  redirect is still what AF_XDP loads; it shares only the attach ladder
  (`stem_xdp_link_attach`). In-kernel reflection is tried first and applies
  when the reflector runs neither `--latency` nor a forced packet path. Any
  load or attach failure falls through to AF_XDP, then AF_PACKET, as before.
- **What it answers.** It mirrors the worker's live path, `is_ito_packet`:
  IPv4 without options, UDP on the configured port, not a later fragment,
  to the interface's own address, then the OUI filter, the signature filter and the
  reflect mode. One VLAN tag (802.1Q or 802.1ad) stays in place on every path
  (2026-12-24, D-STEM-176). IPv6 frames go to the stack, as the AF_XDP filter
  already sends them, because the worker does not answer them either.
  A frame to another host goes to the stack too. Any other frame on the port that
  fails those checks is dropped, which is what the AF_XDP path does to it today.
- **Checksums** are recomputed in full, as `packet.c` does, not updated
  incrementally. A UDP checksum span longer than the program can sum
  (4,351 bytes) is dropped and counted, never sent with a wrong checksum.
- **Counters** are one per-CPU array entry per counter (received, reflected,
  bytes each way, dropped, one per signature). The verifier refuses a
  per-path offset into one struct value without `CAP_PERFMON`, which the
  service is not granted.
- **Kernel.** The program reads the frame length with `bpf_xdp_get_buff_len`,
  so it needs 5.18; it is verified on 7.3 and on the CI runner's kernel. An
  older kernel fails the load, and the reflector uses AF_XDP.
- **MTU.** The in-kernel rung applies AF_XDP's MTU check (D-STEM-106,
  `xdp_check_mtu`) before it loads: a link whose largest frame outgrows one
  XDP frame takes AF_PACKET and reports `jumbo_mtu`. The program declares no
  multi-buffer support, and that bound also keeps every frame inside its
  checksum span.
- **veth.** Native `XDP_TX` on veth drops every reply unless the peer has
  NAPI (GRO or its own XDP program): 0 of 200 replies with a bare peer, 200
  of 200 with peer GRO on. The reflector therefore attaches generic on veth.
  The lab numbers in the PR are native with peer GRO on, because generic
  `XDP_TX` reuses the received skb's timestamp and reports a false RTT.
- **Tests.** `make c-test-xdp` runs `BPF_PROG_TEST_RUN` tables and a seeded
  differential sweep against the userspace worker; `make c-fuzz-xdp` fuzzes
  the same comparison. CI runs both in the Dataplane Safety job as an
  ordinary user holding only `CAP_BPF` and `CAP_NET_ADMIN`.

### 4. The dataplane reports its path and its fallback reason

The C dataplane fills a status struct. The Go layer adds it to the reflector
statistics (`GET /api/v1/reflector/stats`) and to each test run record:

```json
"packetPath": {
  "path": "xdp" | "af_packet" | "bpf" | "npcap" | "none",
  "xdpAttach": "native" | "generic" | null,
  "zeroCopy": true | false,
  "inKernelReflect": true | false,
  "queues": 4,
  "realtime": true,
  "fallbackReason": null | "<code>",
  "detail": "<one sentence>"
}
```

Fallback reason codes (closed set):

| Code | When | `detail` shown |
| --- | --- | --- |
| `unprivileged_container` | EPERM on BPF load, with CAP_BPF held but in a non-initial user namespace (`/proc/self/uid_map` is not the identity map) | "Stem runs in an unprivileged container, which cannot use XDP. Run it in a VM or on the host for full speed." |
| `missing_capability` | EPERM in the initial namespace | "The service is missing CAP_BPF. Reinstall Stem to restore it." |
| `kernel_too_old` | Kernel < 5.9 (BPF-link XDP attach) | "This kernel is older than 5.9 and has no XDP sockets Stem can use." |
| `driver_rejected` | The attach or the bind failed with EOPNOTSUPP | "The network driver refused XDP (errno text)." |
| `setup_failed` | Any other step or errno, EINVAL included: the kernel answers it for a wrong setup and for an interface that is gone, too; added 2026-12-25, D-STEM-205 | "XDP could not be set up (errno text), so Stem uses the slower AF_PACKET." |
| `interface_busy` | Another XDP program is attached (EBUSY/EEXIST) | "Another program already uses XDP on this interface." |
| `memlock_limit` | UMEM allocation hits RLIMIT_MEMLOCK | "The memory-lock limit is too low for the receive buffers." |
| `not_built` | Portable (pure Go) build | "This edition has no XDP packet path." |
| `jumbo_mtu` | The interface MTU, plus a MAC header with two VLAN tags, exceeds what one UMEM frame holds (one page less `XDP_PACKET_HEADROOM`, 3840 bytes on 4 KiB pages); added 2026-12-19, D-STEM-106; the test master since D-STEM-108 | "The interface MTU is larger than an XDP frame holds, so Stem uses AF_PACKET to keep jumbo frames." |
| `library_missing` | `libxdp.so.1` cannot be loaded; Stem looks it up when it opens an AF_XDP socket and does not link it, so the program starts without it; added 2026-12-23, D-STEM-169 | "The library libxdp is not installed, so Stem uses the slower AF_PACKET. Install the libxdp package (libxdp1 on Debian and Ubuntu)." |
| `vlan_stripping` | The card takes VLAN tags out of received frames, and turning that off failed or cost the link, it takes 802.1ad tags out, what the card does cannot be read, or the interface is virtual; added 2026-12-24, D-STEM-176 | "Stem cannot make sure that the interface leaves VLAN tags in received frames, so it uses AF_PACKET to keep the tags." |
| `vlan_file_unreadable` | The file `vlan-stripping.json` (below) is damaged, a later version of Stem wrote it, or Stem's account may not use it; added 2026-12-26, D-STEM-214 | "Stem cannot use the file in which it notes the network cards that it changed (vlan-stripping.json), so it changes none and uses AF_PACKET to keep the VLAN tags. The deployment guide says what to do." |

**Amendment 2026-12-24 (D-STEM-176).** An XDP program sees only the frame's
bytes, and most cards take the VLAN tag out of them and say it beside the
frame, so an XDP reflector would answer a tagged frame untagged without knowing.
While XDP answers, Stem therefore turns that off (`rx-vlan-offload`), on the
reflector's interface only and only when it was on, and turns it on again when
the reflector stops. The change is written to `vlan-stripping.json` in the data
directory first, so the next start restores it after a crash. Some cards restart
their link over the change, at the start and at the stop; Stem waits until it is
up and steady, for 10 s at most, and a stop ends the wait. If the card refuses,
its link stays down or the driver's answer is an error, the reflector uses
AF_PACKET, where the kernel gives the tag either way.

802.1ad tags have a setting of their own (`rx-vlan-stag-hw-parse`), which few
cards have. Stem does not change it: where it is on, the reflector uses AF_PACKET
too, with the same reason.

On an interface without a card, such as a bridge or a container's, the kernel
leaves the tag beside the frame whatever the settings say. A program attached in
generic mode answers there by changing the kernel's own packet, which keeps the tag.
On any other XDP path the answer would lose it, so Stem uses AF_PACKET.

Many cards also drop the frames of a VLAN that has no interface on the computer
(`rx-vlan-filter`), before any path sees them. While it runs, the reflector
therefore holds its port in promiscuous mode, with a packet socket: the kernel
ends that when the socket closes, even after a crash. The port then receives
frames to other hosts as well, so the reflector always compares the destination
address, which was an option that the product left off. A frame to another host is
neither answered nor counted, and goes on to the stack, which a port that belongs
to a bridge needs.

Two sentences beside the packet path say why a running reflector may answer
nothing: `notPromiscuous`, when the system refused that mode, and `otherAddress`,
the address that frames for the reflector's port go to while it has answered none
of its own. The socket that holds the mode looks for such a frame once a second.

**Amendment 2026-12-19 (D-STEM-106).** The kernel refuses a UMEM chunk
larger than a page (measured on Fedora 7.3: 8192 and 16384 both `EINVAL`,
aligned and unaligned, without huge pages), so single-buffer AF_XDP cannot
receive a jumbo frame: it was dropped before the socket and the reflector
answered nothing at MTU 9000. On such a link the ladder now stops before the
program load with `jumbo_mtu` and runs AF_PACKET, whose ring frames are sized
from the MTU read at each start. Multi-buffer AF_XDP (`XDP_USE_SG`, a
frags-aware program, kernel 6.6+) would keep XDP there; it is not built.

**Amendment 2026-12-20 (D-STEM-108).** The test master had the same limit,
and worse: a 9000-byte frame was copied into a 4096-byte UMEM frame, so a
jumbo trial over XDP counted frames sent that never left. Its XDP init now
applies the same MTU check after the privilege precheck and falls back to
AF_PACKET with `jumbo_mtu`; AF_PACKET's 64 KiB receive buffer already held a
jumbo frame. A frame longer than a UMEM frame that still reaches XDP (a frame
size above the MTU) is counted as a send error, as AF_PACKET's `sendto`
refuses it.

**Amendment 2026-12-25 (D-STEM-208).** Some cards restart their link when a
program is attached or detached, so a test master that did both for every test
restarted it for every test. The program now stays attached from the first test
of a run or a campaign to its end; each test opens its own sockets, and while
there are none every frame goes on to the stack. Before each test Stem checks
that its program is still the one on the port and made for the same port, queues
and UDP port, and otherwise attaches it again. It comes off for
`rfc6349_throughput`, which uses the kernel's TCP, for a test that gives up XDP
to keep VLAN tags, and when the interface is no longer approved. A test that was
given up may still have its sockets open when its campaign ends, so the run and
each test hold a reference, and the last one takes the program off. The BPF link
belongs to the process, so it also ends with it.

The kernel frees a closed socket's queue a little later; a test waits for the
queues of the test before it, for 1 s at most, and not when no test of the run
has used them. If they are still busy, somebody else has them: the test runs
over AF_PACKET, and the program stays, because taking it off would have some
cards restart their link for every test again.

Before every test of a run or campaign but the first, Stem waits for a port
without a link, for 10 s at most and whoever took it down: somebody may be
moving a cable. Within a test it still waits only for a restart that it caused.

**Amendment 2026-12-25 (D-STEM-210).** Root can take the program off the port
while a test runs. The replies then go to the operating system, and what is
missing is not the device's loss. After each test Stem checks that its program is
still attached; if not, the test counts as not measured, because of this computer.
The next test attaches the program again. A port that disappears takes the
program with it, so Stem looks for the port first, on either packet path.

**Amendment 2026-12-25 (D-STEM-211).** A port without a link loses frames that
AF_PACKET counts as sent, and XDP counts them once they are in its ring. The kernel
counts how often a port lost or got its link, so a test compares that count with the
one it began with: before each trial, after 100 ms in which nothing went out, and at
its end. It takes the first count when the packet path is open and the link is back,
so a restart that Stem caused is not in it. A changed count means not measured, and
the log names the port or card, of 32 at most. The stream of the reset test is
excepted.

The Reflector page and Settings > Interfaces show `path`, the attach mode and
`detail`, at the size of the existing XDP-support line. The fallback is
otherwise a single INFO log line with the code. The banner and the
`use_af_xdp` / `use_dpdk` keys are deleted: pre-v1, the path is automatic
and not configurable.

### 5. Permissions and interface approval

- **Installer (§36, FR-F3 / FR-STEM).** No new capability:
  - CAP_BPF, CAP_NET_ADMIN and CAP_NET_RAW in the unit, unconditionally in XDP
    builds, as FR-STEM already states;
  - `LimitMEMLOCK` raised in the unit to cover 16 MiB per queue, and
    `LimitRTPRIO=10` for the wait policy (section 1).
  - In a container, the host must raise `memlock` and `rtprio` (on Proxmox,
    `lxc.prlimit.*`). That is the host's step: Host readiness names it and
    the product cannot do it.
  The clang-built program stays within what CAP_BPF allows without
  CAP_PERFMON. CI loads it as a non-root user with only those capabilities.
- **Containers.** The installer cannot grant XDP inside an unprivileged
  container. The Host readiness step reports it as `unprivileged_container`
  with the sentence above. Kernel 6.9 BPF tokens could let a host delegate BPF
  to a container; Proxmox and incus don't set that up, so it is out of scope.
- **Interface approval (roots `pkg/ifpolicy`, D-STEM-95).**
  - XDP attaches only to an approved interface.
  - The approval prompt names the effect: "Stem will attach a packet filter to
    this interface; test frames on UDP `<port>` are answered by Stem and not
    passed to the host."
  - Revoking an approval closes the BPF link, which detaches the program at
    once.
  - The program never redirects or answers anything but the reflector's port
    and signatures (the stem#1767 rule).
  - A management interface is never attached unless approved.

### 6. Reaching 25G and 100G: what is and isn't possible

- **The lab reflector must leave the container.** A veth and bridge path tops
  out in the low Gbps and has no zero-copy. For 25G, Stem runs in a Proxmox VM
  on an MS-01 with the ConnectX-4 Lx passed through (or an SR-IOV VF), or on
  the host. That is a lab topology change, in msn-lab, not here.
- **One flow is one core.** The LinkRunner's stream hashes to one RX queue.
  At 25G that core must reflect:

  | Frame size | Rate at 25G |
  | --- | --- |
  | 1,518 B | 2.03 Mpps |
  | 512 B | 5.87 Mpps |
  | 64 B | 37.2 Mpps |

  In-kernel `XDP_TX` in native mlx5 mode is the only design that plausibly
  clears the 512-byte rate on one core. 64-byte line rate on one flow is not
  reachable on any single core, and is not a target.
- **100G needs a 100G NIC.** ConnectX-4 Lx ports are 10/25G (50G on the
  single-port part). A LinkRunner 100G (QSFP28 SR4) through the CRS504 can
  only meet a 25G Stem port at 25G. 100G needs a ConnectX-5/6 100G card, and
  the MS-01's slot width must be checked before buying one. 100G at 1,518 B is
  8.1 Mpps on one flow, which is at or past one core's `XDP_TX` budget.
  Promise 25G first.
- **Targets:**
  - Reflector, native `XDP_TX` on ConnectX-4 Lx, one flow: 25G line rate at
    ≥ 512 B with < 0.001% loss, added latency p99 < 10 µs.
  - Test master (AF_XDP zero-copy): 25G at ≥ 1,024 B.

  **Kill criteria.** The 25G line-rate promise is dropped if the measured
  results miss the targets above on the MS-01 within two weeks of the gear
  arriving. Stem then documents the rates it does reach.

### 7. Test master timestamps (scheduled, not in the first change)

The RFC 2544 / Y.1564 master stamps TX at pacing time and RX on return, both
with userspace `CLOCK_MONOTONIC`. That doesn't affect a NetAlly testing the
reflector, but it adds the master's own wake jitter to its latency results.
After items 1–4:

- RX hardware timestamps through XDP RX metadata (`bpf_xdp_metadata_rx_timestamp`,
  kernel ≥ 6.3, mlx5 and ice);
- TX timestamps through AF_XDP TX metadata (≥ 6.8);
- `SO_TIMESTAMPING` on the AF_PACKET path, for transmit and receive together: a
  receive stamp from the NIC's clock cannot be compared with a send time from
  `CLOCK_MONOTONIC` (D-STEM-131);
- userspace clock last.

## Tests

- **Go, table-driven.**
  - The errno-plus-context → fallback-reason mapping, using a fake dataplane
    status.
  - The status JSON contract.
  - The Reflector page's rendering of each reason: Vitest, plus a Playwright
    case per path using `getByTestId`.
- **C.**
  - The wait policy (block on an empty ring, wake on a frame, SCHED_FIFO
    applied or `realtime: false` with its reason) against `fake_platform.h`.
  - The ladder's rung selection, with injected attach and bind errors.
  - Worker CPU selection from a given affinity mask.
  - `TP_STATUS_CSUMNOTREADY` checksum completion.
  - All under ADR-0008's ASan job.
- **BPF program.**
  - `BPF_PROG_TEST_RUN` table tests: each signature, short frames, IP options,
    fragments, a VLAN tag, IPv6, wrong port. Each asserts the
    verdict and the output bytes.
  - A differential libFuzzer target feeding the same frame to the C
    `is_ito_packet` + `reflect_*` and to the program, requiring identical
    verdicts and bytes. It runs in the CI job that already has CAP_BPF.
- **Lab benchmark matrix** (owner 2026-12-17: "a mix bag" of rates and frame
  sizes). It runs before and after every change in this ADR. Each PR carries
  the full table and flags every cell that gets worse.
  - **Rates:** 64 kbps, 1, 10, 100 and 500 Mbps, 1 Gbps, and line rate where the
    link allows it. Measured links: site 1's pvm01 `nic0` is 1 Gbps; site 2's
    pvm02 `enp11s0` is 10 Gbps; both have MTU 1500. On the veth-only paths, the
    CPU is the ceiling, not a link.
  - **Frame sizes:** the RFC 2544 set (64, 128, 256, 512, 1024, 1280, 1518), an
    IMIX mix, and 9000-byte jumbo frames. Jumbo needs MTU 9000 on the path: the
    host bridges and veths are a lab change (msn-lab), and the cell is
    reported as not run until it is made.
  - **Each cell reports:** throughput, frame loss, latency (p50, p99, p99.9)
    and jitter (IPDV). Latency comes from kernel TX and RX timestamps, with
    kernel ICMP on the same path as the reference.
  - **Paths:** AF_PACKET (the fallback) and AF_XDP (and `XDP_TX` once it
    exists).
  - **Hosts:** both sites, before and after. dev-srv-fedora covers both paths
    on one host, quiet and under CPU load. The MS-01 with the ConnectX-4 Lx and
    the LinkRunner joins at 25G when the gear is racked.
  - **Driver:** `scripts/bench-matrix.sh` drives the matrix, writes CSV and the
    Markdown table, and diffs it against a previous run. The Python prober from
    the findings covers rates up to about 50 Mbps. Higher rates, and small
    frames at high rates, use Stem's own test master (RFC 2544 throughput and
    latency) as the load. A Python sender cannot reach them.
  - **Field check:** one NetAlly run before and one after on CT307.
  - **Stem to Stem** (owner 2026-12-17). A Stem Pro test master runs RFC 2544,
    Y.1564 and Y.1731 against the Stem reflector at the same rates and frame
    sizes.
    - **Pairs:** same site, and site 1 to site 2 across the WireGuard tunnel.
      The cross-site pair is reported separately because it includes the WAN.
    - **Paths:** each end on AF_XDP and on AF_PACKET (four combinations).
    - **Generator as error source.** The master's own pacing, timestamps and
      sleeps add jitter. Two runs separate the master's share from the
      reflector's:
      - the master's reported latency against the kernel-stamped prober on the
        same path;
      - a master loopback with no reflector.
      Section 1's wait policy applies to the master's receive loop in PR 1.
      Its timestamping (section 7) is fixed in its own change.
    - **Agreement with NetAlly.** On the same path, Stem's master results
      should match a NetAlly's to within the master's measured share. Any
      difference larger than that is flagged.
    - **Prerequisite:** a same-site pair over one Proxmox bridge needs PR 1's
      `CSUMNOTREADY` fix. Without it, every reply is dropped as a bad checksum.

## Delivery (each a reviewed PR; none starts before owner approval)

1. **Jitter fix.** The blocking SCHED_FIFO wait policy, `LimitRTPRIO` in the
   unit, worker placement, the busy-poll changes,
   truthful logs, `CSUMNOTREADY`, banner removal, and before/after numbers on
   CT307 and site 2. Both `src/reflector` and `src/dataplane`.
2. **Reported path.** The explicit ladder, the status struct, the API field,
   Reflector page and Settings > Interfaces, Host readiness items, knob
   removal, and the tutorial's CLI step replaced.
3. **In-kernel reflection.** The BPF C program with `XDP_TX`, embedded
   object, map counters, test-run tables and differential fuzz.
4. **25G.** The MS-01 benchmark and the throughput targets. Then
   test-master hardware timestamps (section 7) as its own row.

## Consequences

- The millisecond tail goes wherever real-time priority is granted. That is
  every VM and bare-metal install, and a container whose host raises `rtprio`.
  The low-rate median on an idle host stays the host's idle-state exit, until
  the host's power profile changes or in-kernel reflection applies. Host
  readiness explains both.
- The reflector costs no CPU when idle, including on XDP, which costs a core
  today.
- Operators see why Stem is slower than it could be, in a sentence, in the UI.
- Containers keep working on AF_PACKET with the same latency fix. Line rate
  needs a VM or the host, and the UI says so.
- The build gains clang for the native Linux target only.
  Portable builds are unchanged.

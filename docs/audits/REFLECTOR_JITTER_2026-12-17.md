# Reflector latency and jitter at low rates: findings (2026-12-17)

**Report:** owner, 2026-12-17. A NetAlly EtherScope nXG or LinkRunner running a
1 Mbps test against the Stem reflector shows good throughput, but latency and
jitter that are "all over the place".

**Result:** reproduced at both lab sites on Stem 0.47.0. There are three causes,
and they add up:

1. **Code, the main one.** The AF_PACKET reflector sleeps in `poll()` between
   frames. At 1 Mbps each frame wakes an idle thread on an idle core. That wake
   costs about 85 µs of reflector residence at site 1 and causes most of the
   jitter.
2. **Host scheduling.** The reflector thread is an ordinary SCHED_OTHER thread
   sharing two vCPUs. Waiting behind other runnable work produces the
   millisecond tail: 1.5–3.3 ms at site 1 and up to 15–60 ms at site 2.
3. **Host power management.** pvm01 runs the `powersave` governor with C-states
   down to C10 (890 µs exit latency). That costs about 45 µs even on the
   kernel's own ICMP reply, and more for the reflector.

AF_XDP fixes cause 1 only because its worker never sleeps: it spins a core at
100%. The lab reflectors cannot use AF_XDP at all: an unprivileged container
cannot load BPF. So the fix for this report is a wait policy that applies to
both packet paths. A packet-path change alone does not fix it. The design is
in [ADR-0014](../adr/0014-xdp-default-packet-path.md).

## Method

- **Prober.** Python with `SO_TIMESTAMPING` software TX and RX stamps.
  RTT = kernel RX stamp − kernel TX stamp, so the prober's own scheduling is
  excluded.
- **Traffic.**
  - 512-byte UDP payload carrying the NetAlly `PROBEOT` signature, sent to
    UDP 3842 (the NetAlly reflection keeps the ports).
  - 244 pps ≈ 1 Mbps, 2,440 pps ≈ 10 Mbps, 12,000 pps ≈ 50 Mbps.
- **Reference.** Kernel ICMP echo on the same path. The kernel answers in
  softirq with no userspace wake, so **reflector − ICMP** is the reflector's
  own cost.
- **Jitter.** Reported as IPDV: mean |ΔRTT| between consecutive replies.
- **Paths measured.**
  - Site 1: iperf3-srv CT306 → stem-reflector CT307 on pvm01 (veth, vmbr0).
  - Site 2: the same pair in incus on pvm02.
  - Same host: an AF_XDP vs AF_PACKET comparison in dev-srv-fedora (VM 103 on
    pvm01), using a standalone reflector built from main `dc38afc4` on a veth
    pair between two netns.
- **Experiments, one at a time, each reverted afterwards:**
  - hold C-states off (`/dev/cpu_dma_latency` = 0 on the host);
  - make the reflector worker SCHED_FIFO 50 from the host;
  - unpin the worker;
  - set `net.core.busy_poll` = 50;
  - drop CAP_BPF so the same binary falls back to AF_PACKET.
- **Raw data:** every run, with min / p50 / p90 / p99 / p99.9 / max, is in the
  session notes (`stem-reflector-jitter-raw-2026-12-17.md`).

**Not measured.** A physical NIC on the path; the NetAlly traverses one. NIC
interrupt moderation adds to the host share:

- pvm01 `nic0` (tg3): `rx-usecs` 20, `rx-frames` 5.
- pvm02 `enp11s0` (Aquantia, atlantic): `rx-usecs` 112, up to 112 µs per frame
  at low rates.

## Results (µs)

### Site 1 (pvm01, CT307, AF_PACKET), 1 Mbps

| Configuration | Reflector p50 | p99 | p99.9 | max | IPDV | ICMP p50 / IPDV |
| --- | --- | --- | --- | --- | --- | --- |
| As deployed | 146 | 278–295 | 1,464–1,550 | 2,368–2,958 | 38–40 | 60 / 10 |
| C-states held off | 22 | 70–73 | 614–710 | 1,795–2,637 | 9–10 | 14 / 2.3 |
| Worker SCHED_FIFO | 122 | 185 | 214 | 466 | 21 | — |
| C-states off + SCHED_FIFO | 22 | 47 | 61 | 62 | 4.3 | — |
| `net.core.busy_poll` 50 | 149 | 315 | 2,522 | 2,821 | 46 | — |

Rate sweep, as deployed, reflector p50 vs ICMP p50:

| Rate | Reflector p50 | ICMP p50 | p99.9 |
| --- | --- | --- | --- |
| 1 Mbps | 146 | 60 | 1,550 |
| 10 Mbps | 127 | 39 | 1,794 |
| 50 Mbps | 30 | 15 | 1,314 |

Latency falls as the rate rises: the busier the worker, the less often it
sleeps. That is the signature of a wake cost, not a throughput limit.

### Site 2 (pvm02, incus, AF_PACKET), 10 Mbps

| Configuration | p50 | p99 | p99.9 | max | IPDV |
| --- | --- | --- | --- | --- | --- |
| As deployed, 4 runs | 34–38 | 604–4,989 | 3,141–48,007 | 5,752–59,722 | 30–66 |
| Worker SCHED_FIFO | 16 | 79 | 102 | 744 | 8.4 |

pvm02 runs the `performance` governor, so its median is lower. Its tail is far
worse: the worker shares a busy laptop's CPUs. At 1 Mbps the ICMP reference is
p50 18 / IPDV 7.5, against the reflector's 49 / 58.5.

### Same host: AF_XDP vs AF_PACKET (dev-srv-fedora VM, same binary)

| Path | Rate | p50 | p99 | p99.9 | IPDV | Idle CPU |
| --- | --- | --- | --- | --- | --- | --- |
| AF_XDP (copy mode, XDP in driver mode on veth) | 1 Mbps | 8.2 | 22.5 | 39.4 | 2.5 | **100% of a core** |
| AF_XDP | 10 Mbps | 6.0 | 8.8 | 20.9 | 0.8 | 100% |
| AF_PACKET (CAP_BPF dropped) | 1 Mbps | 165 | 319 | 409 | 64.9 | 0% |
| AF_PACKET | 10 Mbps | 53 | 119 | 885 | 21.5 | 0% |
| Kernel ICMP | 1 Mbps | 8.6 | 27.6 | 70.1 | 2.0 | — |

The AF_XDP worker reaches the kernel's own figures because
`xdp_platform_recv_batch` returns 0 on an empty ring and the worker loops
straight back. It never sleeps.

## Verdict per suspect

| Suspect | Verdict | Evidence |
| --- | --- | --- |
| Reflector design: sleeps between frames | **Confirmed, main cause.** | Reflector − ICMP residence is ≈ 85 µs at 1 Mbps and shrinks with rate. A non-sleeping worker on the same host matches the kernel (8.2 vs 8.6 µs). |
| Host scheduling | **Confirmed: the tail.** | SCHED_FIFO alone cuts p99.9 at site 1 from 1,550 to 214 µs, and at site 2 from 15,000 to 102 µs. No CPU quota throttling: `nr_throttled` is 0 at both sites. |
| CPU frequency and C-states | **Confirmed: the median, at site 1.** | Holding C-states off drops reflector p50 146 → 22 µs and ICMP 60 → 14 µs. This is the host's setting, not the product's. |
| `SO_BUSY_POLL` | **Ruled out as help: it does nothing.** | With `net.core.busy_poll` 0 or 50, p50 is 146 vs 149 µs. Socket busy-poll needs a NAPI ID, which veth and this path don't provide, so the "low latency mode" log line is false. |
| CPU pinning | **Defect, not shown to be the cause.** | `get_queue_cpu_affinity` is `queue_id % nproc`, so worker 0 always asks for CPU 0, and the result is not checked. Site 1 (cpuset 1,5): the pin fails silently. Site 2: it lands on CPU 0. Unpinning didn't move the site 2 tail (p99.9 7.9–15.1 ms vs 3.1–13.5 ms). |
| Userspace timestamps | **Ruled out for this report.** | The reflector's own RX/TX stamps feed only its local statistics. The NetAlly measures RTT itself. They matter for Stem _as test master_ (RFC 2544 latency uses `CLOCK_MONOTONIC` at both ends), which ADR-0014 schedules separately. |
| D-STEM-96 ENETDOWN spin | **Ruled out.** | Fixed in 0.43.6. CT307 runs 0.47.0 at 0.1% CPU. |
| TPACKET_V3 block timer (#1681) | **Ruled out.** | V2 rings since v0.27.0 (#1718). |

## Other defects found

- **Checksum on a same-host sender.**
  - Over veth, a local sender's frame carries a partial UDP checksum
    (`CHECKSUM_PARTIAL`, flagged `TP_STATUS_CSUMNOTREADY` in the ring). The
    reflector re-sends those bytes unchanged, so the receiver drops every reply
    as a bad checksum.
  - This affects any test master on the same Proxmox bridge (a Stem master in
    another CT, a prober), not a NetAlly on the wire.
  - Reproduced: 0 of 3,000 replies until the prober's TX offload was turned off.
- **AF_PACKET fallback logging is wrong and loud:**
  - an 18-line banner;
  - "~50–100 Mbps max" (the header comment says 100–200);
  - "NIC driver doesn't support XDP", when the real cause on CT307 is the user
    namespace;
  - the `SO_BUSY_POLL` claim above.
  None of it reaches the UI.
- **Stale configuration knobs:** `platform.use_dpdk` (DPDK was removed in
  stem#963) and `platform.use_af_xdp` are still in `/etc/stem/config.yaml`.
- **The help tutorial still shows a CLI step,** `sudo stem reflect -i eth0 --mode af_xdp`,
  against §29/§36.

## What the owner's numbers would look like

On the lab's own path, the code fix should take 1 Mbps reflector RTT at site 1
from about p50 146 / IPDV 40 µs to the host's floor. The floor is the ICMP line:
about 60 / 10 µs with today's power settings, and 14 / 2 µs with C-states
limited.

A NetAlly adds its own NIC, the physical NIC's interrupt moderation, and the
switch. The pvm02 uplink's 112 µs `rx-usecs` alone can add that much per frame
at low rate. The same ladder applies there, but not the absolute figures.
Confirm with one NetAlly run before and one after the fix.

# Reflector latency and jitter at low rates: findings (2026-12-17)

**Report:** owner, 2026-12-17. A NetAlly EtherScope nXG or LinkRunner running a
1 Mbps test against the Stem reflector shows good throughput, but latency and
jitter that are "all over the place".

**Result:** reproduced at both lab sites on Stem 0.47.0. There are three causes,
and they add up:

1. **The reflector sleeps, on a host whose cores sleep deeply. This is the
   main cause.**
   - The AF_PACKET reflector sleeps in `poll()` between frames. At 1 Mbps each
     frame wakes an idle thread on an idle core: about 85 µs of reflector
     residence at site 1, and most of the jitter.
   - With C-states held off, the same sleep costs about 8 µs. So this is code
     and host power interacting.
2. **Scheduling on shared CPUs: the millisecond tail.**
   - The reflector thread is an ordinary SCHED_OTHER thread on two shared
     vCPUs. Waiting behind other runnable work gives 1.5–3.3 ms at site 1,
     and 3–60 ms at site 2.
   - Real-time priority removes it.
3. **Host power management: the floor.**
   - pvm01 runs the `powersave` governor with C-states down to C10 (890 µs
     exit latency).
   - That costs about 45 µs even on the kernel's own ICMP reply.

**Spinning is not the fix.**

- A worker that never sleeps (today's AF_XDP worker, or AF_PACKET patched to
  spin) matches the kernel on a quiet host: p50 7–8 µs.
- It costs a full core even when idle.
- Under CPU contention it is worse than sleeping: p90 2.1 ms, IPDV 309 µs.

The measured fix is a blocking worker at SCHED_FIFO: p99 42 µs, p99.9 118 µs,
IPDV 5 µs under the same load. Containers need the host to allow real-time
priority. The lab reflectors cannot use AF_XDP at all, because an unprivileged
container cannot load BPF. The design is in
[ADR-0014](../adr/0014-xdp-default-packet-path.md).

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
- **Raw data:** every run's min / p50 / p90 / p99 / p99.9 / max is in the
  appendix.

**Not measured.** A physical NIC on the path; the NetAlly traverses one. NIC
interrupt moderation adds to the host share:

- pvm01 `nic0` (tg3): `rx-usecs` 20, `rx-frames` 5.
- pvm02 `enp11s0` (Aquantia, atlantic): `rx-usecs` 112, up to 112 µs per frame
  at low rates.

## Results (µs)

### Site 1 (pvm01, CT307, AF_PACKET), 1 Mbps

| Configuration | Reflector p50 | p99 | p99.9 | max | IPDV | ICMP p50 / IPDV |
| --- | --- | --- | --- | --- | --- | --- |
| As deployed (4 runs) | 144–149 | 278–970 | 1,464–3,337 | 2,312–3,889 | 38–63 | 57–60 / 8–10 |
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

### Wait policy under CPU contention (dev-srv-fedora VM, AF_PACKET, 1 Mbps)

"Contended" means four SCHED_OTHER busy loops on the VM's four vCPUs. "Spin"
is the same build with a zero `poll()` timeout.

| Worker | Load | p50 | p90 | p99 | p99.9 | IPDV |
| --- | --- | --- | --- | --- | --- | --- |
| Sleep (shipped) | Quiet | 142 | 230 | 328 | 663 | 62 |
| Spin | Quiet | 7.3 | 11.6 | 16.7 | 60 | 2.2 |
| Sleep (shipped) | Contended | 17.6 | 26.8 | 702 | 1,274 | 35 |
| Spin | Contended | 65 | 2,078 | 2,526 | 5,063 | 309 |
| Sleep + SCHED_FIFO 50 | Contended | 14.7 | 23.9 | 41.6 | 118 | 5.1 |
| Spin + SCHED_FIFO 50 | Contended | 5.7 | 46.8 | 67.2 | 2,247 | 13.2 |
| Spin + nice −20 | Contended | 6.1 | 14.5 | 322 | 2,100 | 25.2 |

The spinning RT thread is cut off by the kernel's RT throttle (95%). That is
its p99.9.

**SCHED_FIFO inside the lab containers.** CT307 and the site 2 container have
RLIMIT_RTPRIO 0, so `chrt` fails with EPERM. After the host raises the limit
(`prlimit --rtprio`, the mechanism CT307 already uses for `memlock`), container
root sets SCHED_FIFO.

## Verdict per suspect

| Suspect | Verdict | Evidence |
| --- | --- | --- |
| Reflector design: sleeps between frames | **Confirmed, main cause, with host power.** | Reflector − ICMP residence is ≈ 85 µs at 1 Mbps and shrinks with rate. A non-sleeping worker on the same host matches the kernel (8.2 vs 8.6 µs). |
| Host scheduling | **Confirmed: the tail.** | SCHED_FIFO alone cuts p99.9 at site 1 from 1,550 to 214 µs, and at site 2 from 15,000 to 102 µs. No CPU quota throttling: `nr_throttled` is 0 at both sites. |
| CPU frequency and C-states | **Confirmed: the median, at site 1.** | Holding C-states off drops reflector p50 146 → 22 µs and ICMP 60 → 14 µs. This is the host's setting, not the product's. |
| `SO_BUSY_POLL` | **Ruled out as help on this path.** | With `net.core.busy_poll` 0 or 50, p50 is 146 vs 149 µs. Socket busy-poll needs a NAPI ID, which this veth path doesn't provide, so the "low latency mode" log line is false here. A physical NIC was not tested. |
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

On the lab's own path, real-time priority alone (C-states unchanged) took site
1 from p99.9 1,550 µs to 214 µs, and site 2 from 15,000 µs to 102 µs. The median
at 1 Mbps then stays near 120 µs at site 1, until the host's power profile
changes (22 µs) or in-kernel reflection is possible (a VM or the host, not this
container).

A NetAlly adds its own NIC, the physical NIC's interrupt moderation, and the
switch. The pvm02 uplink's 112 µs `rx-usecs` alone can add that much per frame
at low rate. The same ladder applies there, but not the absolute figures.
Confirm with one NetAlly run before and one after the fix.

## Appendix: every run

Prober: Python, SO_TIMESTAMPING software TX and RX stamps (kernel), so RTT excludes
the prober's own scheduling. 512-byte UDP payload. 244 pps ≈ 1 Mbps, 2440 pps ≈ 10 Mbps.
`ito` = PROBEOT to UDP 3842 (Stem reflector), `icmp` = kernel echo (reference).
µs. ipdv = mean |ΔRTT| between consecutive replies.
For these runs the prober's TX checksum offload was off: AF_PACKET re-sends a
CHECKSUM_PARTIAL frame unchanged on veth (see the findings report).

### Site 1: CT306 → CT307 on pvm01

i5-8500B, `powersave`, C10 890 µs; veth and vmbr0; Stem 0.47.0 on AF_PACKET
(XDP attach fails with EPERM).

| run | mode | pps | min | p50 | p90 | p99 | p99.9 | max | ipdv |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| baseline | icmp | 244 | 15.9 | 56.5 | 79.4 | 100.7 | 120.4 | 123.4 | 7.6 |
| baseline | python udp echo | 244 | 49.2 | 196.8 | 272.5 | 1045.8 | 2951.3 | 4008.2 | 89.1 |
| baseline | ito | 244 | 29.5 | 144.1 | 188.9 | 969.7 | 3337.1 | 3888.5 | 62.8 |
| rate sweep | ito | 244 | 25.9 | 145.6 | 185.2 | 278.4 | 1550.1 | 2958.3 | 40.1 |
| rate sweep | icmp | 244 | 18.4 | 59.9 | 81.9 | 102.0 | 108.1 | 109.4 | 10.0 |
| rate sweep | ito | 2440 | 11.8 | 127.2 | 146.8 | 246.3 | 1794.0 | 3907.3 | 30.1 |
| rate sweep | icmp | 2440 | 7.8 | 38.8 | 49.0 | 63.0 | 78.7 | 113.3 | 4.5 |
| rate sweep | ito | 12000 | 7.0 | 30.0 | 82.7 | 190.7 | 1313.7 | 2839.6 | 17.7 |
| rate sweep | icmp | 12000 | 7.8 | 14.5 | 17.6 | 23.0 | 29.0 | 42.9 | 3.2 |
| C-states held (cpu_dma_latency=0) | ito | 244 | 15.1 | 21.9 | 32.6 | 70.2 | 709.8 | 1795.0 | 8.8 |
| C-states held | icmp | 244 | 11.1 | 13.8 | 25.9 | 34.8 | 43.6 | 47.4 | 2.3 |
| C-states held | ito | 2440 | 7.2 | 14.9 | 20.8 | 52.6 | 365.5 | 2354.5 | 4.6 |
| C-states held | icmp | 2440 | 7.9 | 11.4 | 12.8 | 17.7 | 21.9 | 36.7 | 0.9 |
| C-states held + worker SCHED_FIFO 50 | ito | 244 | 13.7 | 21.6 | 35.0 | 46.7 | 60.6 | 61.6 | 4.3 |
| C-states held + worker SCHED_FIFO 50 | ito | 2440 | 7.6 | 13.9 | 20.0 | 28.2 | 41.2 | 645.2 | 2.1 |
| C-states held, SCHED_OTHER (recheck) | ito | 244 | 15.0 | 21.2 | 30.0 | 72.8 | 613.7 | 2637.1 | 9.6 |
| SCHED_FIFO only (C-states on) | ito | 244 | 27.3 | 121.6 | 155.1 | 185.4 | 213.7 | 465.9 | 21.4 |
| baseline recheck | ito | 244 | 35.9 | 149.0 | 189.6 | 294.7 | 1463.6 | 2368.4 | 38.0 |
| net.core.busy_poll=50 | ito | 244 | 24.0 | 148.5 | 191.9 | 314.6 | 2521.5 | 2820.5 | 46.1 |
| net.core.busy_poll=0 | ito | 244 | 27.2 | 146.1 | 189.3 | 299.2 | 1555.5 | 2312.4 | 46.0 |

Two earlier runs labelled fifo-only / fifo-no-cstate ran while the C-state hold was still active; they are dropped.
CT307 cgroup: cpu.max "max", nr_throttled 0; cpuset 1,5. Worker thread's
affinity stayed 1,5 (the code's pin to CPU 0 failed silently).

### Site 2: iperf3-srv → stem-reflector (incus) on pvm02

Xeon E3-1505M v5, `performance` governor; Stem 0.47.0 on AF_PACKET; worker
pinned to CPU 0.

| run | mode | pps | min | p50 | p90 | p99 | p99.9 | max | ipdv |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| baseline | icmp | 244 | 3.2 | 17.6 | 32.5 | 48.7 | 65.1 | 78.5 | 7.5 |
| baseline | ito | 244 | 14.2 | 48.9 | 86.5 | 723.9 | 3951.6 | 7448.3 | 58.5 |
| baseline | ito | 2440 | 2.5 | 33.7 | 72.1 | 3009.6 | 15000.3 | 15082.6 | 34.7 (91 lost) |
| baseline | ito | 2440 | 2.6 | 37.8 | 72.8 | 2490.3 | 48006.9 | 59722.2 | 37.3 |
| worker SCHED_FIFO 50 | ito | 2440 | 3.1 | 15.8 | 45.7 | 78.5 | 102.1 | 744.0 | 8.4 |
| SCHED_OTHER again | ito | 2440 | 2.9 | 37.0 | 76.2 | 1976.7 | 14973.5 | 15054.9 | 38.3 |
| unpinned (0,7) OTHER #1 | ito | 2440 | 2.5 | 37.8 | 67.8 | 791.2 | 7907.8 | 15005.3 | 28.7 |
| unpinned (0,7) OTHER #2 | ito | 2440 | 2.8 | 34.3 | 76.6 | 2862.6 | 15100.2 | 29719.9 | 37.6 |
| pinned 0 OTHER #1 | ito | 2440 | 3.3 | 34.1 | 80.7 | 4989.2 | 13460.9 | 19844.5 | 66.4 |
| pinned 0 OTHER #2 | ito | 2440 | 2.9 | 38.1 | 65.4 | 604.4 | 3141.3 | 5751.9 | 30.2 |

pvm02 cgroup: cpu.max "max", nr_throttled 0. Uplink enp11s0 is atlantic
(Aquantia) with rx-usecs 112 (not on the veth path measured here; it is on the
NetAlly path).
pvm01 nic0 is tg3, rx-usecs 20 / rx-frames 5.

### Same host: AF_XDP vs AF_PACKET in dev-srv-fedora

VM 103 on pvm01: 4 vCPUs, kernel 7.3.9. Standalone C reflector built from stem
main `dc38afc4`, on a veth pair between two netns.

| run | pps | min | p50 | p90 | p99 | p99.9 | max | ipdv | reflector CPU idle |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| AF_XDP (copy mode, XDP driver mode) | 244 | 6.4 | 8.2 | 15.3 | 22.5 | 39.4 | 284.7 | 2.5 | 100% of one core |
| AF_XDP | 2440 | 3.4 | 6.0 | 6.9 | 8.8 | 20.9 | 964.4 | 0.8 | |
| AF_PACKET (CAP_BPF dropped → fallback) | 244 | 20.4 | 165.4 | 227.2 | 318.8 | 409.4 | 770.4 | 64.9 | 0% |
| AF_PACKET | 2440 | 11.2 | 53.0 | 69.4 | 119.1 | 885.4 | 4060.8 | 21.5 | |
| kernel ICMP | 244 | 6.1 | 8.6 | 14.6 | 27.6 | 70.1 | 74.6 | 2.0 | |

### Wait policy under CPU contention: dev-srv-fedora VM, AF_PACKET (CAP_BPF dropped), 1 Mbps, 4,880 probes

`sleep` = shipped `poll(100 ms)`; `spin` = same build with `poll(..., 0)`.
Contended = four SCHED_OTHER busy loops on the VM's four vCPUs.

| Variant | Load | p50 | p90 | p99 | p99.9 | max | IPDV |
| --- | --- | --- | --- | --- | --- | --- | --- |
| sleep | quiet | 142.2 | 229.5 | 328.1 | 663.3 | 2056.4 | 62.2 |
| sleep | contended | 17.6 | 26.8 | 702.3 | 1273.6 | 6092.9 | 35.0 |
| spin | quiet | 7.3 | 11.6 | 16.7 | 60.0 | 1189.8 | 2.2 |
| spin | contended | 65.0 | 2077.8 | 2525.9 | 5062.9 | 7956.8 | 308.5 |
| sleep + SCHED_FIFO 50 | contended | 14.7 | 23.9 | 41.6 | 118.3 | 3589.1 | 5.1 |
| sleep + SCHED_FIFO 50 | quiet | 171.2 | 207.5 | 257.1 | 548.9 | 910.0 | 34.1 |
| spin + nice -20 | contended | 6.1 | 14.5 | 321.6 | 2099.8 | 4049.6 | 25.2 |
| sleep + nice -20 | contended | 16.3 | 38.3 | 286.5 | 986.2 | 2206.2 | 19.8 |
| spin + SCHED_FIFO 50 | contended | 5.7 | 46.8 | 67.2 | 2247.3 | 6507.0 | 13.2 (RT throttling) |

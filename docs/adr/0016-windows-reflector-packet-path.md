# ADR-0016: The Windows reflector packet path

**Status:** Accepted (2026-12-18, owner). Implementation is on hold until
hardware exists (owner, 2026-12-17). The owner approved it as: driver-free RIO
reflector first (about 1 Gbps), user-installed Npcap as the fallback, no driver
of our own, and no Npcap OEM licence. The reference reflector is clean-room
only: its techniques may inform Stem, and none of its code may be copied.

**The trade-off up front:** the owner asked for the fastest reflector Windows
allows, against a reference of about 8.5 Gbps. This ADR recommends **not**
matching it with a kernel driver of our own. It ships a driver-free path first.
That path is expected to land well below the reference at small frames
([assume]), so its target is 1 Gbps. Reaching the reference needs kernel code
that we, or Microsoft, must sign. "Gates" explains why that is not worth it
today.

Claims carry the tags of
[the findings](../audits/WINDOWS_REFLECTOR_2026-12-17.md):

- **[measured]**: none yet, because there is no Windows bench;
- **[source]**: a primary source, linked in the findings;
- **[assume]**: inference or assumption.

## Context

**Stem has no Windows reflector** [source]. The Windows build is cgo-free and
compiles the dataplane stub, so there is no Npcap path to tune. This ADR picks
which path to build first, and in what order.

**The reference** is an NDIS lightweight filter. It reflects in its receive
handler and sends straight back down: no user mode, no IP stack, no threads of
its own [source]. Its speed comes from that turnaround. It still pays one
allocation and one copy per frame [source].

What decides the ranking:

1. **Npcap** [source]:
   - It supports every current Windows version, x64 and ARM64.
   - It has send queues, a kernel buffer (1 MB default) and min-to-copy batching
     (16,000 B default).
   - The free licence allows five copies and no redistribution. The licence
     itself tells software authors to have users install it.
   - OEM redistribution costs $39,980 to $79,980 perpetual, plus maintenance.
   - The fleet already ships Seed and NIAC this way: the installer launches the
     official Npcap installer, and we never bundle it (owner decisions §36.3).
2. **XDP for Windows** [source]:
   - It is officially supported on Server 2022 and 2025 only.
   - Its rules API, the only built-in way to steer frames, is deprecated and
     planned for removal. The replacement is eBPF.
   - eBPF for Windows is not production-signed, so it loads only under test
     signing.
   - Today, then, the durable XDP path is not shippable to customers.
3. **A driver of our own** [source]:
   - It needs an EV certificate and a Partner Center account.
   - Microsoft labels attestation signing for testing, and it covers client
     Windows only.
   - Windows Server 2016 and later loads only HLK-passed, WHCP-signed filter
     drivers.
4. **Winsock RIO** [source]:
   - It batches receive and send (`RIO_MSG_DEFER`/`COMMIT_ONLY`) and dequeues
     many completions per call.
   - No Microsoft throughput figure exists. A 2012 third-party test measured
     about 492k datagrams/s, against 384k for IOCP.

One assumption also shapes the ranking [assume]: most NetAlly far ends on
Windows are laptops and desktops, which is what NetAlly's own reflector
targets. If they are mostly servers, the ranking still holds, because XDP for
Windows is blocked on signing either way.

## Options, ranked by gain for cost

| # | Path | Expected gain | Cost | Covers | Verdict |
| --- | --- | --- | --- | --- | --- |
| 1 | **Winsock RIO UDP responder** in Go (cgo-free: `x/sys/windows` plus the RIO function table) | [assume] Well below the filter driver at 64 B, because the IP stack runs per frame. Multi-gigabit is plausible at 1518 B with batched completions. | **Low** [assume]. No driver, no signing, a firewall rule. The build stays cgo-free. RIO from Go is unproven, so it starts as a spike. | Every Windows edition, x64 and ARM64 | **Build first** |
| 2 | **Npcap, installed by the user** (§36.3), with a C or `wpcap.dll` backend: send queues, a larger buffer, immediate mode, per-queue threads | [assume] Kernel capture with batched reads and sends, no IP stack. It can reflect `mac`-only and match the signature on any port. Speed versus RIO is unknown. | **Medium.** It turns on cgo for Windows (mingw-w64 and llvm-mingw in the release), adds a new `platform_ops` backend and a port of `core.c` threads, and puts the five-copy free licence on the customer's side. | Every Windows edition, x64 and ARM64, once Npcap is installed | **Second**, if RIO fails the tester or the 1 Gbps target |
| 3 | **XDP for Windows**: eBPF `XDP_TX` in the kernel, or redirect to an AF_XDP socket | [assume] Close to a filter driver for `XDP_TX`. | **Blocked.** eBPF for Windows is not production-signed. The rules-API redirect works today but is deprecated. | Server 2022/2025 only | **Not now.** Revisit when Microsoft production-signs eBPF for Windows. |
| 4 | **A filter driver of our own** (from Microsoft's MS-PL `ndislwf` sample, not the reference) | Highest ceiling: the reference's design, without its per-frame allocation. | **High and permanent.** Kernel C parsing attacker-controlled frames, where a bug crashes the host (the reference has such paths [source]). An EV certificate and Partner Center. Attestation for client, and HLK plus WHCP every release for Server. An INetCfg installer. Kernel support on customer machines. | Client, plus Server only after HLK | **Don't build now** (gates below) |

The brief's Npcap tuning levers were a batched send queue, a larger kernel
buffer, immediate mode, thread priority and CPU placement. They are option 2's
design. The thread rules apply to options 1 and 2 alike:

- the receive thread blocks, never spins, at `THREAD_PRIORITY_TIME_CRITICAL`.
  This is the Windows twin of ADR-0014's SCHED_FIFO rule;
- one thread per RSS queue, with no fixed pin.

### What a socket responder (option 1) changes on the wire

All of the following is [assume]: standard socket behaviour, which the
hardware tests in findings Q2 and Q3 will check.

- **Reflected:**
  - MAC, IP addresses and ports swap, as in `REFLECT_MODE_ALL`.
  - Payload and signature are unchanged.
  - Checksums are computed fresh.
- **Not mirrored:**
  - IP ID and TTL come from the stack. DSCP is copied per reply.
  - `mac`-only reflection is impossible, and so are frames addressed to
    another IP.
- **Matches on port, not signature.**
  - The responder sees only the ports it binds: 3842 by default, and an
    operator can add more in Settings.
  - The signature check then runs in user space.
  - `rfc2544`, `y1564` and `custom` signatures work only on bound ports.
- **Needs** an inbound firewall rule. The installer adds it, and Host
  readiness reports it if it is missing.

## Gates

**Feature scope (the Windows reflector as a whole).**

1. _Problem:_ a NetAlly user whose only far end is a Windows PC cannot use
   Stem's Free reflector. Evidence: NetAlly ships a Windows reflector for that
   case, and the owner asked for it. There is no customer ticket yet.
2. _In strategy:_ yes. Stem Free is the reflector.
3. _Cost:_ option 1 is an estimated few days after the spike [assume].
   Option 4 is weeks, then a standing cost every release.
4. _Cheapest thing:_ option 1. Nothing to sign or install beyond a firewall
   rule.

**Marketability (option 4 only: it is the multi-week bet).**

1. _Who pays:_ nobody directly. The reflector is the Free tier.
2. _Willingness to pay vs cost to serve:_ no price attaches. The cost is
   permanent: signing, HLK and kernel support.
3. _Differentiation:_ NetAlly users already have NetAlly's driver-based Windows
   reflector. Stem's edge is cross-platform parity and Pro.
4. _Distribution:_ same as Stem Free. A driver adds nothing.
5. _Kill criteria:_ see Decision.

**Verdict:**

- Option 1 is a build.
- Option 2 is the fallback.
- Option 3 waits on Microsoft.
- Option 4 fails gates 1 to 3 today. Revisit it only if all three hold:
  - options 1 and 2 measure short;
  - a named customer needs line rate on a Windows far end;
  - the owner declares it a deliberate non-market build, with a time budget.

## Decision

0. **Accept the trade-off.** Windows gets a driver-free reflector, expected to
   fall well short of the reference at small frames. Line rate stays on the
   Linux XDP path.
1. **Build option 1**, starting with a spike that proves RIO from cgo-free Go.
   - It sits behind the same `dataplane` interface the Linux build uses.
   - It reports `path: "winsock"` through ADR-0014 §4.
   - It keeps signature filtering, statistics, and the blocking,
     time-critical wait policy.
2. **Measure on the bench** (findings §5), with the test-signed reference as
   the baseline.
   - **Target:** 1 Gbps line rate at 512 and 1518 B with zero loss, and p99.9
     under 200 µs at 1 Mbps.
   - **Stretch:** within 50% of the reference at 1518 B on 10G.
3. **Kill criteria for option 1.** Stop and go to option 2 if either holds:
   - a NetAlly tester rejects stack-built replies (findings Q2);
   - option 1 misses the 1 Gbps target (findings Q3).
4. **Option 3** is revisited when eBPF for Windows ships production-signed.
5. **Option 4** stays out of scope until the revisit conditions above hold.
6. **Correct ADR-0014 §2.** The code has no macOS or Windows packet path.
   macOS is ADR-0015.

## Delivery (each a reviewed PR; none starts before owner approval)

0. **Hardware** (owner).
   - Either a real x86 Windows machine, or a Proxmox VM with a 10G NIC passed
     through over PCIe (the whole device or an SR-IOV VF).
   - UTM on Apple Silicon is out: Windows on ARM, no PCIe passthrough.
   - The planned MS-01s and ConnectX-4 Lx fit this. The owned LinkRunner 100G
     is the generator.
   - The owner decides on test signing for the reference baseline.
1. **Baseline** the reference across the matrix, and record findings Q1 and Q9.
2. **Option 1.** Run the spike (Q4), then the RIO responder with:
   - table tests for the signature filter and swap;
   - a loopback test in the Windows CI job;
   - Host-readiness and firewall items;
   - the tester check (Q2).
3. The before/after matrix in the PR body.
4. **Only if a kill criterion fires:** option 2.

## Consequences

- Windows hosts get a working reflector from the cgo-free build, on every
  edition and both architectures.
- Stem ships no kernel code on Windows. There is no signing pipeline, no HLK
  lab, and no host-crash class of bug.
- At small frames and high rates, Stem stays behind NetAlly's filter driver on
  Windows. The UI states the path, as ADR-0014 requires, and points line-rate
  testing at Linux XDP.
- `mac`-only reflection and signature matching on any port are not available
  on Windows until option 2 lands.

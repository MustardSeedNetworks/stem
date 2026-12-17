# ADR-0016: The Windows reflector packet path

**Status:** Proposed (2026-12-17)

**The trade-off up front:** the owner asked for the fastest reflector Windows
allows, against a reference of about 8.5 Gbps. This ADR recommends **not**
matching that with a kernel driver of our own. It ships a driver-free path
first, which is expected to land well below the reference at small frames,
with a 1 Gbps target. Reaching the reference needs kernel code we sign and
support, and section "Gates" explains why that is not worth it today.

## Context

The owner wants the best software reflector performance Windows allows. The
reference is NetAlly's Windows reflector, which the owner reports at about
8.5 Gbps. No baseline is recorded, and it was not reproduced here.

[The findings](../audits/WINDOWS_REFLECTOR_2026-12-17.md) change the question.
**Stem has no Windows reflector today.** The Windows build is cgo-free and
compiles the dataplane stub, so the reflector reports "CGO + Linux required".
There is no Npcap path to tune. This ADR picks which path to build first.

The reference gets its speed from one choice: an NDIS lightweight filter
reflects in its receive handler at DISPATCH_LEVEL and sends the frame straight
back down. It never crosses into user mode or the IP stack. It has no threads
and no batching, and RSS spreads the work across cores. Windows offers three
other ways to get frames:

- Winsock, preferably Registered I/O (RIO);
- Npcap;
- XDP for Windows.

Four facts decide the ranking (sources are in the findings):

1. **Npcap's free edition may not be redistributed.** Shipping it in a product
   needs an OEM license (enterprise tier $79,980 plus $19,980 a year). The
   fleet already handles this for Seed and NIAC: the installer launches the
   official Npcap installer for the user to click through, and we never
   bundle it (owner decisions §36.3).
2. **Windows Server 2016 and later loads no attestation-signed driver.** A
   driver of our own that runs on Server needs HLK testing and WHCP signing.
   On Windows 10/11 client, attestation signing (an EV certificate) is enough.
3. **XDP for Windows supports only Server 2022 and 2025, on x64.** Microsoft
   publishes official production-signed releases. Whether the v1.4 NuGet
   runtime is one is still to be checked on a host. Its built-in L2FWD action
   swaps only MAC addresses and cannot match the ITO signature.
   - Full reflection needs either REDIRECT to an AF_XDP socket with the swap
     in user space (ADR-0014's rung 2 shape), or an eBPF program on XDP's
     hook.
   - eBPF for Windows is not yet production-signed, and native eBPF programs
     are driver files that need signing of their own. So the in-kernel eBPF
     route loads only under test signing today.
4. **No Windows path of ours runs in the kernel without signing.** Every
   in-kernel route needs either Microsoft to sign something it has not yet
   signed (eBPF), or us to sign a driver (an EV certificate for client, and
   HLK plus WHCP for Server).

One **assumption**, unverified, also shapes the ranking: most NetAlly far ends
on Windows are laptops and desktops running Windows 10/11 client, some on
ARM64, as NetAlly's own reflector targets. If that holds, only Winsock covers
them all. If the far ends are mostly servers, option 2 gains weight.

## Options, ranked by gain for cost

| # | Path | Expected gain | Cost | Covers | Verdict |
| --- | --- | --- | --- | --- | --- |
| 1 | **Winsock RIO UDP responder** in Go (cgo-free, `x/sys/windows` plus the RIO function table) | Unmeasured. A socket path pays the IP stack per frame, so expect it well below the filter driver at 64 B. At 1518 B with RSS and batched RIO completions, multi-gigabit is plausible. | **Low (estimate).** No driver, no signing, no new install step except a firewall rule. Keeps the build cgo-free, but RIO from cgo-free Go is unproven, so it starts as a spike. | Every Windows edition, x64 and ARM64 | **Build first** |
| 2 | **XDP for Windows**: a REDIRECT rule on the ITO UDP port to an AF_XDP socket; swap in user space, TX on the same socket | Kernel bypass. Should beat RIO and approach the Linux AF_XDP rung. | **Medium.** Go bindings for the XSK API (header-only ioctls), the installer adds Microsoft's NuGet runtime, and the interface-approval flow from ADR-0014 §5. | Server 2022/2025 x64 only | **Second**, only if RIO measures short on Server |
| 2b | **XDP for Windows with an eBPF program**: match the signature, swap, and transmit in the kernel | Close to a filter driver, with no driver of ours. | **Blocked by signing.** eBPF for Windows is not production-signed, and native programs need signing. | Server 2022/2025 x64, test-signed only | **Not now.** Revisit when Microsoft production-signs eBPF for Windows. |
| 3 | **Our own NDIS lightweight filter** (from Microsoft's public `ndislwf` sample, not the reference) | Highest ceiling: the reference's design, plus the allocation fixes its own plan names. | **High and permanent.** Kernel C that parses attacker-controlled frames at DISPATCH_LEVEL, where a bug crashes the host. EV certificate plus attestation every release for client. HLK lab plus WHCP every release for Server. An INetCfg installer. Support for a kernel component on customer machines. | Client via attestation; Server only after HLK | **Don't build now** (gates below) |
| 4 | **Npcap**, installed by the user through the official installer (the fleet's Seed/NIAC pattern, owner decisions §36.3: we never bundle it) | User-mode capture and inject. Estimated below RIO for a responder, because every frame is copied through the driver's ring (not measured). Unlike RIO, it can do `mac`-only mode and match the signature on any port. | **Medium.** A cgo or `wpcap.dll` binding, an extra install step on every Windows reflector host, and Npcap's own licence terms on that host. Bundling would need the paid OEM licence. | All, once Npcap is installed | **Fallback** if RIO fails the NetAlly compatibility check and the host is not Server |

The brief's Npcap tuning levers were a batched send queue, a larger kernel
buffer, immediate mode, thread priority and CPU placement. The licence rules
Npcap out before tuning matters. The thread levers carry over to option 1:

- the receive thread blocks, never spins, at `THREAD_PRIORITY_TIME_CRITICAL`.
  This is the Windows twin of ADR-0014's SCHED_FIFO rule;
- one thread per RSS queue, with no fixed pin.

### What a socket responder changes on the wire

A Winsock responder answers frames addressed to the host's own IP. The stack
builds the reply, so:

- **Reflected:** MAC, IP addresses and ports swap, as in `REFLECT_MODE_ALL`.
  Payload and signature are unchanged, and checksums are computed fresh.
- **Not mirrored:**
  - IP ID and TTL come from the stack. DSCP is copied with `IP_TOS` per reply.
  - `mac`-only mode is impossible. So is reflecting frames addressed to
    another IP. Those need option 2 or 3.
- **Needs** an inbound firewall rule on the ITO port. The installer adds it,
  and Host readiness reports it if it is missing.
- **Matches on port, not signature.** A socket binds UDP ports, so the
  responder sees only traffic to the ports it opens. The reference, and Stem's
  Linux path, match the signature on any port. Stem's filter also covers
  `rfc2544`, `y1564` and `custom` signatures, and these work on Windows only
  on the ports the responder binds. The default is the ITO port (3842), and an
  operator can add more in Settings. The signature check then runs in user
  space on what arrives.

Before option 1 ships, it must be checked against a real NetAlly tester
(EtherScope nXG or LinkRunner) in `mac-ip` and `all` modes. If the tester
rejects stack-built replies, option 1 is void and option 2 moves up.

## Gates

**Feature scope (the Windows reflector as a whole).**

1. _Problem:_ a NetAlly user whose only far end is a Windows PC cannot use
   Stem's Free reflector. Evidence: NetAlly ships and supports a Windows
   reflector for exactly that case, and the owner asked for it (2026-12-17).
   There is no customer ticket yet, so the evidence is market shape, not a
   report.
2. _In strategy:_ yes. Stem Free is the reflector.
3. _Cost:_ option 1 is an estimated few days plus tests, after the RIO spike. Option 3 is weeks, then a
   standing cost every release.
4. _Cheapest thing:_ option 1. It is the only option that covers every
   Windows host, and it adds nothing to sign or install beyond a firewall rule.

**Marketability (option 3 only: it is the multi-week bet).**

1. _Who pays:_ nobody directly. The reflector is the Free tier. At best it
   pulls a Windows-only shop toward Stem Pro.
2. _Willingness to pay vs cost to serve:_ no price attaches. The cost is
   permanent: signing, HLK and kernel support.
3. _Differentiation:_ NetAlly's own reflector already gives NetAlly users a
   free, driver-based Windows reflector. Stem's edge is cross-platform parity
   and Pro, not a faster Windows driver.
4. _Distribution:_ same channel as Stem Free. A driver adds nothing.
5. _Kill criteria:_ see below.

**Verdict:** option 1 is a build. Option 2 is a reshaped follow-up. Option 3
fails gates 1–3 today. Revisit it only if all three hold:

- options 1 and 2 measure short of the target below;
- a named customer needs line rate on a Windows far end;
- the owner declares it a deliberate non-market build with a time budget.

## Decision (proposed)

0. **Accept the trade-off.** Windows gets a driver-free reflector, expected to
   fall well short of the reference at small frames. Line rate stays on the
   Linux XDP path.
1. **Build option 1: a Winsock RIO responder,** starting with a spike that
   proves RIO from cgo-free Go. It sits behind the same
   `dataplane` interface the Linux build uses, and reports
   `path: "winsock"` through ADR-0014 §4's status. It keeps signature
   filtering, statistics, and the blocking, time-critical wait policy.
2. **Measure it against the NetAlly filter driver** on the same Windows host
   and NIC, using the findings' matrix.
   - **Target:** 1 Gbps line rate at 512 and 1518 B with zero loss, and p99.9
     under 200 µs at 1 Mbps.
   - **Stretch:** within 50% of the reference at 1518 B on 10G.
3. **Kill criteria for option 1** (stop, and go to option 2 on Server or
   option 4 on client):
   - a real NetAlly tester rejects stack-built replies; or
   - option 1 misses the 1 Gbps target on a 1G link.
4. **Option 2** goes ahead only after step 2's numbers, and only for Server.
5. **Option 3** is out of scope until the revisit condition above is met.
6. **Correct ADR-0014 §2.** The code has no macOS or Windows packet path.
   macOS is ADR-0015 (BPF, stem#2390).

## Delivery (each a reviewed PR; none starts before owner approval)

1. A Windows bench host, plus the NetAlly driver test-signed in it. Baseline
   the reference across the matrix and record the numbers in the findings.
   This needs the owner: host choice, plus test signing.
2. The RIO responder, with:
   - table tests for the signature filter and swap;
   - a loopback integration test in the Windows CI job;
   - Host-readiness and firewall-rule items;
   - the NetAlly tester compatibility check.
3. Before/after matrix in the PR body.
4. Only after step 3, if justified: the XDP for Windows path for Server.

## Consequences

- Windows hosts get a working reflector from the cgo-free build, on every
  edition and both architectures.
- Stem ships no kernel code on Windows, so there is no signing pipeline, no
  HLK lab and no host-crash class of bug.
- At small frames and high rates, Stem stays behind NetAlly's filter driver on
  Windows. The UI states the path, as ADR-0014 requires. Line-rate testing is
  pointed at the Linux XDP path.
- `mac`-only reflection is not available on Windows until option 2 or 3 lands.

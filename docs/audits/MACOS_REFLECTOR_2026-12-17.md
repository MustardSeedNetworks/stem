# macOS reflector: packet path and scheduling findings (2026-12-17)

Feeds [ADR-0015](../adr/0015-macos-bpf-reflector.md).

## Summary

1. **Stem has no macOS reflector.** The darwin release is `CGO_ENABLED=0`
   (`.goreleaser.yml`, `stem-darwin`), so it gets
   `internal/reflector/dataplane/dataplane_stub.go`, which returns
   `ErrNotSupported`. `/api/v1/capabilities` already reports this
   (stem#1650). There is nothing to tune, and nothing was measured on a
   wire.
2. **Dead Apple code in the C reflector.** `src/reflector/core.c` calls
   `get_bpf_platform_ops()` under `__APPLE__`. No such function exists. No
   commit tree in this repository, from the root commit on, has ever held a
   BPF backend: the reference arrived with the initial import. The same
   branch logs a banner claiming "10-50 Mbps maximum" for macOS BPF. That
   figure has no source. ADR-0014 also says macOS "keeps" a BPF path, which
   is wrong.
3. **BPF is the only public macOS API that can reflect an ITO frame.**
   ITO is Ethernet II / IPv4 / UDP. Every Apple framework either cannot carry
   EtherType 0x0800 or cannot transmit at all (table below).
4. **Mach real-time scheduling is the lever that matters.** On this Mac a
   blocked thread at `THREAD_TIME_CONSTRAINT_POLICY` wakes with a p99 of
   19–27 µs over three runs. At default policy the p99 is 0.67–6.5 ms. QoS
   `USER_INTERACTIVE` does not help.
5. **The rest of the C reflector already builds on macOS.** `core.c`,
   `packet.c`, `netally.c`, `util.c` and `nic_detect.c` pass
   `clang -std=c2x -fsyntax-only` on the Mac with no errors. Only the
   packet backend is missing.

## Lever evaluation

The test for every lever: can it receive **and** transmit a full Ethernet
frame carrying IPv4/UDP on a physical NIC?

| Lever | ITO reflection | Entitlement / signing | Operator approval | Interface to Stem |
| --- | --- | --- | --- | --- |
| BPF `/dev/bpfN` | **Yes.** `BIOCSHDRCMPLT` writes the frame as given (`dlil_output` raw) | None. Node permission only (root daemon, or `access_bpf` group) | None | C backend behind `platform_ops_t` |
| `NWEthernetChannel` (Network.framework) | **No.** Custom EtherTypes only; IPv4/IPv6 are refused (Apple DTS forum answer; not tested here) | `com.apple.developer.networking.custom-protocol` | None | — |
| `NEFilterPacketProvider` (NetworkExtension) | **No.** Returns allow / drop / delay on a read-only buffer; it cannot inject or rewrite | NetworkExtension `packet-filter-provider-systemextension`, system extension | System Settings → General → Login Items & Extensions → Network Extensions, plus Privacy & Security | XPC to a Swift app |
| `NEPacketTunnelProvider` | **No.** IP over utun, not L2 | NetworkExtension | Same as above | — |
| DriverKit `IOUserNetworkEthernet` | **No, in practice.** It _is_ the NIC driver; it cannot attach beside Apple's in-box driver, and there is no netmap-style bypass | `driverkit.family.networking` and `transport.usb` with vendor IDs, granted by Apple per vendor on request | System extension approval in Privacy & Security | IOUserClient |
| Mach `THREAD_TIME_CONSTRAINT_POLICY` | Scheduling only | None; unprivileged | None | C, in the worker |
| QoS classes | Scheduling only | None | None | — |
| CPU placement | No affinity API on Apple silicon. `THREAD_AFFINITY_POLICY` is a hint at most. Audio workgroups are documented for audio only | — | — | — |

Sources: xnu `bsd/net/bpf.c`, `bpf.h`, `bpf_private.h`, `osfmk/kern/thread_policy.c`
(apple-oss-distributions/xnu); Apple documentation for `NWEthernetChannel`,
`NEFilterPacketProvider`, `IOUserNetworkEthernet` and os workgroups; Apple DTS
forum answers (threads 841958, 818358, 818914).

### BPF, verified on this machine

Mac14,2 (M2), macOS 27.2.1, user in `access_bpf`, no root. Bound to `en0`,
nothing sent:

| ioctl | Result |
| --- | --- |
| `BIOCSBLEN` 16 MiB (before `BIOCSETIF`) | Accepted; `BIOCGBLEN` reads back 16,777,216 |
| `BIOCIMMEDIATE`, `BIOCSHDRCMPLT`, `BIOCSSEESENT=0` | ok (public SDK) |
| `BIOCSDIRECTION` = `BPF_D_IN` | ok (**private**, `bpf_private.h`) |
| `BIOCSWRITEMAX` 1 MiB | ok (**private**) |
| `BIOCSBATCHWRITE` | ok (**private**): several `bpf_hdr`-prefixed frames per `write(2)` |

The private ioctls are SPI. They are not in the public SDK and can change
without notice. The backend must work without them: one frame per `write`,
and drop its own transmits with `BIOCSSEESENT=0`.

macOS 27 reports local MACs as `02:00:00:00:00:00` without the
`topology-observation` entitlement (Apple DTS 841958). The reflector does not
need its own MAC: it swaps the addresses in the received frame.

### Scheduling, measured on this machine

The bench measures a thread blocked in `kevent()` on a pipe, woken by a
writer at a fixed rate. Wake latency is the time from the writer's stamp to
the waiter's return. This is a proxy for a worker blocked on a BPF fd. It is
not the BPF path itself. 20,000 wakes per cell, three runs per cell; each
cell shows the range across runs. "Load" is 8 busy threads on the 4P+4E
cores. On AC power, with other desktop work running, so the default-policy
rows vary widely between runs. The time-constraint rows do not.

| Rate | Load | Policy | p50 µs | p99 µs | p99.9 µs | IPDV µs |
| --- | --- | --- | --- | --- | --- | --- |
| 2 kHz | none | default | 4.2–7.6 | 665–4,619 | 4,216–10,610 | 29–286 |
| 2 kHz | none | QoS user-interactive | 6.5–10.5 | 3,709–5,149 | 7,627–15,306 | 161–318 |
| 2 kHz | none | **Mach time-constraint** | 5.0–7.9 | **20–27** | **38–90** | **2.9–5.6** |
| 2 kHz | 8 busy | default | 4.7–6.4 | 1,986–6,505 | 6,079–22,964 | 45–336 |
| 2 kHz | 8 busy | QoS user-interactive | 5.1–7.1 | 2,824–8,918 | 6,195–24,419 | 143–319 |
| 2 kHz | 8 busy | **Mach time-constraint** | 6.7–7.5 | **21–26** | **42–87** | **2.8–4.6** |
| 20 kHz | none | default | 4.0–4.6 | 760–3,943 | 5,327–13,215 | 22–139 |
| 20 kHz | none | QoS user-interactive | 3.5–5.2 | 2,046–4,457 | 9,717–36,206 | 78–162 |
| 20 kHz | none | **Mach time-constraint** | 4.8–5.6 | **20–24** | **35–43** | **2.2–4.2** |
| 20 kHz | 8 busy | default | 3.6–4.2 | 1,526–5,297 | 5,665–19,974 | 53–191 |
| 20 kHz | 8 busy | QoS user-interactive | 3.2–3.8 | 842–4,698 | 4,246–13,146 | 41–120 |
| 20 kHz | 8 busy | **Mach time-constraint** | 4.5–5.1 | **19–24** | **30–55** | **2.2–4.9** |

Time-constraint parameters were period 500 µs, computation 100 µs and
constraint 200 µs. xnu refuses a computation below its minimum RT quantum
(`KERN_INVALID_ARGUMENT`), and raises computation to at least half the
constraint. A thread that overruns its computation budget can be demoted by
the fail-safe. So the worker must block between batches, never spin. That is
the same policy ADR-0014 chose on Linux. The maximum stays in milliseconds
under load: macOS offers no isolation equivalent to a dedicated core.

## Not measured, and why

The requested matrix (1 Mbps / 100 Mbps / 1 Gbps / max × 64 / 512 / 1518 B;
p50/p99/p99.9, IPDV, loss, CPU, with the ITO prober from a Linux host) could
not run:

- there is no macOS reflector to measure (finding 1);
- the Mac had no wired link up (`en3`/`en4` inactive, no adapter attached).

The matrix is step 1 of ADR-0015's plan, against a spike. It uses the same
prober and method as the
[jitter findings](REFLECTOR_JITTER_2026-12-17.md): `SO_TIMESTAMPING` on
Linux, the `PROBEOT` signature to UDP 3842, and a Linux-to-Linux baseline on
the same switch so that prober and switch jitter are not charged to macOS.

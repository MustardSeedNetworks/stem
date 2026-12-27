# End-to-end performance testing with Stem

This guide covers the test workflows Stem actually ships. It deliberately does
not describe Netperf-style request/response testing, Flowgrind, HTTP or DNS
load generation, or hardware-timestamped latency — Stem does not do those, and
the issues proposing them were reviewed and closed; see issues 537, 540, 542,
543, 544 and 545 for the reasoning in each case.

Everything below was checked against `stem version 0.24.48`. Where a command
could not be executed on the machine this was written on, that is said plainly
rather than implied.

---

## 1. What Stem measures

Six modules, 22 test types with the reflector. `stem list-tests` is the
authoritative list; this table is the map. [Test methods](TEST_METHODS.md) says
what each test sends, measures and does not claim.

| Module | Standard | Test types |
| --- | --- | --- |
| Benchmark | RFC 2544 | `rfc2544_throughput`, `rfc2544_latency`, `rfc2544_frame_loss`, `rfc2544_back_to_back`, `rfc2544_system_recovery`, `rfc2544_reset` |
| ServiceTest | ITU-T Y.1564 / MEF | `y1564_config`, `y1564_perf`, `y1564`, `mef_config`, `mef_perf`, `mef` |
| TrafficGen | custom | `custom_stream` |
| Measure | none | `udp_probe` |
| Certify | RFC 2889 / RFC 6349 / TSN / path checks | `rfc2889_forwarding`, `rfc2889_broadcast`, `rfc6349_throughput`, `two_way_throughput`, `pathcheck_throughput`, `pathcheck_rtt`, `tsn_latency` |
| Reflector | loopback/echo | `reflect` |

**Test names are exact.** `-t throughput` is rejected; the type is
`rfc2544_throughput`. Aggregate names (`y1564`, `mef`) run their
module's sequence.

```bash
stem list-tests
```

### Which frames a delay figure covers

Every frame that comes back is timed, for the whole measured part of the run.
The minimum, maximum and average are exact. Percentiles come from a histogram:
a reported percentile is never below the true one, and above it by at most
0.79 % (`percentileErrorPct` in the results). The mean deviation from the
average is high by at most 0.4 % of the average. The results give the
number of frames timed. If a frame came back and could not be timed, the run
ends in an error that says how many, because its delay limits were not judged
on every frame.

### When the test master is the limit

A computer that cannot send as fast as a test needs has not tested the device, so
the result is inconclusive: neither a pass nor a fail. The figures are kept.

- `rfc2544_throughput` and `rfc2889_forwarding`: the search stopped because the
  computer could send no faster, or could itself have caused the loss at the next
  rate. Such a trial is run up to three more times at one rate, and ten more in one
  search, before it counts. The rate reached is a lower bound; the device's own
  limit is higher and was not found. Each frame size has its own
  verdict, so the sizes that were measured keep theirs.
- `rfc2544_frame_loss` has no pass or fail. Each rate gives what was really sent,
  and how much of the loss this computer could have caused itself. The device loses
  no more than is shown, and no less than the difference between the two.
- `y1564_*` and `mef_*`: less than 99 % of the target rate was sent. A service that
  missed a limit even so has failed.
- `pathcheck_throughput`: less than 90 % of the target rate was sent. A path that
  missed another limit even so has failed.
- `tsn_latency`: it tests at half of line rate, and less than 99 % of that was sent.
  A run that missed a limit even so has failed.

To get a verdict, use larger frames, test over a slower port, or run Stem on a
faster computer.

Run performance tests on a computer that isn't doing other heavy work.

A computer that is busy with other work holds Stem up for milliseconds at a time.
Stem makes up to 10 ms of that good by sending at up to 1.25 times the rate until it
has caught up, not in a burst, which a queue on the path could drop. A computer
busy enough to hold it up for more than about a fifth of the run sends less than
the rate, and the test is then inconclusive as above. A Y.1564 or MEF configuration
step sent too slowly is repeated once, but on a computer that stays busy the repeat falls
short too. Close other programs on it, or use a computer that does nothing else, and run
the test again.

Sending 1.25 times the rate for a moment can still cost frames at a strict policer,
and a pause makes the replies that wait for it look late. `y1564_*`, `mef_*`,
`tsn_latency` and `pathcheck_throughput` therefore count both. Being ahead of the
rate by some number of frames can cost at most that many. A pause can add at most
its own length to the delay of one reply, and much less to the mean, because few
replies arrive during it. When that alone could explain every limit that was missed,
the result is inconclusive. When a limit would have been missed without it, the
result is a fail. A delay limit that even the fastest reply missed is always a fail.

### Back-to-back, recovery and reset

RFC 2544 sets no limit for these three tests, so none passes or fails. Each sends
one unbroken stream and reports a figure:

- **Back-to-back (section 26.4)** sends a burst at line rate with the smallest
  gaps and searches for the longest that comes back whole, up to two seconds of
  line rate. It reports the mean over the trials. RFC 2544 recommends 50 trials;
  the default is 3.
  A pause of this computer lets the device empty its buffers, so the frames it can have
  let through do not count. A burst that loses more than 2 % that way is sent again, up
  to three more times, and the result counts them (`burstsResent`). If it still does, the
  result is a lower bound (`lowerBound`): the device's longest burst is that long or
  longer. A device above about 99 % of line rate gets a lower bound only
  (`nearLineRate`): the difference between this computer's clock and the network card's
  hides its limit. If a burst lost a frame long before that length (`earlyLossFrame`), something
  other than a full buffer lost it, and the figure is not the size of the buffers.
- **System recovery (section 26.5)** finds the throughput, sends 110 % of it (or
  line rate, if that is lower) for 60 seconds, halves that rate without a pause,
  and times the last frame lost after the change. A device that forwards line
  rate cannot be overloaded from one port, and the result says so.
  The time is good to one gap between frames at the reduced rate, so a very short
  recovery reads as about 0. The result gives that gap as `resolutionMs`: the true
  time is from the one reported to that much longer. At half of
  1 Gb/s it is 1.3 µs for 64-byte frames and 25 µs for 1518-byte frames at best,
  and longer on a slower link or a busy test computer.
- **Reset (section 26.6)** finds the throughput, sends at it for up to five
  minutes while you reset the device, and times the longest gap between frames
  that came back with others lost between them. A gap under 100 ms is reported
  but not called a reset.
  `resolutionMs` is the longest gap between frames sent; the outage may have been up
  to twice that shorter than it reads.

Times come from when each frame was sent, so reading frames late does not change
them. A pause in sending can lengthen an outage, by no more than `resolutionMs`
shows. If the computer dropped returned frames itself, or could not send
fast enough, the result says so instead of giving a figure for the device.

### What the CIR counts

The CIR is an information rate: it counts the bits of each frame from the first
MAC address bit to the last FCS bit. The line also carries 20 bytes of preamble
and gap with each frame, so a 1 Gb/s line carries a CIR of up to 986.99 Mbps with
1518-byte frames and 864.86 Mbps with 128-byte ones. Stem refuses a CIR that does
not fit and names the highest that does. Every result gives the target, offered
and received rates in the same units.

### What each delay-variation figure is

Every delay is a round trip through the reflector. "Delay variation" means a
different statistic in each standard, so each test names its own, and its
results say how it was taken (`Method`).

| Tests | Figure | What it is |
| --- | --- | --- |
| `y1564_*` | FDV | 99.9 % quantile of delay minus the minimum (ITU-T Y.1563 clause 8.1.5.2) |
| `mef_*` | FDR | 99.9th percentile of delay minus the minimum; MFD is the mean (MEF 48.1) |
| `udp_probe` | delay range | maximum minus minimum |
| `rfc2544_latency`, `tsn_latency` | mean deviation | average distance of a frame's latency from the mean |

ITU-T Y.1564 clause 8.2.2.3 calls the usefulness of a round-trip FDV
questionable, because a frame crosses the network twice and the reflector adds
to it. Use it to compare runs, not to prove a one-way SLA. Stem does not
measure the MEF frame delay percentile, inter-frame delay variation (IFDV) or
any one-way delay.

### Which RFC 2544 settings each test uses

The six tests share one form, which shows the settings that the selected tests
use. In the API and on the command line, a setting a test does not use has no
effect on it, except the number of trials, which the daemon refuses on a test
that does not repeat:

| Test | Uses |
| --- | --- |
| `rfc2544_throughput` | frame sizes, IMIX, duration, warmup, resolution, maximum loss |
| `rfc2544_latency` | frame sizes, IMIX, duration, warmup, resolution, maximum loss |
| `rfc2544_frame_loss` | frame sizes, duration, warmup, step size |
| `rfc2544_back_to_back` | frame sizes, trials |
| `rfc2544_system_recovery` | frame sizes, duration, warmup, resolution, maximum loss, trials |
| `rfc2544_reset` | frame sizes, duration, warmup, resolution, maximum loss |

### What the service activation tests cover

`y1564_*` and `mef_*` test the service at its CIR, as round trips: steps of 25,
50, 75 and 100 % of the CIR, then a longer run at the CIR. `y1564_config` and
`y1564` also take `--eir`, which offers CIR + EIR and checks that at least the CIR
comes back, and `--policing`, which offers more than that and checks that the
service is capped. Burst sizes (CBS, EBS) and classes of service are not tested,
and a run that sets a CBS, an EBS, or an EIR for another test is refused.

### What the UDP probe is

`udp_probe` sends a set number of UDP frames, one at each interval, and reports
how many the reflector returned and the shortest, average and longest round
trip. It has no limits, so it gives no pass or fail; it ends in an error when
nothing comes back.

It is not Ethernet OAM. Stem sends no ITU-T G.8013/Y.1731 frames (EtherType
0x8902), so it cannot test a MEP in a switch or in another vendor's equipment,
and it measures round trips, not one-way delay.

### What Stem measures of RFC 2889

`rfc2889_forwarding` measures one pair of switch ports: the test master is on
one and the reflector on the other. It reports the throughput (section 5.1.4.1),
the highest forwarding rate of any trial and the forwarding rate at maximum
offered load (section 5.1.4.2), each with the load that was offered. Each frame
crosses the switch twice, so a loss may be on either pass.

`rfc2889_broadcast` (section 5.10) measures the same rates for broadcast frames,
and the latency of single ones. The reflector answers a broadcast only for the
test master it is paired with, and only during the test. Every device on the
network receives these frames, so run it on a switch under test, not in service.

Stem does not run these, and says so when asked:

| Test | Section | What it needs |
| --- | --- | --- |
| Address caching capacity | 5.7 | three switch ports, one to watch for flooded frames |
| Address learning rate | 5.8 | three switch ports, one to watch for flooded frames |
| Congestion control | 5.5 | four switch ports, two sending and two receiving |

### What the path checks are

`pathcheck_throughput` and `pathcheck_rtt` send UDP frames the size of a TCP
segment. They use formulas from RFC 6349, but they are not its test, which
needs a TCP connection between the ends, and they do not measure what a TCP
transfer achieves. `pathcheck_throughput` passes when all of these hold:

- at least 90 % of the target rate came back, and at least 95 % of the frames;
- the baseline RTT is within the limits you set;
- the receive window allows at least 90 % of the target: streams x window x 8
  / baseline RTT (RFC 6349 section 3.3.1).

If the test master could not send 90 % of the target itself, the run ends in an
error, because the path was not tested at that rate.

### Upload and download at the same time

`two_way_throughput` loads both directions at once, each at its own rate:

```bash
sudo stem test -i eth0 --peer 192.0.2.10 -t two_way_throughput \
  --rate-up 100 --rate-down 20 --max-loss-up 0.1 --max-loss-down 0.1
```

Up is from the test master to the reflector. The rates count whole frames, without
the preamble and the gap. The reflector has to be paired, and it refuses a rate
that its own link does not carry. It sends from UDP port 3843 and receives there,
whatever port the device or `--peer-port` names, so every firewall on the path must
let that port through.

The first trial has both rates as you enter them. If a direction loses more than
you allow, Stem lowers its rate and searches for the highest one that holds while
the other direction keeps its load. The result says for each direction what was
sent, what that computer could not send, and what arrived. `-d` is the time of one
trial. A search takes several, up to 60 trials or an hour. If a trial is shorter than
60 seconds, one more of 60 seconds confirms the rates found. A shorter trial whose
frames only came later and later is run again for 60 seconds. Only two such trials of
60 seconds or more in a row fail a rate for that.
A computer that sends less than asked is never a pass. If the
connection is lost during a test, the reflector can refuse the next one for a few
seconds, because it is still ending the last one. Run the test again then.
[Test methods](TEST_METHODS.md) has the details.

### What Stem does not measure for TSN

`tsn_latency` compares round-trip latency, its mean deviation and frame loss
with your limits. The loss limit is 0 % unless you set one. Stem
does not measure gate schedules (IEEE 802.1Qbv), clock synchronization (IEEE
802.1AS, PTP) or isolation between traffic classes, and a `tsn_latency` pass
says nothing about them.

Measuring gate times and synchronization needs hardware that a round trip
through a reflector cannot replace:

- a NIC with a PTP hardware clock and a hardware receive timestamp on every
  frame, at the receiving end of the scheduled link;
- that clock locked by gPTP (802.1AS) to the clock of the switch;
- a switch that runs 802.1Qbv, and its gate schedule to compare against.

---

## 2. Requirements

### The test master and the reflector are two machines

Every measurement but those of TCP and two-way throughput is a round trip. One host generates and measures
(`stem test`), the other returns frames unchanged (`stem reflect`). Pointing a
test master at a host that is not reflecting produces 100% loss, not an error.

### Linux with CGO, on both ends

The dataplane is C, built with build tags, and Linux-only. On macOS or
Windows, or on a Linux build without CGO, every test command fails at
initialisation:

```text
Error: Failed to initialize dataplane: dataplane unavailable: dataplane operations require Linux with CGO enabled

Platform: darwin/arm64
Missing requirements:
  - Linux required (current: darwin)
```

This is a hard gate, not a degraded mode. The WebUI, licensing, and
`list-tests` all work everywhere; **running a test does not.**

### Licence tier

| Tier | Grants |
| --- | --- |
| Free (Reflector) | `reflect` only |
| Pro, or the 14-day trial | `reflect` plus every other test type |

Without a licence `stem test` is refused, and the message says how to start the
trial. The trial starts only when you ask for it. Start it, check the licence, or
remove it with:

```bash
stem license --trial
stem license --status
stem license --deactivate
```

---

## 3. A first run

On the reflector host:

```bash
stem reflect -i eth0 --profile all
```

On the test master, naming the reflector with `--peer` (required: the daemon
refuses a run with nowhere to send its traffic):

```bash
stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput -d 60
```

Defaults that matter, all visible in the run banner before traffic starts:

| Flag | Default | Meaning |
| --- | --- | --- |
| `--peer` | none (required) | reflector host name or IPv4 address |
| `--peer-port` | 3842 | reflector UDP port; the test sends from port 12345, or from a free one if that is taken; the two-way test always uses 3843 |
| `--duration` / `-d` | 60 | seconds per trial |
| `--frame-sizes` | `64,128,256,512,1024,1280,1518` | RFC 2544's frame-size ladder; Y.1564 uses its own default size unless you pass this (minimum 70 bytes) |
| `--imix` | `none` | a mixed-size stream measured after the sizes: `simple` or `SIZE:WEIGHT,...`; Y.1564 runs only the EMIX unless you pass `--frame-sizes` |
| `--resolution` | 0.1 | binary-search resolution, % of line rate |
| `--max-loss` | 0.0 | loss ratio a rate must stay under to pass |
| `--warmup` | 2 | seconds discarded before measuring |
| `--trials` | 3 | repetitions per frame size, for `rfc2544_back_to_back` and `rfc2544_system_recovery` |
| `--vlan` | none | VLAN ID, 1 to 4094, for an 802.1Q tag on every test frame |
| `--vlan-priority` | 0 | the priority (PCP) in that tag, 0 to 7 |
| `--vlan-source` | none | this computer's IPv4 address in the VLAN, for a port without a VLAN interface |

Several tests in one run, comma-separated, in order:

```bash
stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput,rfc2544_latency,rfc2544_frame_loss,rfc2544_back_to_back
```

Service activation, where the rates are the point:

```bash
stem test -i eth0 --peer 192.0.2.10 -t y1564 --cir 100
```

`--cir` is Mbps. The pass/fail thresholds are `--fd-threshold`
(frame delay, ms, default 10), `--fdv-threshold` (delay variation, ms,
default 5) and `--flr-threshold` (loss ratio, %, default 0.01).

### Testing on a VLAN

`--vlan` puts the test frames on a VLAN, and Stem compares the tag of each frame that
comes back with the one it was sent with:

```bash
stem test -i eth0 --peer 192.0.2.10 -t y1564 --cir 100 --vlan 100 --vlan-priority 5 --vlan-source 192.0.2.9
```

Stem needs an address in the VLAN to find the reflector. If the port has a VLAN
interface with an address, Stem uses that. Otherwise pass a free address of the VLAN's
network with `--vlan-source`. These need the VLAN interface:

- a reflector behind a router in that VLAN,
- every test and probe of a paired device on that VLAN, `rfc2889_broadcast` included.

Stem checks a paired device's certificate the same way that the test frames go. Without
a VLAN interface that is turned on and has an IPv4 address, it refuses before it sends
anything. A device that is not paired can be tested with just the address.

It has to be an 802.1Q interface. Stem does not use an 802.1ad one.

With a VLAN interface, the system looks for the reflector. On a path that changes or
removes the tags it then finds nobody, and the test ends without an answer. With
`--vlan-source`, Stem looks for it and accepts the answer whatever its tag, so the test
runs and shows what became of the tags.

Before it uses the address you passed, Stem asks the VLAN once in a run whether something
has it already, and stops with an error if anything answers. Without a VLAN interface,
Stem also needs the system to let it receive every frame on the port, and stops if that
is refused.

`rfc6349_throughput` uses the computer's own TCP and takes no `--vlan`. Pass the VLAN
interface with `-i` instead, such as `-i eth0.100`.

A frame size counts the tag. The RFC 2544 ladder is then 68 to 1522 bytes, and Y.1564
frames have at least 74 bytes.

If the network card removes tags from received frames, Stem turns that off while a tagged
test runs over XDP and turns it on again afterwards. If the card refuses, Stem uses
AF_PACKET and says so in the result. All of this is proven on virtual links, not yet on a
physical network card.

### Network cards that restart their link

Some network cards, such as those with the `igb` driver, restart their link when a test
over XDP begins or ends, or when Stem changes how they handle VLAN tags. Stem waits up to 10
seconds for the link and sends nothing before it is back. If it stays down, the run ends
and says so: that is this computer's link, not the device under test. A switch may hold
the port longer, so Stem then looks for the reflector for up to 40 seconds more before
it says that nobody answers.

Stem does not wait for a link that goes down for any other reason. **Probe** on the Devices
page never restarts the link, but waits for it if a test has just ended.

### Asking for a DSCP class

`--dscp` puts a value into the IPv4 header of every test frame, and Stem compares it with
the one that comes back:

```bash
stem test -i eth0 --peer 192.0.2.10 -t y1564 --cir 100 --dscp 46
```

A frame whose value changed counts as received. The result names the value sent, how many
frames came back with another one, and which. Stem cannot tell in which direction the value
changed. A test started in Stem's web page fails on such a frame when the device is paired
and its reflector says that it returns the value as it came. A test with this command does
not ask the far end, so it is inconclusive.
`--dscp 0` compares too. Without the flag the frames carry 0, and nothing is compared.

Stem's tests run over IPv4 only, so the Traffic Class of IPv6 is not tested.
`rfc6349_throughput` uses the computer's own TCP and takes no `--dscp`.

### Mixed frame sizes: IMIX and EMIX

Real traffic is not one frame size. `--imix` adds one more run after the
fixed sizes, a single stream whose frames interleave several sizes in a fixed
ratio:

```bash
stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput --frame-sizes 64,1518 --imix simple
stem test -i eth0 --peer 192.0.2.10 -t y1564 --cir 100 --imix 128:4,512:2,1518:1
```

- `simple` is Simple IMIX: seven 64-byte frames, four of 570 and one of 1518
  in every twelve, a mean of 353.83 bytes. `SIZE:WEIGHT,...` gives your own
  mix: up to 16 distinct sizes of 64 to 9216 bytes, integer weights 1 to 1000.
- The order is fixed, not random: every run of (sum of weights) frames holds
  each size exactly its weight times, spread through the run rather than in
  blocks, so even a short trial keeps the ratio.
- Rates use the mean frame size with each frame's 20 bytes of preamble and
  inter-frame gap. Loss counts the frames that came back, and latency is timed
  over the mixed stream.
- RFC 2544 runs IMIX for `rfc2544_throughput` and `rfc2544_latency`. The
  burst and sweep tests size themselves from one frame size, so in a suite
  they run their fixed sizes only, and `--imix` with none of the tests that
  measure a mix is refused. The result is one more row labelled IMIX, with
  frame size 0 and the mix's mean in `avgFrameSize`.
- Y.1564 calls the same thing EMIX. Every size must be at least 70 bytes, the
  smallest frame that holds Stem's Y.1564 payload, so Simple IMIX is refused
  there: give sizes of 70 or more. Stem uses the same `SIZE:WEIGHT` form for
  both rather than the G.8261 size letters. MEF steps run without the mix.

To measure only the mix, pass an empty size list: `--frame-sizes "" --imix simple`.

---

## 4. Safety

Stem generates traffic at up to line rate. That is the point of it, and it is
also why it does not belong on a production path without arrangement.

- **Run on a link you own, or one whose owner has agreed.** An RFC 2544
  throughput search deliberately drives the link to the point of loss; on a
  shared path it is indistinguishable from an outage.
- **`--max-loss 0.0` is a pass criterion, not a limiter.** It decides which
  rates count as passing; it does not stop the generator from exceeding them
  during the search.
- **Bound the run before you bound the rate.** `-d` multiplies by the trials each
  test runs. A throughput search at the default resolution runs about ten for each
  frame size, so seven frame sizes at sixty seconds is 70 minutes of traffic before
  overhead.
- **Start small.** One frame size, short duration, then widen:
  `stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput --frame-sizes 512 -d 10`

---

## 5. Reading the results

Human-readable by default; machine-readable on request:

```bash
stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput --json
stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput --csv
```

What each RFC 2544 sub-test answers:

| Test | The question | Read it as |
| --- | --- | --- |
| `rfc2544_throughput` | fastest rate with loss at or under `--max-loss` | the number people quote; per frame size, not one figure |
| `rfc2544_latency` | delay at a given load | latency at line rate and latency at idle are different claims |
| `rfc2544_frame_loss` | loss across a load sweep | the shape matters — a cliff is a buffer, a ramp is a policer |
| `rfc2544_back_to_back` | burst absorbed before loss | buffer depth |
| `rfc2544_system_recovery` | time to recover after overload | how the device behaves after it is pushed past its limit |
| `rfc2544_reset` | throughput recovery after a reset | availability, not speed |

Throughput below line rate at 64-byte frames and at line rate for 1518-byte
frames is the normal signature of a packet-rate limit rather than a bandwidth
limit. That is a result, not a fault.

---

## 6. Troubleshooting

**`Unknown test type 'throughput'`** — use the exact name from
`stem list-tests` (`rfc2544_throughput`).

**`dataplane unavailable: dataplane operations require Linux with CGO enabled`**
— the host cannot run tests. Section 2.

**100% loss on every frame size** — almost always the far end. Confirm
`stem reflect` is running there, on the interface facing the link under test,
and that the profile is not filtering your traffic out (`--profile all` is the
widest).

**Throughput far below expectation, no loss** — check the negotiated speed and
duplex of both interfaces before suspecting the path.

**`http://host:8444` redirects to `https://`** — Stem is HTTPS-only. A
plaintext request on the port is answered with a 308 to the same address over
`https://` and is served nothing else. The certificate is self-signed unless you have installed one;
Settings › Daemon › Trust this certificate downloads it for the computer you
browse from; `stem install-ca` adds it to the Stem host's own trust store.

---

## 7. Interfaces

Two, over the same engine:

```bash
stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput   # CLI, scriptable, --json / --csv
stem web -p 8444                                          # HTTPS WebUI (default :8444)
```

---

## Verification note

The commands in sections 1, 2 and 3 that do **not** require the dataplane —
`list-tests`, `license --status`, `license --deactivate`, argument parsing and
the run banner for every command shown — were executed against
`stem 0.24.48` and behave as documented, including the exact error text quoted
in section 2 and section 6.

The measurement runs themselves were **not** executed for this guide: the
dataplane requires Linux with CGO on both the test master and the reflector,
and this was written on macOS, where the gate above fires before any traffic
is generated. Numbers and result shapes in section 5 describe what each test
computes, not a captured run. Validating them end to end belongs on the Linux
dev servers with a real link, which is where platform-specific behaviour is
meant to be verified.

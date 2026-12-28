# Test methods

What each Stem test sends, what it measures and what its result means. This is
the source for the in-app help and for anything said about the tests elsewhere:
if a claim is not here, Stem does not make it. A test in the code fails when a
test type has no section, or when a section's verdict does not match the code
(`internal/api/test_methods_test.go`).

## What every test has in common

- **Setup.** One Stem test master and one Stem reflector, on one port each. The
  reflector returns each frame to its sender. In `two_way_throughput` it sends frames of its own instead.
- **Traffic.** UDP over IPv4, except `rfc6349_throughput`, which is TCP. No test
  sends Ethernet OAM.
- **Round trips.** Every delay is a round trip, and every loss may be on the way
  out or on the way back. `rfc6349_throughput` measures each way by itself, but its
  delays are round trips too. `two_way_throughput` counts the loss of each way by itself
  and gives no delay.
- **Pairing.** `rfc2889_broadcast`, `rfc6349_throughput` and `two_way_throughput` need the device
  at the peer's address saved and paired with its reflector. The others do not, but
  when that device is paired, its reflector has to prove itself with its certificate
  before each of them too. The proof leaves by the test interface, as the test does. It
  shows who answered just before the test, not during it.
- **Frame size.** Counts the frame check sequence. The preamble and gap, 20 bytes
  a frame on the line, are extra.
- **VLAN.** Every test but `rfc6349_throughput` can send its frames with an 802.1Q tag:
  a VLAN ID and a priority. Frame sizes and rates count the 4 bytes of the tag, so the
  smallest frame is 68 bytes and the largest standard one 1522. The tag of each frame
  that comes back is compared with the one it was sent with. A frame whose tag changed
  or is gone, or that came back with a second tag, counts as received, not as lost. A
  paired reflector says whether it sends tags back unchanged, which it cannot on a VLAN
  interface. If it does, such a frame fails the test; if that is not known, as with
  every device that is not paired, the test is inconclusive. The result does not say in
  which direction a tag changed. Proven on virtual links, not yet on a physical network
  card. A test without a tag also counts frames that come back with one, and does not
  say so.
- **DSCP.** Every test but `rfc6349_throughput` can send its frames with a DSCP value, 0
  to 63, in the IPv4 header. Stem tests over IPv4 only. The value of each frame that
  comes back is compared with the one it was sent with, without the two bits below it,
  which are for congestion. A frame whose value changed counts as received. The result
  names every value that came back, the most frequent one first. A changed value fails
  the test when a paired reflector says that it returns the value unchanged. Otherwise
  that is not known, and the test is inconclusive. The result does not say in which
  direction the value changed.
- **Counting.** Each frame carries a number and is counted once, however often it
  comes back.
- **Rates.** A rate is taken over the time spent sending.
- **Link speed.** Percentages are of the speed that the interface's driver reports,
  or of a lower one that you enter for a path slower than the link. Where the driver
  reports none, as on many virtual machines, no test runs until you enter it. An entry
  belongs to one card and ends when its driver reports another speed. The result says
  who gave the speed, shows what the port reports beside a lower entry, and names a
  virtual card, which makes its speed up. Three links carry less than
  they report. Half duplex counts at half its speed, because the frames come back over
  it too. A bond counts at the speed of its slowest active member, because a test uses
  one member. On a VLAN interface each frame counts with the 4 bytes of its tag. A test
  that would send more than the link carries, at any of its frame sizes and with the
  preamble and gap counted, does not start. A default rate that does not fit is
  lowered. The speed is read again before each test and each frame size: if it fell,
  the run stops, and a test during which it fell is inconclusive. The far end's link is
  checked before each test only when the device is paired. Otherwise a slower link there
  looks like loss on the path.
- **A lost link.** A test is not measured if the port it runs on was without a link at
  any moment while it ran, or was turned off: frames are lost then, and nothing shows
  whether the cable, the port or the device was the cause. No further trial starts.
  Restarting the Reflector on the other computer during a test can also take the link
  down, and then the test is not measured either. Only the stream of `rfc2544_reset` may
  lose its link, because a device on the same cable takes it down when it restarts. On a
  bond or a bridge, Stem watches the network cards below it too, but not virtual ports.
- **Timing.** Every frame that comes back is timed on the test master's own
  clock. Minimum, mean and maximum are exact. A percentile is never too low, and
  is too high by 0.78 % at most.
- **Verdicts.** Pass, fail, inconclusive or error. If the computer running Stem
  cannot send fast enough, the result says so and is never a pass.
- **A silent reflector.** When no frame comes back at all, the result is an error, not
  a failed service: nothing was measured. A service that answers and then goes dead has
  failed.
- **A busy computer.** Y.1564, MEF, TSN and the path throughput check do not fail
  a service for what the computer running Stem could have caused itself. They
  allow for the frames it sent ahead of time to catch up, the replies its own
  socket dropped, and the time frames stood at its network card and replies waited to
  be read. A miss within that is inconclusive. A larger one is a fail.
- **A pause.** Frames that fall due while the computer running Stem stands still, and
  that the line has no room to make up, are not sent. They count neither as sent nor as
  lost. More than 0.02 % of them, the most by which two Ethernet clocks may differ, is
  said in the result. A throughput trial with such a pause runs once more.
- **Long tests at line rate.** A device or far end whose clock is slower than this
  computer's builds up a queue of its own at 100 %, and Stem cannot see it: use 99.98 %
  or less.

## RFC 2544

### `rfc2544_throughput`

- **Sends:** one stream per trial, at rates chosen by a binary search from line
  rate down. A frame size, or an IMIX: one stream of interleaved sizes.
- **Measures:** the highest rate at which the loss stays within the limit.
- **Formula:** frames sent ÷ sending time, in the best trial. Loss is (sent −
  returned) ÷ sent.
- **Verdict:** passes when a rate was found, fails when none was. Inconclusive
  when the computer could send no faster, paused in the best trial and in its repeat,
  or could itself have caused the loss at the next rate, repeats included: the rate is
  then a lower bound.
- **Not:** a comparison with the rate the device should reach.
- **Standard:** RFC 2544 section 26.1, which allows no loss.

### `rfc2544_latency`

- **Sends:** one stream at the throughput, which it measures first.
- **Measures:** round-trip delay: minimum, mean, maximum, mean deviation and
  percentiles, and how much of the mean and the maximum the computer running Stem can
  have added itself.
- **Formula:** return time − send time, for every frame. The mean deviation is
  the mean distance from the mean.
- **Verdict:** none. RFC 2544 sets no limit.
- **Not:** one-way delay, or RFC 2544's average of 20 single tagged frames.
- **Standard:** RFC 2544 section 26.2.

### `rfc2544_frame_loss`

- **Sends:** one stream at each load, stepping down from line rate.
- **Measures:** the loss at each load, the load really sent, and how much of the
  loss the computer running Stem could have caused itself.
- **Formula:** (sent − returned) × 100 ÷ sent.
- **Verdict:** none. The result is a curve.
- **Not:** a search for the rate where loss begins; that is throughput.
- **Standard:** RFC 2544 section 26.3.

### `rfc2544_back_to_back`

- **Sends:** bursts at line rate with the smallest gaps, up to two seconds of
  line rate, with a rest after each so the device can empty its buffers.
- **Measures:** the longest burst that comes back whole.
- **Formula:** the mean over the trials of a search that ends within 1 %. A pause of
  this computer helps the device, because its buffers empty meanwhile. Only bursts that
  came back whole count. The figure is the longest part of one, less pause × f ÷ (1 − f)
  for each pause in that part. f comes from other bursts, the longest ones that lost
  frames: it is the share that came back, counting one of the lost frames as returned,
  and at most 99.99 %. The first of them is sent once more and counts for f only if
  frames are lost again; the highest share among those of one length is taken. So a
  disturbance of one burst does not set f. Bursts in which this computer itself dropped
  frames do not count for f. If no burst counts for f, f is 99.9 %. Each trial uses the
  f known at that point. The clocks of this computer and of the network card may differ
  by up to 0.02 %. If no burst counts for f, that 0.02 % of the time is not counted as a
  pause. If one does, 0.02 % × f ÷ (1 − f) is taken off the figure, at most 20 %.
- **Verdict:** none. RFC 2544 sets no limit. If pauses take more than 2 % off a burst,
  it is sent again, up to three times. If they still do, the result is a lower bound. If
  the pauses or the difference between the clocks leave next to nothing in a later
  trial, the test ends there, and the report says how many of the trials count. A device
  above about 99 % of line rate gets a lower bound only, because the difference between
  the two clocks hides its limit. With a network card that does not report what it has
  sent, that begins at about 98 %. In these cases the burst is not sent again.
  Inconclusive without a figure when the pauses or the difference between the clocks
  leave next to nothing. If a burst lost a frame before half the length of one that came
  back whole, the result says that the figure is not the size of the buffers.
- **Not:** the device's buffer size, which also depends on how fast it forwards. If this
  computer paused, the figure can read too high for a device whose forwarding rate
  changes during a burst or lies between 99.9 % and 100 % of line rate, or if frames
  were lost outside the device's buffers. If the first two of the bursts for f both lost
  frames that way, the result of the first trial can be too high: by 12 % in a
  simulation with a pause of 0.5 ms every 50 ms. A pause in the network card itself is
  not noticed. A burst can go out up to 0.04 % slower than the line, measured by the
  line's own clock: 0.02 % for the clocks and 0.02 % that Stem stays below line rate if
  the network card does not report what it has sent. So when a burst of 2 s came back
  whole, the device's limit can be shorter than that burst, by up to 0.04 % ÷ (1 − f). A
  burst that came back whole cannot measure f. That difference is up to 4 % if the
  device forwards 99 % of line rate, and up to 40 % if it forwards 99.9 %.
- **Standard:** RFC 2544 section 26.4, which recommends 50 trials; the default
  is 3.

### `rfc2544_system_recovery`

- **Sends:** one unbroken stream: 110 % of the measured throughput, or line rate
  if that is lower, for 60 seconds, then half of that rate.
- **Measures:** how long the device goes on losing frames after the rate drops.
- **Formula:** send time of the last frame lost − the instant the rate dropped,
  averaged over the trials. It is good to one gap between frames and the
  time frames stood at the network card, which the result gives, so a shorter recovery
  reads as about 0.
- **Verdict:** none. RFC 2544 sets no limit. If the computer running Stem paused while
  the device recovered, the trial runs once more. If that happens again, the
  result says so and gives no time.
- **Not:** meaningful for a device that forwards line rate: one port cannot
  overload it, and the result says so.
- **Standard:** RFC 2544 section 26.5.

### `rfc2544_reset`

- **Sends:** one unbroken stream at the measured throughput, for up to five
  minutes, while you reset the device.
- **Measures:** how long forwarding stopped.
- **Formula:** the longest time between the send times of two frames that came
  back with others lost between them.
- **Verdict:** none. RFC 2544 sets no limit. A gap under 100 ms is reported but
  not called a reset.
- **Not:** a reset: Stem does not reset the device.
- **Standard:** RFC 2544 section 26.6.

## RFC 2889

### `rfc2889_forwarding`

- **Sends:** streams through two switch ports, the test master on one and the
  reflector on the other, at rates chosen by a binary search, then at line rate.
- **Measures:** the throughput, the highest forwarding rate, and the forwarding
  rate at maximum offered load.
- **Formula:** throughput is frames sent ÷ time in the best trial within the loss
  limit. A forwarding rate is frames returned ÷ time, given with the load
  offered.
- **Verdict:** passes when a throughput was found, fails when none was.
  Inconclusive when the computer could send no faster, or could itself have caused
  the loss.
- **Not:** a full mesh, or what a switch carries with every port busy. Address
  caching (section 5.7), address learning (5.8) and congestion control (5.5)
  are refused: they need more ports.
- **Standard:** RFC 2889 section 5.1.4, on one pair of ports.

### `rfc2889_broadcast`

- **Sends:** streams of broadcast frames into the switch, at rates chosen by a
  binary search, then at line rate, and then ten single frames 100 ms apart. It
  needs a paired reflector, which answers each broadcast frame with one unicast
  frame.
- **Measures:** the throughput and forwarding rates of broadcast frames, and the
  round-trip latency of a single one with no other load.
- **Formula:** as `rfc2889_forwarding`. The latency is the minimum, mean and
  maximum of the ten frames.
- **Verdict:** passes when a throughput was found, fails when none was.
  Inconclusive when the computer could send no faster, or could itself have caused
  the loss. A run whose session with the reflector ends early has no result.
- **Not:** what every other port of the switch receives. A loss may be of the
  broadcast frame or of its unicast answer. If another device re-sends a frame that
  the switch lost, the frame counts as delivered.
- **Standard:** RFC 2889 section 5.10, with one receiving port.

## Service activation

The CIR is an information rate: frame bits, without preamble or gap. A run gives
its target, offered and received rates in those units, and is inconclusive when
less than 99 % of the target was sent. A configuration step sent below that, with every
limit met, is repeated once. The run keeps the rate and loss of both attempts and is
judged by the second. A step that missed a limit is never repeated.

### `y1564_config`

- **Sends:** four streams, at 25, 50, 75 and 100 % of the CIR. A frame size, or an
  EMIX of interleaved sizes. With an EIR, then one at CIR + EIR. With the policing
  check, then one at CIR + 125 % of the EIR, or 125 % of the CIR + EIR when the EIR
  is under a fifth of the CIR.
- **Measures:** frame loss ratio (FLR), mean frame delay (FD) and frame delay
  variation (FDV) at each step of the CIR; above the CIR, the information rate that
  comes back.
- **Formula:** FDV is the 99.9 % quantile of delay − the minimum delay (ITU-T
  Y.1563 clause 8.1.5.2). At CIR + EIR the rate must be from CIR × (1 − FLR limit)
  to CIR + EIR. When policed it must be from CIR × (1 − FLR limit) to CIR + EIR +
  2 %. The standard allows a margin there for the policer's burst size and leaves
  its value open; 2 % is Stem's choice.
- **Verdict:** passes when every step is within your FLR, FD and FDV limits, and each
  rate above the CIR is in its range.
- **Not:** a color-aware test, or a test of burst sizes. ITU-T Y.1564 clause
  8.2.2.3 calls the usefulness of a round-trip FDV questionable, and leaves EIR
  measured on a round trip for further study: here a frame may be policed in both
  directions.
- **Standard:** ITU-T Y.1564 (02/2016) clause 8: the CIR step test, and the
  non-color-aware EIR (B.2) and traffic policing (C.2) tests.

### `y1564_perf`

- **Sends:** one stream at the CIR for the time you set.
- **Measures:** the same as `y1564_config`, over the whole run.
- **Formula:** as `y1564_config`.
- **Verdict:** passes when the run is within your FLR, FD and FDV limits.
- **Not:** a test of several services at once, or of availability.
- **Standard:** ITU-T Y.1564 (02/2016) clause 8, service performance test.

### `y1564`

- **Sends:** `y1564_config`, then `y1564_perf`, whatever the first one found.
- **Measures:** as those two.
- **Formula:** as those two.
- **Verdict:** passes when both pass.
- **Not:** anything the two do not cover.
- **Standard:** ITU-T Y.1564 (02/2016) clause 8.

### `mef_config`

- **Sends:** four streams, at 25, 50, 75 and 100 % of the CIR.
- **Measures:** frame loss ratio (FLR), mean frame delay (MFD) and frame delay
  range (FDR) at each step.
- **Formula:** FDR is the 99.9th percentile of delay − the minimum delay.
- **Verdict:** passes when every step is within your FLR, MFD and FDR limits.
- **Not:** a certification, or a test of the EIR, bandwidth profiles, classes of
  service, the frame delay percentile or inter-frame delay variation. The MEF
  metrics are one-way; these are round trips.
- **Standard:** the metrics of MEF 48.1 section 10.1.3.

### `mef_perf`

- **Sends:** one stream at the CIR for the time you set.
- **Measures:** the same as `mef_config`, over the whole run.
- **Formula:** as `mef_config`.
- **Verdict:** passes when the run is within your FLR, MFD and FDR limits.
- **Not:** a measure of availability.
- **Standard:** the metrics of MEF 48.1 section 10.1.3.

### `mef`

- **Sends:** `mef_config`, then `mef_perf` if it passed.
- **Measures:** as those two.
- **Formula:** as those two.
- **Verdict:** passes when both pass.
- **Not:** anything the two do not cover.
- **Standard:** the metrics of MEF 48.1 section 10.1.3.

## Path and other checks

### `two_way_throughput`

- **Sends:** UDP frames in both directions at the same time, each at its own rate: this
  computer to a paired reflector, and the reflector a stream of its own back. Neither
  returns the other's frames.
- **Measures:** for each direction the frames sent and received, the frames that were due
  but not sent, and those that the receiving computer dropped itself. Also by how much the
  delay grew during the trial.
- **Search:** the first trial has both rates as entered. If a direction does not keep to
  its limits, its rate is lowered while the other keeps its load, the direction to the
  reflector first. The rates found count only from one trial in which both directions
  held together, and lie within 0.1 % of the rate entered below what the path carries,
  or within 10 frames a trial at low rates. When one direction carries at least 1 % more
  once the other is lowered, the two share something on the path or in a computer. The
  result then says that its rates are one of several pairs. The rates found always rest on
  a trial of 60 s or more: after shorter ones, they are tried once more for 60 s.
  If they do not hold there, the search goes on from what that trial showed. When no loss
  is allowed and only the delay grew, the path carries no more than it delivered then: a
  rate just below that is tried for 60 s, and then one clearly above it. If that one holds
  too, the search goes on upwards.
- **Formula:** loss = (frames sent - frames received) ÷ frames sent, each direction by
  itself. Both ends send for 2 s before the measured part and after it, so the measured
  part has the other direction's load throughout. Once they have stopped sending, they
  listen for 2 s more, the time that RFC 2544 section 23 gives the last frames. A measured
  frame that arrives later counts as lost. The growth of the delay is the slope of the
  straight line through the mean delays of the frames sent in each twentieth of the measured
  time, multiplied by that time. The clocks of the two ends need not agree for that.
- **Verdict:** passes when both directions keep within the loss you allow at the rates you
  entered, together in one trial. Fails when a direction clearly loses more there, or when
  its delay grows by more than 20 ms, 0.1 % of the measured time and three times the
  standard error of that growth together: the path then delivers more slowly than the
  frames are sent, and a queue holds the rest. When only the delay grew, the trial is run
  again for 60 s or longer, and a rate fails for that reason only when the same direction
  ends that way in two such long trials in a row. If it is one direction in one trial and
  the other in the next until the repeats run out, the test is inconclusive. The trials
  after them are as long. In simulation, up to 0.9 % of the tests still failed on a path
  that carries the rates but whose delay wanders by 60 ms. Loss that one of the two computers may have
  caused itself is not held against the path: the test is then inconclusive, as it is when
  a computer cannot tell what it dropped or sent less than 99 % of a rate without a clear
  loss, or when frames arrived from fewer than 5 of the 20 parts. Such a trial is repeated
  up to three times.
- **Time:** a search has as many trials as fit into the hour that a session with the
  reflector may last, at most 60. If they are not enough, the result says so, and names
  the highest rates that held together, and for how long, as not confirmed.
- **Not:** the delay itself, or a rate above the one you enter. It does not say where on the
  path frames are lost. A rate that is only a little above what the path carries fills a
  queue too slowly to be noticed. The result says how far above it had to be for this run to
  notice. On a path that lets a burst through first, that can be more. A delay that jumps by
  50 ms once, as when the route changes, can look like a queue in a trial of a few seconds,
  but not in one of 60 s. The lowest rate is 0.2 Mbps.
- **Standard:** Stem's own method. RFC 2544 section 14 describes tests in both directions
  with equal rates, and no search with a rate for each.

### `rfc6349_throughput`

- **Sends:** data over TCP connections to a paired reflector, with the operating
  system's own TCP at both ends: first to the reflector, then from it. All connections
  of a direction are opened first and then start together.
- **Measures:** the baseline round trip, and for each direction the goodput, the
  bytes sent again, the round trip under load, and how long the window or the send
  buffer held TCP back.
- **Formula:** the baseline is the lowest round trip of an idle connection. Goodput is
  what all connections received ÷ the time from the first start to the last end.
  Achievable rate = slowest link × segment ÷ (path MTU + 38). Transfer time ratio =
  achievable rate ÷ goodput. Efficiency = (bytes sent − bytes sent again) ÷ bytes
  sent. Buffer delay = (mean round trip under load, sampled each second − baseline)
  ÷ baseline. The bandwidth-delay product is slowest link × baseline ÷ 8.
- **Above the achievable rate:** a link cannot carry more than that, but a traffic
  shaper can let more through, because most count only part of each frame. One set
  to 50 Mbps that leaves out the check sequence, the preamble and the gap passes
  47.8 Mbps of data in 1500-byte packets, where a 50 Mbps link carries 47.1. The
  result then says so. To judge such a service exactly, enter the rate that its
  limit makes on the wire: here 50 × 1538 ÷ 1514 = 50.8 Mbps.
- **Verdict:** passes when both directions meet every limit you set, and fails when
  one misses a limit. Inconclusive without a limit, when the sending computer
  did not keep data on its way, or when a figure you set a limit on was not measured,
  such as the round trip under load in a run of a second or so. Also when a slow
  transfer is explained by a computer: its receive window or send buffer held TCP back
  and is too small for the rate at the baseline round trip. The result then names the
  computer and the window to set. A window that is large enough is no excuse, however
  full a slow path's queue made it.
- **Long paths:** TCP needs time to reach its rate, so a sound link can miss a
  transfer time ratio of 1.2 with one connection. On an emulated path of 100 Mbps and
  100 ms, one connection reached 75 Mbps in 8 s, and iperf3 reached 72. Set a looser
  limit, a longer transfer or more connections there.
- **Not:** both directions at the same time, or a search for the path MTU or the
  slowest link: the MTU is the one the operating system uses, and you give the
  link's rate. RFC 6349 subtracts 40 bytes of headers; Stem subtracts what the
  connection really used, 12 more with TCP timestamps. Nor does it notice a delay
  that somebody adds only while the connection is idle. That raises the baseline,
  and the buffer delay then looks better than it is.
- **Standard:** RFC 6349 sections 3 and 4.

What it covers of RFC 6349:

| Section | What the RFC asks for | Stem |
| --- | --- | --- |
| 3.1 | Find the path MTU without relying on ICMP (RFC 4821) | **Not done.** The result gives the MTU the operating system uses. |
| 3.2.1 | Baseline round trip, as the lowest value seen | Done, on an idle connection just before the transfers. The RFC also advises off-peak hours: that is up to you. |
| 3.2.2 | Measure the bottleneck bandwidth in each direction, without TCP | **Not done.** You give the rate, one for both directions. |
| 3.3 | Each direction by itself | Done, to the reflector first. |
| 3.3 | Then both directions together (recommended) | **Not done.** |
| 3.3.1 | Window and send buffer at least the bandwidth-delay product, equal at both ends | Yours to set, or the operating system's to choose. The result gives the bandwidth-delay product and how long the window held TCP back. |
| 4.1 | Transfer time ratio | Done, from a transfer of a set time and not of a set size. |
| 4.2, 5.1 | TCP efficiency, for each connection as well | Done, on Linux. |
| 4.3 | Buffer delay, from one round-trip sample a second | Done, on Linux. |
| 5 | Longer than 30 seconds | The default is 31 seconds each way. |
| 5.1 | One connection or several | Done, 1 to 64. |
| 5.2 | A set of window sizes in one report | **Not done.** Run the test once for each window. |
| - | Pass or fail | The RFC sets no limits. Yours are used. |

Comparing with iperf3: with the window left to the operating system, both give the same
rate on a clean path. On a path that lost 1 % of its frames, Stem read about 4 % lower
than iperf3 3.18 over 40 transfers of each. **With a set window, iperf3 shows a higher
rate.** Stem holds TCP to the window you set, also when Linux raises the limit by itself
during the transfer. `iperf3 -w` sets only the socket buffers, and Linux then allows
more on its way than that. With 16 KB on a path with a 20 ms round trip, the window
allows at most 6.55 Mbps: Stem measured 5.7 to 6.3, and iperf3 6.6 to 6.8, which takes
about 18 KB. Loss is random, so on a path that loses frames compare the mean of several
runs of each, and take turns.

### `pathcheck_throughput`

- **Sends:** UDP frames the size of a TCP segment: a tenth of the target rate for
  five seconds, then the target rate.
- **Measures:** the rate that comes back, the loss, the baseline round-trip time,
  and the rate that your TCP window allows on this path.
- **Formula:** the window allows streams × window × 8 ÷ baseline RTT (RFC 6349
  section 3.3.1).
- **Verdict:** passes when at least 90 % of the target came back, at least 95 % of
  the frames came back, the RTT is within your limits, and the window allows 90 %
  of the target.
- **Not:** the RFC 6349 test, or a TCP throughput: no TCP connection is opened.
- **Standard:** none. It borrows formulas from RFC 6349.

### `pathcheck_rtt`

- **Sends:** UDP frames the size of a TCP segment at a tenth of the target rate,
  for five seconds.
- **Measures:** the baseline round-trip time, and the window that fills the path
  at the target rate.
- **Formula:** the baseline is the minimum RTT. The window is target rate ×
  baseline RTT ÷ 8.
- **Verdict:** passes when the baseline RTT is within your limits.
- **Not:** path MTU discovery, or a search for the slowest link.
- **Standard:** none. It borrows formulas from RFC 6349.

### `udp_probe`

- **Sends:** a set number of UDP frames, one at each interval.
- **Measures:** how many came back, and their round-trip time.
- **Formula:** loss is (sent − returned) ÷ sent. The range is the maximum RTT − the
  minimum.
- **Verdict:** none. The probe has no limits.
- **Not:** Ethernet OAM (ITU-T G.8013/Y.1731): it cannot test a MEP.
- **Standard:** none.

### `tsn_latency`

- **Sends:** one stream at half of line rate.
- **Measures:** round-trip delay, its mean deviation, and loss.
- **Formula:** the mean deviation is the mean distance of a frame's delay from the
  mean delay.
- **Verdict:** passes when the maximum delay, the mean deviation and the loss are
  within your limits.
- **Not:** a test of gate schedules, time synchronization or traffic classes, or of
  conformance to a TSN standard.
- **Standard:** none.

### `custom_stream`

- **Sends:** one stream at the frame size, rate and time you set.
- **Measures:** the rate sent and the loss.
- **Formula:** loss is (sent − returned) ÷ sent.
- **Verdict:** none. It has no limits.
- **Not:** a delay measurement.
- **Standard:** none.

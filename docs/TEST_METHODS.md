# Test methods

What each Stem test sends, what it measures and what its result means. This is
the source for the in-app help and for anything said about the tests elsewhere:
if a claim is not here, Stem does not make it. A test in the code fails when a
test type has no section, or when a section's verdict does not match the code
(`internal/api/test_methods_test.go`).

## What every test has in common

- **Setup.** One Stem test master and one Stem reflector, on one port each. The
  reflector returns each frame to its sender.
- **Traffic.** UDP over IPv4. No test opens a TCP connection or sends Ethernet
  OAM.
- **Round trips.** Every delay is a round trip, and every loss may be on the way
  out or on the way back.
- **Frame size.** Counts the frame check sequence. The preamble and gap, 20 bytes
  a frame on the line, are extra.
- **Counting.** Each frame carries a number and is counted once, however often it
  comes back.
- **Rates.** A rate is taken over the time spent sending.
- **Timing.** Every frame that comes back is timed on the test master's own
  clock. Minimum, mean and maximum are exact. A percentile is never too low, and
  is too high by 0.78 % at most.
- **Verdicts.** Pass, fail, inconclusive or error. If the computer running Stem
  cannot send fast enough, the result says so and is never a pass.
- **A busy computer.** Y.1564, MEF, TSN and the path throughput check do not fail
  a service for what the computer running Stem could have caused itself. They
  allow for the frames it sent ahead of time to catch up, the replies its own
  socket dropped, and the time replies waited to be read. A miss within that is
  inconclusive. A larger one is a fail.

## RFC 2544

### `rfc2544_throughput`

- **Sends:** one stream per trial, at rates chosen by a binary search from line
  rate down. A frame size, or an IMIX: one stream of interleaved sizes.
- **Measures:** the highest rate at which the loss stays within the limit.
- **Formula:** frames sent ÷ sending time, in the best trial. Loss is (sent −
  returned) ÷ sent.
- **Verdict:** passes when a rate was found, fails when none was. Inconclusive
  when the computer could send no faster, or could itself have caused the loss
  at the next rate, repeats included: the rate is then a lower bound.
- **Not:** a comparison with the rate the device should reach.
- **Standard:** RFC 2544 section 26.1, which allows no loss.

### `rfc2544_latency`

- **Sends:** one stream at the throughput, which it measures first.
- **Measures:** round-trip delay: minimum, mean, maximum, mean deviation and
  percentiles.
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
- **Formula:** the mean over the trials of a search that ends within 1 %.
- **Verdict:** none. RFC 2544 sets no limit. Inconclusive when the computer could
  not send at line rate.
- **Not:** the device's buffer size, which also depends on how fast it forwards.
- **Standard:** RFC 2544 section 26.4, which recommends 50 trials; the default
  is 3.

### `rfc2544_system_recovery`

- **Sends:** one unbroken stream: 110 % of the measured throughput, or line rate
  if that is lower, for 60 seconds, then half of that rate.
- **Measures:** how long the device goes on losing frames after the rate drops.
- **Formula:** send time of the last frame lost − the instant the rate dropped,
  averaged over the trials. It is good to one gap between frames, which
  the result gives, so a shorter recovery reads as about 0.
- **Verdict:** none. RFC 2544 sets no limit.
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
less than 99 % of the target was sent.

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

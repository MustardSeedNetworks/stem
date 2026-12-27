# ADR-0017: A paired session between a test master and a reflector

**Status:** Accepted (2026-12-22, owner). Plan row D-STEM-146, stem#2542.

## Context

The reflector answers any frame that carries a test signature. It does not know
who sent it. That is right for a loopback device, and it is enough for the unicast
tests: a frame costs the network one more frame, sent back where it came from.

Two v1 tests need more:

- **RFC 2889 broadcast forwarding (section 5.10).** The reflector would have to
  answer a broadcast frame. One that did so for anybody would turn one spoofed
  frame into one answer from every reflector on the segment, aimed at an address
  the attacker chose. Two reflectors that answered each other would never stop.
- **A real TCP test (stem#2533).** The reflector would have to accept connections
  and send as fast as it can to whoever asked.

Both are safe only when the reflector acts for one test master it has
authenticated, for a limited time.

## Decision

### Pairing

An administrator turns pairing on at the reflector. It is off by default, and
turning it on needs the password again (ADR-0013), because it opens a port. The
daemon then makes, together:

- a **session certificate**: self-signed, with its own new key;
- a **secret**: 256 random bits.

The **pairing code** is the reflector's address, the certificate's SHA-256
fingerprint and the secret, in one string the administrator copies to the test
master. It is shown once.

**The session listener has its own certificate, not the one the web interface
serves.** A renewed web certificate has a new key, so a pin on it would break at
every renewal, at a time nobody chose. The session certificate changes only when
the pairing code does.

### What is stored, and who can read it

| Where | What | How |
| --- | --- | --- |
| Reflector | session certificate and private key | `session/` in the service data directory, mode 0600, directory 0700, owned by the service account |
| Reflector | the secret | only its SHA-256 hash, in the same directory; 256 random bits need no slow hash |
| Test master | for each paired device: fingerprint, port, secret | `session/devices/` in its data directory, mode 0600, directory 0700 |

Only the service account and root or an administrator of the computer can read
them. The private key and the secret are never logged, returned by the API, or put
in a support bundle. A backup contains them, as it contains the credential key. A
backup restored on a second computer makes two reflectors with one code, so
`stem restore` and the pairing page say so until the code is replaced there.

### Revoking a pairing

- **On the reflector:** "Replace the pairing code" makes a new certificate and
  secret, and "Turn pairing off" deletes both. Either ends a session in progress
  at once, closes the port or restarts it with the new certificate, and leaves
  every copy of the old code useless. Both need an administrator; replacing the
  code also needs the password again.
- **On the test master:** entering a code needs the password too: it decides which
  device the results are about. "Forget pairing" and removing the device both delete
  the stored code, whether or not the reflector can be reached. The
  reflector still accepts the code until it is replaced there, and the page says so.

### When the certificate does not match

The test master compares the certificate with the fingerprint before it sends the
secret. On a mismatch it sends nothing, ends the test in an error, and shows:

> The reflector at 192.0.2.10 is not the one you paired with. Its pairing code was
> replaced, or another device is answering at that address. If you replaced the
> code, pair again with the new one.

It offers no way to continue with the new certificate.

The test master opens the session at the run's peer address, not at the address in
the code. The result is recorded under the peer, so the reflector with this
certificate has to be there. If another device is, nothing is measured.

### The control connection

- TLS 1.3 only, on TCP port 3842 of the reflector, open only while pairing is on.
  Stem's packages open the web port in firewalld when they are installed. They do
  not open this one, because it is off by default, and the daemon has no right to
  change the firewall. The pairing page shows the command that opens it,
  for firewalld (`firewall-cmd --add-port=3842/tcp`) and for ufw (`ufw allow
  3842/tcp`).
- The test master checks the pin, then sends the secret. The reflector compares it
  in constant time.
- **There is no lockout, and no address is slowed down.** The secret is 256 random
  bits, so guessing is hopeless, and either would only give a stranger a way to keep
  the test master out. What a stranger can use up is connections, so those that have
  not given the secret are limited: 256 from one address or IPv6 network, and 1024 in
  all. When an address or network has no place left, its connection that has come the
  least far makes room: first one that has sent nothing, then one that has sent a first
  byte, then one that has finished the TLS handshake, and the oldest of those. When
  there is none left at all, that connection is taken from the network that holds the
  most, and among equals from the IPv6 site (/48) that does. A connection has 2 seconds
  to say anything and 5 to give the secret. One that finished its handshake and has not
  given the secret within a second makes room as if it had sent nothing. Before the
  secret, no more than 16 KB is read from it.
- The test master sends its secret together with the end of its handshake, so a slow
  path does not make it late: from 300 ms away it got in at the first try while
  strangers finished 160 handshakes a second at its own address.
- A test stream is a new connection too. The reflector confirms the one it lets in, and
  the test master tries once more when it was dropped.
- **What remains:** a stranger at the test master's own address, or in its own /64
  network on IPv6, can keep it out by finishing more than about 256 handshakes a second
  without a pause: sooner the farther away the test master is. From 20 ms away it still
  got in every time at 780 a second, and from 100 ms away only 2 times of 8 at 591.
  Strangers elsewhere need about 1,000 handshakes a second, spread over more than 1,024
  IPv4 addresses or IPv6 sites (/48), or over as many networks in the test master's own
  site: then nobody holds more places than it does. Fewer addresses or sites cannot do
  it at any rate. The log has one line a minute for an address that fails.
- One session at a time. A second test master is told that the reflector is in use.
- A test master can also ask how its reflector is: running or not, how fast its link is
  and the operator's rate limit. It is answered only after the certificate and the secret,
  at most ten times a second, and it neither starts a session nor disturbs one. A wrong
  secret is answered and reported as in a session.
- **The answer to a check says how the reflector is set:** its profile, signature filter,
  port and vendor filter, to a test master that knows the secret and to no other. A test
  that it would answer no frame of is not started, and the error names the setting. Only
  what is certain counts: a filter that answers some tests lets every one run, and so
  does a reflector that does not say. The port and the vendor count only when the
  reflector is in the test interface's own network and the check came to it at the
  address it was sent to, because a router may change both. A router that answers ARP
  for the reflector (proxy ARP) is not noticed: its hardware address is then the one the
  reflector sees, and the vendor can be judged wrongly.
- Messages have a length limit and a fixed set of types. An unknown one ends the
  connection.
- The session ends when the test master ends it, when the connection drops, after
  10 seconds without a message (3 in a two-way test, see below), when its agreed duration
  is over, or when the pairing is revoked.

### Limits

The reflector enforces every limit itself; the test master's request is only a
request. A request above a limit is refused with the limit, not trimmed.

- Rate: a limit the operator can set when making the code, kept with the pairing.
  **The default is the line rate.** A lower default would
  quietly make a TCP test measure Stem instead of the path.
- Duration of one session: 1 hour.
- TCP streams: 64.

### TCP test streams

Test data goes over plain TCP, because encryption would make the computer's speed
the result. Each connection starts with a token that the reflector gave out on the
control connection: random, valid once, for 10 seconds, for this session and only
from the test master's address. A connection without a valid one is closed before
anything is sent. Stream data is a fixed pattern and contains nothing of the host.

**What others can do on these connections:**

- **Somebody who has not paired,** a Stem or anything else, can open a connection and
  is closed out without an answer. Between sessions there is no token to guess, and
  during one a guess has a chance of one in 2^128. Such connections count against the
  same limits as any other stranger's, so they do not keep the test's own out. The
  reflector allocates nothing for them but the connection.
- **Somebody on the path** can read the data, which says nothing, and read a token
  only when it has been used. They can delay, drop and break connections, and that is
  the path being bad. The result shows it, with one exception: whoever delays only the
  idle connection makes the baseline too high, and so the buffer delay too low. Nothing
  in the result tells that from a longer path. They can change the data. TCP does not
  notice that, but the test does: the reflector signs its figures with the session's
  key, for that one connection, and they say how many bytes there were. Changed
  figures, or a different number of bytes, end the test in an error. Bytes replaced by
  as many others go unnoticed and do not change the result.
- **The paired test master** can make the reflector send, at the rate it was granted
  and no more, to itself only: a connection has one other end. The echo that measures
  the baseline is held to the same rate. The daemon counts what the reflector sends, and
  ends the session when that passes the rate. A window larger than the reflector's
  operating system allows is not set.

### Broadcast frames

Without a session the reflector answers no broadcast or multicast frame, whatever
its filters say. With one, it answers a broadcast frame only when all of these
hold:

- a session is open, has asked for the broadcast test, and its time is not over;
- the frame carries the broadcast test signature and a tag made with the session's
  key (below);
- its source is the MAC address of the authenticated test master, which must be one
  interface's and not the reflector's own;
- it is not itself an answer: an answer has its own signature, which no reflector
  answers.

It answers once for each frame, by unicast, to the test master. The workers and
the XDP program make this decision separately, because no worker runs when the
XDP program does. One test and one fuzzer give both the same frames and require
the same answers.

**The tags.** A broadcast frame reaches every host on the segment, so a number in it
would prove nothing about its sender. The reflector gives the test master a random
key for each session, inside TLS. With it the test master marks the sequence number
and timestamp of every frame, and the reflector marks its answer to them with another
tag. The answer is unicast, so a host that saw the frame does not learn the answer's
tag. The test master counts an answer once, and only with the right tag, so nobody
can make a lost frame look delivered without passing the frame on. Both tags come
from one SipHash-2-4, cut to five bytes, which is the room there is in the shortest
frame. One forgery in 2^40 has the right tag. Somebody who sends forgeries at 10 Gbps
for a whole minute has a chance of about 0.1 % that one frame of the session counts.

The daemon watches the bytes sent and ends the session when they pass its agreed rate. For
broadcast answers that is the rate over the whole session: they follow what arrives, and the
path may hold frames up and let them go at once. Where the reflector paces its own sending,
a pause saves up one second's worth and no more. The time limit is also in the worker's and
the XDP program's own configuration, so answers end by themselves. If the daemon cannot turn
them off when the session ends, it stops the reflector.

### Two-way test

A two-way test loads both directions at once, at different rates (D-STEM-179). The test
master sends up, and the reflector sends a stream of its own down. That is a new power:
the reflector sends on command, not in answer to a frame. It is held to this:

- **Only in a session**, so only for the paired test master. The request names the most
  that each side sends, the frame size and the length of a trial. The operator's rate limit
  holds for each direction. What is above it is refused, not trimmed.
- **The IP address is always the session's.** No message has a field for an address. The
  reflector sends nothing until a frame of the trial's warm-up arrives from that address
  with the session's mark. It takes the hardware address, the VLAN tag and the UDP port for
  its own frames from this one, so that a router that translates addresses lets them back.
  The mark covers the frame's number, trial and phase, not these three: somebody on the path
  could change them. So the hardware address has to be one interface's, the VLAN and the port
  have to exist, and a frame of another trial or a later phase starts nothing.
- **One trial at a time.** Each has a number that the session has not used before, and
  rates no higher than the request named. Anything else ends the session.
- **Never faster than its own link.** Each trial must fit the link's speed with the preamble
  and the gap of every frame, and with its VLAN tag. Over half duplex both directions share
  the link, so their sum must fit. A link of unknown speed is refused. The daemon looks again
  every second, and ends the session when the link has become too slow.
- **Watched.** The reflector counts the bytes it sends, and the daemon ends the session when
  they pass its agreed rate, as it does in a TCP test.
- **Only while the other end is there.** While it can send, an end stops 3 seconds after the
  last message or frame from the other, and closes the session. The test master sends a
  message once no frame of the reflector's has said for a second that it hears the test
  master: a full link can hold messages up, and TCP then waits longer and longer to repeat
  them. Between its half of a trial and the next trial an end sends no frames, and waits 9
  seconds: a long queue on the path may take several to empty.
- **Until the session ends.** Its end tells the sending to stop, and no other session starts
  before it has. A trial that has not stopped after 5 seconds loses its socket: the check runs
  beside it and does not wait for it. The error is logged and the reflector is stopped. Other
  two-way tests are refused until the trial has really ended. If its socket could not be taken
  away, every session is refused until then, and the reflector does not start. The Reflector
  page says which of the two it is, and that restarting Stem ends it.

Each frame carries its number, its trial and its phase under the mark of the session's key,
and each direction has its own half of the mark. A frame that a loop or a reflector sends
back therefore counts for nobody. Each end counts what arrives and the two compare counts,
so their clocks need not agree.

The frames use UDP port 3843 of the reflector, open only during a trial. The port it
reflects on drops what it does not answer. A firewall on the path has to let UDP 3843
through; the error says so when nothing arrives there. The two computers' own firewalls need
no rule for it: Stem reads the frames before they do. `TestATwoWayTrialNeedsNoOpenPort`
closes the port at both ends and runs a trial (CI, 2026-12-26: 512 bytes, 10 Mbps each way,
2 seconds measured):

| UDP 3843 | Arrived, each way | ICMP refusals, test master / reflector |
| --- | --- | --- |
| Open | 4,700 of 4,700 | 0 / 0 |
| Dropped, as ufw does | 4,700 of 4,700 | 0 / 0 |
| Refused, as firewalld does | 4,700 of 4,700 | 9 / 10 |

Linux is known to send such refusals at most about once a second to each address, after a
short burst. We did not measure that limit. So Stem does not ask anyone to open the port.

A reflector that cannot send refuses the request, and says in a check whether it can. The
test master asks first, and tells its user to update a reflector that cannot. It takes counts
only of a whole trial: without a frame sent or due, or over another time than the trial's,
they are no result. The counts say how many frames the reflector's own computer dropped, or
that it cannot tell. Counts that leave this out are refused: its loss would pass for the
network's.

### What is recorded

Turning pairing on, replacing the code and turning it off go to the audit log with
the administrator's name. Each session logs its start, its end and why, the peer,
and the bytes and frames each way. A refused connection logs `event=auth.forbidden`
with reason `credentials`.

## Threats

| Threat | What stops it |
| --- | --- |
| Somebody without the code uses the reflector | the secret, 256 random bits |
| Somebody answers in the reflector's place | the pinned certificate, checked before the secret is sent |
| A recorded session is replayed | TLS 1.3; each stream token works once, for 10 seconds |
| A spoofed broadcast frame draws answers | no session, no answer; the frame's tag needs the session's key |
| Somebody answers for the reflector, to change the result | the answer's tag needs the session's key, and each answer counts once |
| Answers go on after the session | the time limit in the program itself; the reflector is stopped if it cannot be told |
| The test master names somebody else's address, or a group's | only one interface's address is accepted; an answer is never sent to a group |
| Two reflectors answer each other forever | an answer is never answered |
| The reflector floods the network | rate, duration and stream limits enforced on the reflector |
| Someone at the reflector's own network sees the secret | it is sent only inside TLS |
| Failed guesses are used to keep the test master out | there is no lockout; places are limited for each address, and the connection that has come the least far makes room |
| The reflector is made to send to somebody else | the IP address is the session's own, after a marked frame came from there; no message names an address; the hardware address has to be one interface's |
| The reflector sends too much, or goes on sending | one trial at a time, at agreed rates; the bytes sent and the link are watched; the sending ends 3 seconds after the last sign of the test master; a trial that does not stop loses its socket |
| The parser is attacked before authentication | fixed-size messages, a short deadline, and fuzz tests; the parser is Go |

An attacker on the same segment can still repeat a broadcast frame they saw. The
reflector answers the copy, the test master counts the answer once, and copies enough
to pass the agreed rate end the session: the test then fails with an error, not a
wrong result. If the switch lost the frame on its way to the reflector, a copy sent
at once would count as delivered. No mark can tell a copy from the frame.
Strangers can take most of the places for connections. When that keeps the test master
out is under "The control connection" above.

## Not measured on some computers

`TCP_INFO` gives the round trip and retransmissions a TCP test needs. Linux has it.
Where a computer cannot give a figure, the result says "not measured", and a run
cannot pass a limit on a figure that was not measured.

## Consequences

- RFC 2889 broadcast and the TCP test can be built, and are refused without a
  pairing.
- Stem opens a second listening port, but only when an administrator asks.
- Replacing the code means pairing every test master again. Stem has one code for
  each reflector, not one for each test master; more is not needed for one session
  at a time.
- The unicast tests are unchanged. They need no pairing and work with other
  vendors' equipment.

## One test master and several reflectors

A test master keeps one pairing for each saved device, and a device has at most one.
A reflector needs no change: each has its own code, certificate and limits, and
serves one session at a time.

- **The certificate decides, not the address.** A run finds its device by the peer
  address and UDP port, and then the reflector there must show the certificate the
  device is paired with. A device whose address changes keeps its pairing.
- **One reflector is one device.** A code that another device already has is refused,
  and the refusal names that device.
- **A run keeps to one device.** Its device and pairing are read once, when it
  starts, and its record names both. If the device is removed or paired again during
  the run, the next paired step fails: "The device changed during the run." A new
  address does not change the pairing, and the run goes on at the address it started
  with, where the same certificate is still required. For a run without a paired test
  the device in the record is only the one that was saved at that address when the run
  started: nothing proves that it answered, and it may have been removed since.
- **A pairing does not outlive its device.** Pairing, unpairing and removing hold one
  lock, and a pairing whose device is gone does not hold its reflector. When Stem
  starts it deletes the pairings of devices that are not in the list, but only if there
  is a list and it could be read. "Forget pairing" works for an ID without a device.
- **A pairing that cannot be read is an error, not "not paired".** The Devices page
  says so, and no test uses it.
- **Only a browser session can pair or unpair,** and pairing needs the password too.
  No API token can do either. A token with the run scope can remove a device, and that
  removes its pairing: it takes access away and gives none.

The test master holds the secret of every reflector it drives. Whoever takes over
that computer can use all of them, until each code is replaced on its reflector.

### Later

- **Pairing for the unicast tests, if they are to name the device.** They need no
  session, so a frame that comes back does not prove which reflector sent it.
- **Paired tests in a campaign.** Devices on one test port share its line rate, so
  they are tested one after another.

#!/usr/bin/env python3
"""Run a two-way test, and take a port down in the middle of others, at each end in turn.

usage: sudo scripts/test-two-way-link-loss.py STEM

Two stem programs, each in a network namespace of its own, are joined by a switch in a
third, so that what each end still sends is seen however the other's port is. Neither end
may go on sending for long, and what was measured by then is no result. Linux only.
"""

import select
import socket
import sys
import threading
import time

from two_way_ends import (
    ADDRESS,
    MASTER,
    REFLECTOR,
    STOPS_WITHIN,
    SWITCH,
    TWO_WAY_PORT,
    ends,
    finished,
    inside,
    kept,
    measured,
    run,
)

FRAME = 512
# As in internal/twoway/search.go: rates that held in shorter trials are tried again for this long,
# a trial that shows nothing is repeated up to so often, and each takes so much longer than it measures.
CONFIRMS, REPEATS, AROUND = 60, 3, 13  # s, trials, s
SHORT = 10  # s, for a loss that only the end of the trial tells


class Wire(threading.Thread):
    """When the switch last got a frame of the test from each end."""

    def __init__(self):
        super().__init__(daemon=True)
        self.last, self.count = dict.fromkeys(ADDRESS, 0.0), dict.fromkeys(ADDRESS, 0)
        self.sockets = {}
        with inside(SWITCH):
            for end in ADDRESS:
                all_protocols = socket.ntohs(3)
                port = socket.socket(socket.AF_PACKET, socket.SOCK_RAW, all_protocols)
                port.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, 1 << 20)
                port.bind((end, 0))
                self.sockets[port] = end

    def run(self):
        udp = bytes([socket.IPPROTO_UDP])
        port_number = TWO_WAY_PORT.to_bytes(2)
        while True:
            for port in select.select(list(self.sockets), [], [])[0]:
                try:
                    frame, source = port.recvfrom(64)
                except OSError:  # The port went down.
                    continue
                incoming = source[2] != socket.PACKET_OUTGOING
                # To the reflector's port one way, and from it the other.
                if incoming and frame[23:24] == udp and port_number in (frame[34:36], frame[36:38]):
                    end = self.sockets[port]
                    self.last[end] = time.monotonic()
                    self.count[end] += 1


def begin(master, wire, seconds):
    """Starts a test and returns in its first trial, 2 s after the warm-up."""
    before = dict(wire.count)
    two_way = {"upMbps": 10, "downMbps": 20, "maxLossUpPct": 0, "maxLossDownPct": 0}
    two_way |= {"frameSize": FRAME, "duration": seconds}
    tests = [{"testType": "two_way_throughput", "config": {"twoWay": two_way}}]
    master.call("POST", "/test/start", {"interface": "eth0", "peer": ADDRESS[REFLECTOR], "tests": tests})
    for _ in range(300):
        if all(wire.count[end] > before[end] + 100 for end in ADDRESS):
            time.sleep(4)  # Past the warm-up of 2 s
            return
        time.sleep(0.05)
    step = finished(master)["steps"][0]
    sys.exit(f"no frames both ways on port {TWO_WAY_PORT}: {wire.count}, {step['status']}, {step.get('error')}")


def undisturbed(master, wire):
    """A test that nothing disturbs has figures, so that their absence means something."""
    begin(master, wire, CONFIRMS)
    result = finished(master, (1 + REPEATS) * (CONFIRMS + AROUND))
    good = measured(result) and measured(kept(master)[0])
    print("ok   undisturbed: it has figures" if good else f"FAIL undisturbed: no figures: {result}", flush=True)
    return good


def lose(master, wire, end, away, *want):
    """Takes end's port down for away seconds in the middle of a trial. When neither end may go on
    sending for that long, the test has to end before the port is back, and long before the trial would."""
    long = away > STOPS_WITHIN
    begin(master, wire, CONFIRMS if long else SHORT)
    down = time.monotonic()
    run("ip", "-n", end, "link", "set", "eth0", "down")
    if long:
        result = finished(master, away)
        ended = time.monotonic() - down
    time.sleep(max(0, down + away - time.monotonic()))
    run("ip", "-n", end, "link", "set", "eth0", "up")
    if not long:
        result = finished(master, SHORT + AROUND)
        ended = time.monotonic() - down
    time.sleep(1)
    faults = []
    last = {each: wire.last[each] - down for each in ADDRESS}
    if long:
        faults += [f"{each} still sent after {last[each]:.2f} s" for each in ADDRESS if last[each] > STOPS_WITHIN]
    over = away if long else ended  # The end that heard of nothing may go on until it misses the other.
    if max(last.values()) > over + 0.5:
        faults.append(f"an end still sent after the test had ended: {last}")
    step = result["steps"][0]
    cause = step.get("failure", {}).get("code")
    if cause not in want:
        faults.append(f"the failure is {cause}, want one of {want}")
    record = kept(master)[0]
    if measured(result) or measured(record):
        faults.append(f"it has figures: {result} {record}")
    if step["status"] != "failed" or record["id"] != result["suiteId"]:
        faults.append(f"the step is {step['status']}, and the last run kept is {record['id']}")
    print(
        f"{'FAIL' if faults else 'ok  '} {end}, port down for {away} s: last frames after "
        f"{last[MASTER]:.2f} s (test master) and {last[REFLECTOR]:.2f} s (reflector), "
        f"ended after {ended:.2f} s, {cause}",
        *faults,
        sep="\n     ",
        flush=True,
    )
    return not faults


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    with ends(sys.argv[1]) as (master, _):
        wire = Wire()
        wire.start()
        good = [
            undisturbed(master, wire),
            lose(master, wire, MASTER, 6, "port_off"),
            lose(master, wire, REFLECTOR, 6, "session_lost"),
            # The port is back before the trial ends.
            lose(master, wire, MASTER, 1, "link_lost"),
            # The reflector looks at its link once a second and ends the session if it is
            # gone. Its reason arrives if the link is back in time. A loss between two
            # looks fails the trial at its end.
            lose(master, wire, REFLECTOR, 1, "session_link", "session_lost", "two_way_far_end_failed"),
        ]
        if not all(good):
            sys.exit(1)


if __name__ == "__main__":
    main()

#!/usr/bin/env python3
"""Run a two-way test, and take a port down in the middle of others, at each end in turn.

usage: sudo scripts/test-two-way-link-loss.py STEM

Two stem programs, each in a network namespace of its own, are joined by a switch in a
third, so that what each end still sends is seen however the other's port is. Neither end
may go on sending for long, and what was measured by then is no result. Linux only.
"""

import contextlib
import json
import os
import select
import socket
import ssl
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request

MASTER, REFLECTOR, SWITCH = "stem-ll-master", "stem-ll-reflect", "stem-ll-switch"
ADDRESS = {MASTER: "192.0.2.1", REFLECTOR: "192.0.2.2"}
SESSION_PORT, TWO_WAY_PORT, WEB_PORT = 3842, 3843, 8444
# An end that hears nothing of the other for 3 s stops. The rest is for a slow runner.
STOPS_WITHIN = 3.5
FRAME = 512
NO_CHECK = ssl._create_unverified_context()  # The certificates are made for this run.


def run(*command, **options):
    return subprocess.run(command, check=True, text=True, capture_output=True, **options).stdout


@contextlib.contextmanager
def inside(namespace):
    """Only for this thread: what is opened meanwhile stays in the namespace."""
    with open("/proc/thread-self/ns/net") as home, open("/run/netns/" + namespace) as there:
        os.setns(there.fileno(), os.CLONE_NEWNET)
        try:
            yield
        finally:
            os.setns(home.fileno(), os.CLONE_NEWNET)


class Daemon:
    """One end's stem, and an administrator signed in to it."""

    def __init__(self, stem, folder, namespace):
        self.stem, self.namespace = stem, namespace
        self.folder = os.path.join(folder, namespace)
        os.mkdir(self.folder, 0o700)
        self.environment = os.environ | {
            "STEM_DATA_DIR": self.folder,
            "STEM_TLS_CERTS_DIR": self.folder + "/certs",
            "STEM_API_RATE_LIMIT": "5000",
        }
        self.password = os.urandom(18).hex()
        run(stem, "setup", "--updates", "off", "--password-stdin", input=self.password, env=self.environment)
        with open(self.folder + "/interfaces", "w") as names:
            names.write("eth0\n")
        self.headers = {"Content-Type": "application/json"}
        self.programs = []

    def start(self, name, *command):
        with open(f"{self.folder}/{name}.log", "w") as log:
            self.programs.append(
                subprocess.Popen(
                    ["ip", "netns", "exec", self.namespace, self.stem, *command],
                    env=self.environment,
                    stdout=log,
                    stderr=log,
                )
            )

    def serve(self):
        self.start("web", "web", "-p", str(WEB_PORT), "--interface-policy-file", self.folder + "/interfaces")
        for _ in range(120):
            with contextlib.suppress(OSError):
                self.request("GET", "/health/ready")
                break
            time.sleep(0.25)
        who = {"username": "admin", "password": self.password}
        self.headers["Authorization"] = "Bearer " + self.call("POST", "/auth/login", who)["token"]
        self.headers["X-Csrf-Token"] = self.call("GET", "/auth/csrf-token")["token"]
        step_up = self.call("POST", "/auth/step-up", {"password": self.password})
        self.headers["X-Stem-Step-Up"] = step_up["token"]

    def request(self, method, path, body=None):
        request = urllib.request.Request(
            f"https://127.0.0.1:{WEB_PORT}{path}",
            method=method,
            data=None if body is None else json.dumps(body).encode(),
            headers=self.headers,
        )
        with inside(self.namespace), urllib.request.urlopen(request, context=NO_CHECK, timeout=10) as answer:
            return answer.read()

    def call(self, method, path, body=None):
        try:
            return json.loads(self.request(method, "/api/v1" + path, body))
        except urllib.error.HTTPError as error:
            sys.exit(f"{method} {path}: {error.code} {error.read().decode()}")

    def stop(self):
        for program in self.programs:
            program.terminate()
        for program in self.programs:
            program.wait(20)

    def logs(self):
        for name in sorted(os.listdir(self.folder)):
            if name.endswith(".log"):
                with open(os.path.join(self.folder, name)) as log:
                    kept = [line for line in log if "/api/v1/stats" not in line]
                print(f"--- {self.namespace} {name}", "".join(kept[-60:]), sep="\n")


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


def join():
    """Two ends on one switch. The ends' ports are eth0, and the switch's have the ends' names."""
    run("ip", "netns", "add", SWITCH)
    run("ip", "-n", SWITCH, "link", "add", "switch", "type", "bridge")
    run("ip", "-n", SWITCH, "link", "set", "switch", "up")
    for end, address in ADDRESS.items():
        run("ip", "netns", "add", end)
        run("ip", "-n", end, "link", "add", "eth0", "type", "veth", "peer", "name", end, "netns", SWITCH)
        run("ip", "-n", SWITCH, "link", "set", end, "master", "switch", "up")
        run("ip", "-n", end, "addr", "add", address + "/24", "dev", "eth0")
        run("ip", "-n", end, "link", "set", "lo", "up")
        run("ip", "-n", end, "link", "set", "eth0", "up")


def begin(master, wire):
    """Starts a test and returns in the middle of its first trial."""
    before = dict(wire.count)
    two_way = {"upMbps": 10, "downMbps": 20, "maxLossUpPct": 0, "maxLossDownPct": 0, "frameSize": FRAME, "duration": 10}
    tests = [{"testType": "two_way_throughput", "config": {"twoWay": two_way}}]
    master.call("POST", "/test/start", {"interface": "eth0", "peer": ADDRESS[REFLECTOR], "tests": tests})
    for _ in range(300):
        if all(wire.count[end] > before[end] + 100 for end in ADDRESS):
            time.sleep(4)  # Past the warm-up of 2 s
            return
        time.sleep(0.05)
    step = finished(master)["steps"][0]
    sys.exit(f"no frames both ways on port {TWO_WAY_PORT}: {wire.count}, {step['status']}, {step.get('error')}")


def finished(master):
    for _ in range(600):
        if master.call("GET", "/stats")["testStatus"] not in ("starting", "running"):
            return master.call("GET", "/test/result")
        time.sleep(0.1)
    sys.exit("the test did not end within a minute")


def measured(value):
    """Whether figures or a verdict on them are anywhere in value."""
    if isinstance(value, list):
        return any(map(measured, value))
    if not isinstance(value, dict):
        return False
    return "data" in value or value.get("verdict") in ("pass", "fail") or any(map(measured, value.values()))


def kept(master):
    """The runs of the history, the newest first."""
    return [master.call("GET", "/runs/" + run["id"]) for run in master.call("GET", "/runs")["runs"]]


def undisturbed(master, wire):
    """A test that nothing disturbs has figures, so that their absence means something."""
    begin(master, wire)
    result = finished(master)
    good = measured(result) and measured(kept(master)[0])
    print("ok   undisturbed: it has figures" if good else f"FAIL undisturbed: no figures: {result}", flush=True)
    return good


def lose(master, wire, end, away, *want):
    """Takes end's port down for away seconds in the middle of a test."""
    begin(master, wire)
    down = time.monotonic()
    run("ip", "-n", end, "link", "set", "eth0", "down")
    time.sleep(away)
    run("ip", "-n", end, "link", "set", "eth0", "up")
    result = finished(master)
    ended = time.monotonic() - down
    time.sleep(1)
    faults = []
    last = {each: wire.last[each] - down for each in ADDRESS}
    if away > STOPS_WITHIN:
        faults += [f"{each} still sent after {last[each]:.2f} s" for each in ADDRESS if last[each] > STOPS_WITHIN]
    if wire.last[MASTER] > down + ended + 0.5 or wire.last[REFLECTOR] > down + ended + 0.5:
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
    stem = os.path.abspath(sys.argv[1])
    daemons = []
    good = False
    with tempfile.TemporaryDirectory(prefix="stem-link-loss.") as folder:
        try:
            join()
            daemons = [Daemon(stem, folder, end) for end in (MASTER, REFLECTOR)]
            master, reflector = daemons
            run(stem, "license", "--trial", env=master.environment)
            for daemon in daemons:
                daemon.serve()
            reflector.start("reflect", "reflect", "-i", "eth0")
            for _ in range(120):
                if reflector.call("GET", "/reflector/stats")["running"]:
                    break
                time.sleep(0.25)
            else:
                sys.exit("the reflector did not start within 30 s")
            code = reflector.call("POST", "/reflector/pairing", {"host": ADDRESS[REFLECTOR]})["code"]
            device = {"name": "the other end", "address": ADDRESS[REFLECTOR], "port": SESSION_PORT}
            device = master.call("POST", "/devices", device)
            master.call("PUT", f"/devices/{device['id']}/pairing", {"code": code})
            wire = Wire()
            wire.start()
            good = all(
                [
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
            )
        finally:
            for daemon in daemons:
                daemon.stop()
                if not good:
                    daemon.logs()
            for namespace in (MASTER, REFLECTOR, SWITCH):
                subprocess.run(["ip", "netns", "del", namespace], check=False, stderr=subprocess.DEVNULL)
    sys.exit(not good)


if __name__ == "__main__":
    main()

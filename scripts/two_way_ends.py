"""Two stem programs, each in a network namespace of its own, joined by a switch in a third.

For the tests of the two-way test. Root and Linux only.
"""

import contextlib
import json
import os
import signal
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

MASTER, REFLECTOR, SWITCH = "stem-tw-master", "stem-tw-reflect", "stem-tw-switch"
ADDRESS = {MASTER: "192.0.2.1", REFLECTOR: "192.0.2.2"}
SESSION_PORT, TWO_WAY_PORT, WEB_PORT = 3842, 3843, 8444
# An end that hears nothing of the other for 3 s stops. The rest is for a slow runner.
STOPS_WITHIN = 3.5
SIGNED_IN_FOR = 600  # Stem ends a sign-in after 15 minutes, and the whole set takes longer.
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
        self.sign_in()

    def sign_in(self):
        self.signs_in_again = time.monotonic() + SIGNED_IN_FOR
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
        if time.monotonic() > self.signs_in_again:
            self.sign_in()
        try:
            return json.loads(self.request(method, "/api/v1" + path, body) or "null")
        except urllib.error.HTTPError as error:
            sys.exit(f"{method} {path}: {error.code} {error.read().decode()}")

    def stop(self, how=signal.SIGTERM):
        for program in self.programs:
            program.send_signal(how)
        for program in self.programs:
            program.wait(20)
        self.programs = []

    def logs(self):
        for name in sorted(os.listdir(self.folder)):
            if name.endswith(".log"):
                with open(os.path.join(self.folder, name)) as log:
                    kept = [line for line in log if "/api/v1/stats" not in line]
                print(f"--- {self.namespace} {name}", "".join(kept[-60:]), sep="\n")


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


def finished(master, within=60):
    for _ in range(within * 10):
        if master.call("GET", "/stats")["testStatus"] not in ("starting", "running"):
            return master.call("GET", "/test/result")
        time.sleep(0.1)
    sys.exit(f"the test did not end within {within} s")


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


@contextlib.contextmanager
def ends(stem):
    """The test master and the reflector, running and paired. They go again at the end.

    Leave with sys.exit to have their logs printed.
    """
    stem, daemons, good = os.path.abspath(stem), [], False
    with tempfile.TemporaryDirectory(prefix="stem-two-way.") as folder:
        try:
            join()
            daemons = [Daemon(stem, folder, end) for end in (MASTER, REFLECTOR)]
            master, reflector = daemons
            run(stem, "license", "--trial", env=master.environment)
            for daemon in daemons:
                daemon.serve()
            reflect(reflector)
            code = reflector.call("POST", "/reflector/pairing", {"host": ADDRESS[REFLECTOR]})["code"]
            device = {"name": "the other end", "address": ADDRESS[REFLECTOR], "port": SESSION_PORT}
            device = master.call("POST", "/devices", device)
            master.call("PUT", f"/devices/{device['id']}/pairing", {"code": code})
            yield master, reflector
            good = True
        finally:
            for daemon in daemons:
                daemon.stop()
                if not good:
                    daemon.logs()
            for namespace in (MASTER, REFLECTOR, SWITCH):
                subprocess.run(["ip", "netns", "del", namespace], check=False, stderr=subprocess.DEVNULL)


def reflect(reflector):
    reflector.start("reflect", "reflect", "-i", "eth0")
    for _ in range(120):
        if reflector.call("GET", "/reflector/stats")["running"]:
            return
        time.sleep(0.25)
    sys.exit("the reflector did not start within 30 s")

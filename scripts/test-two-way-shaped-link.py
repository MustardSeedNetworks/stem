#!/usr/bin/env python3
"""Measure links whose limit and loss are known with the two-way test.

usage: sudo scripts/test-two-way-shaped-link.py STEM PART

PART is a name in PARTS below. Each case is in one of them, and CI runs each in its own job.

Two stem programs are joined by a switch whose ports limit the rate or lose frames, each
direction by itself. The test has to find what was set, and the switch's own counters are
the second source. Then a direction is cut, each end is killed, and the pairing is taken
away. Linux only.
"""

import contextlib
import json
import math
import pathlib
import signal
import sys
import time
import urllib.error

from two_way_ends import (
    ADDRESS,
    MASTER,
    REFLECTOR,
    STOPS_WITHIN,
    SWITCH,
    ends,
    finished,
    kept,
    measured,
    reflect,
    run,
)

FRAME, SECONDS = 1514 + 4, 5  # Rates are of whole frames with their check sequence.
CONFIRMS = 60  # As in internal/twoway/search.go: a result rests on a trial that is at least this long.
GAP = 20  # The preamble and the gap between frames, which take the line's time too.
LINE = {"up": 20, "down": 100}  # Mbps
MORE, LESS = {"up": 25, "down": 110}, {"up": 18, "down": 90}
# The switch's port towards the end that receives the direction.
PORT = {"up": REFLECTOR, "down": MASTER}
# The limiter lets BURST frames through at once and keeps QUEUE more waiting.
BURST, QUEUE = 4, 8
# As in internal/twoway/search.go: the search ends this close to the lowest rate that failed.
RESOLUTION, FEWEST = 0.001, 10
# The most that a run may leave unnoticed on this link, in percent of the rate. An idle one needs 0.13.
UNNOTICED = 0.5
MIN_SENT = 0.99
TRIAL_PORT = 3843  # The reflector's, for the frames of a two-way test
OFFLOADS = ("tcp-segmentation-offload", "generic-segmentation-offload", "generic-receive-offload")

faults = []


def expect(good, what):
    print("  ok  " if good else "  FAIL", what, flush=True)
    if not good:
        faults.append(what)


def whole_frames():
    """No port may hand over several frames as one: the switch would limit and count them as one."""
    ports = [(end, "eth0") for end in ADDRESS] + [(SWITCH, end) for end in ADDRESS]
    for namespace, port in ports:
        ethtool = ("ip", "netns", "exec", namespace, "ethtool")
        run(*ethtool, "-K", port, "tso", "off", "gso", "off", "gro", "off")
        features = run(*ethtool, "-k", port).splitlines()
        on = [line for line in features if line.startswith(OFFLOADS) and ": off" not in line]
        expect(not on, f"{namespace} {port} takes every frame by itself {on or ''}")


def shape(way, *discipline):
    """Makes the switch treat the frames of a direction so, and its counters begin at 0."""
    port = ("dev", PORT[way], "root")
    run("tc", "-n", SWITCH, "qdisc", "replace", *port, "handle", "1:", "pfifo", "limit", "1000")
    if discipline:
        run("tc", "-n", SWITCH, "qdisc", "replace", *port, "handle", "2:", *discipline)


def limit(way, mbps, queue=QUEUE):
    # The kernel counts a frame without its check sequence; the overhead is that and the gap.
    line_frame, kernel_frame = FRAME + GAP, FRAME - 4
    shape(
        way,
        *("tbf", "rate", f"{mbps}mbit", "overhead", str(line_frame - kernel_frame), "linklayer", "ethernet"),
        *("burst", str(BURST * line_frame), "limit", str(queue * kernel_frame)),
    )
    if queue != QUEUE:
        # Without it the sender's port would stop taking frames while this queue is full.
        port = ("dev", PORT[way], "parent", "2:1", "handle", "3:")
        run("tc", "-n", SWITCH, "qdisc", "replace", *port, "netem", "delay", "1us", "limit", str(queue))


def counters(way):
    return json.loads(run("tc", "-n", SWITCH, "-s", "-j", "qdisc", "show", "dev", PORT[way]))[0]


def arrived(end):
    """Frames that the switch had from end."""
    link = json.loads(run("ip", "-n", SWITCH, "-s", "-j", "link", "show", "dev", end))
    return link[0]["stats64"]["rx"]["packets"]


def start(master, up, down, loss_up=0, loss_down=0):
    two_way = {"upMbps": up, "downMbps": down, "maxLossUpPct": loss_up, "maxLossDownPct": loss_down}
    two_way |= {"frameSize": FRAME, "duration": SECONDS}
    tests = [{"testType": "two_way_throughput", "config": {"twoWay": two_way}}]
    return {"interface": "eth0", "peer": ADDRESS[REFLECTOR], "tests": tests}


def measure(master, *asked):
    """The verdict of a test, and its figures."""
    master.call("POST", "/test/start", start(master, *asked))
    step = finished(master, 3600)["steps"][0]
    result = step.get("result", {})
    if "data" not in result:
        sys.exit(f"no figures: {step}")
    verdict, data = result.get("verdict"), result["data"]
    print(f"  {verdict} after {data['trials']} trials", json.dumps(data), flush=True)
    return verdict, data


def loaded(data):
    """Both directions were sent at the rates asked, together, by what the switch counted too."""
    for way in PORT:
        asked, seen = data[way]["asked"], counters(way)
        sent = asked["sentMbps"]
        expect(sent >= MIN_SENT * asked["mbps"], f"{way}: {sent:.2f} of {asked['mbps']} Mbps were sent")
        passed = seen["packets"]
        expect(passed >= asked["received"], f"{way}: the switch passed {passed} on, {asked['received']} arrived")
        lost, dropped = asked["lost"], seen["drops"]
        expect(dropped >= lost, f"{way}: the switch dropped {dropped}, the test says {lost}")


def rests_on_a_long_trial(data):
    trials = [data[way].get("held") for way in PORT]
    seconds = [trial["seconds"] if trial else None for trial in trials]
    expect(seconds == [CONFIRMS] * 2, f"the result rests on trials of {seconds} s")
    noticed = data.get("noticedPct", math.inf)
    expect(noticed <= UNNOTICED, f"it could notice a rate that is {noticed:.2f} % too high")


def most_unseen(data, mbps):
    """The highest rate on a limit of mbps that this run cannot tell from one that fits. The limiter lets
    its burst through before anything has to wait, which makes the line through the delays flatter."""
    burst = BURST * (FRAME + GAP) * 8 / 1e6 / mbps
    return mbps * FRAME / (FRAME + GAP) * (1 + data.get("noticedPct", 0) / 100 + 2 * burst / CONFIRMS)


def finds_the_limits(master, line, asked, queue=QUEUE):
    """line and asked are Mbps each way. More is asked for than the line carries, in one way at least."""
    print(f"limits {line}, asked for {asked}, {queue} frames may wait", flush=True)
    for way, mbps in line.items():
        limit(way, mbps, queue)
    verdict, data = measure(master, asked["up"], asked["down"])
    expect(verdict == "fail", f"the verdict is {verdict}")
    expect(not data["sharedCapacity"], "the directions do not share anything")
    loaded(data)
    rests_on_a_long_trial(data)
    for way, mbps in line.items():
        course, carries = data[way], mbps * FRAME / (FRAME + GAP)
        fits = asked[way] <= carries
        expect(course["loss"]["state"] == ("met" if fits else "notMet"), f"{way}: {course['loss']} at the rate asked")
        step = max(asked[way] * RESOLUTION, FEWEST * FRAME * 8 / SECONDS / 1e6)
        held = course.get("held")
        if not held:
            expect(False, f"{way}: no rate was found")
            continue
        least, most = min(asked[way], carries - step), most_unseen(data, mbps)
        expect(least <= held["mbps"], f"{way}: held at {held['mbps']:.3f}, at least {least:.3f} Mbps")
        expect(held["mbps"] <= most, f"{way}: held at {held['mbps']:.3f}, at most {most:.3f} Mbps")


def finds_what_a_queue_hides(master, way, share):
    """share more is asked for than the line carries. The queue holds all of that, so nothing is lost,
    but every frame comes later than the one before. A short trial misses it when it is little."""
    mbps, other = 1, "down" if way == "up" else "up"
    print(f"{100 * share:g} % too much {way}, all of it in a queue", flush=True)
    limit(way, mbps, 400)
    limit(other, 100)
    carries = mbps * FRAME / (FRAME + GAP)
    asked = {way: carries * (1 + share), other: 10}
    verdict, data = measure(master, asked["up"], asked["down"])
    course = data[way]
    expect(verdict == "fail", f"the verdict is {verdict}")
    expect(course["asked"]["lost"] == 0 and course["loss"]["state"] == "met", f"{way}: nothing is lost")
    rests_on_a_long_trial(data)
    expect(course.get("slowed"), f"{way}: the frames came {course['asked']['delayGrowthMs']} ms later and later")
    expect(not data[other].get("slowed"), f"{other}: {data[other]['asked']['delayGrowthMs']} ms, not slowed")
    held, step = (
        (course.get("held") or {}).get("mbps", 0),
        max(asked[way] * RESOLUTION, FEWEST * FRAME * 8 / SECONDS / 1e6),
    )
    least, most = carries - step, most_unseen(data, mbps)
    expect(least <= held <= most, f"{way}: held at {held:.3f}, between {least:.3f} and {most:.3f} Mbps")


def passes_below_them(master, line, asked):
    print(f"limits {line}, asked for {asked}", flush=True)
    for way, mbps in line.items():
        limit(way, mbps)
    verdict, data = measure(master, asked["up"], asked["down"])
    expect(verdict == "pass", f"the verdict is {verdict}")
    loaded(data)
    rests_on_a_long_trial(data)
    for way in PORT:
        expect(data[way]["asked"]["lost"] == 0, f"{way}: {data[way]['asked']['lost']} lost")


def passes_a_long_way(master):
    """Frames and messages take 0.3 s each way, as over a satellite."""
    print("a long way", flush=True)
    for way in PORT:
        shape(way, "netem", "delay", "300ms", "limit", "10000")
    verdict, data = measure(master, 10, 10)
    expect(verdict == "pass" and data["trials"] == 2, f"the verdict is {verdict} after {data['trials']} trials")


def shows_the_loss(master, up, down, allowed):
    """allowed is what may be lost each way. The test fails if one direction loses more."""
    lost, allowed = {"up": up, "down": down}, {"up": allowed[0], "down": allowed[1]}
    print(f"{up} % lost up and {down} % down, {allowed} allowed", flush=True)
    for way, share in lost.items():
        shape(way, *(("netem", "loss", f"{share}%", "limit", "10000") if share else ()))
    verdict, data = measure(master, 10, 10, allowed["up"], allowed["down"])
    good = {way: lost[way] <= allowed[way] for way in lost}
    want = "pass" if all(good.values()) else "fail"
    expect(verdict == want, f"the verdict is {verdict}, want {want}")
    loaded(data)
    for way, percent in lost.items():
        course = data[way]
        state = "met" if good[way] else "notMet"
        expect(course["loss"]["state"] == state, f"{way}: the loss is {course['loss']['state']}, want {state}")
        asked, share = course["asked"], percent / 100
        # Five standard deviations of a loss by chance.
        chance = 500 * math.sqrt(share * (1 - share) / asked["sent"])
        near = abs(asked["lossPct"] - percent) <= chance
        expect(near, f"{way}: {asked['lossPct']:.2f} % lost, want {percent} within {chance:.2f}")


def overload(master):
    """Fills the line in both directions with more than it carries, and returns in the middle of it."""
    for way, mbps in LINE.items():
        limit(way, mbps)
    before = {end: arrived(end) for end in ADDRESS}
    master.call("POST", "/test/start", start(master, *MORE.values()))
    for _ in range(300):
        if all(arrived(end) > before[end] + 8000 for end in ADDRESS):
            return
        time.sleep(0.05)
    sys.exit("no frames both ways")


def free(reflector):
    """The reflector takes one session at a time. After its half of a trial it waits up to 9 s for a
    test master that a cut link has silenced, and refuses the next test until then."""
    began = time.monotonic()
    while (pairing := reflector.call("GET", "/reflector/pairing")).get("session") or pairing.get("twoWay"):
        if time.monotonic() - began > 12:
            expect(False, "the reflector still has a session after 12 s")
            return
        time.sleep(0.1)
    if (waited := time.monotonic() - began) > 0.1:
        print(f"  the reflector's session lasted {waited:.1f} s longer", flush=True)


def silent(end, why):
    before = arrived(end)
    time.sleep(1)
    frames = arrived(end) - before
    expect(frames < 20, f"{frames} frames came from {end} in the second after {why}")


def failed(master, code=None):
    step = finished(master)["steps"][0]
    print("  ", step.get("status"), step.get("failure"), step.get("error"), flush=True)
    expect(step["status"] == "failed" and not measured(step), "the test failed, without figures")
    if code:
        found = step.get("failure", {}).get("code")
        expect(found == code, f"the reason is {found}, want {code}")


def blocked(master, way, up, begun=False):
    """The trial's frames of one direction reach a port where nobody waits, and nothing else changes: they
    still take their share of the line. up is what the master sends, in Mbps. begun is in the middle of a trial."""
    when = "from the middle of a trial on" if begun else "from the start"
    print(f"no frames get through {way} {when}, and {up} Mbps are sent on {LINE['up']}", flush=True)
    for each, mbps in LINE.items():
        limit(each, mbps)
    sender, side = (MASTER, "dst_port") if way == "up" else (REFLECTOR, "src_port")
    port = ("dev", sender)
    match = ("protocol", "ip", "flower", "ip_proto", "udp", side, str(TRIAL_PORT))
    elsewhere = ("action", "pedit", "ex", "munge", "udp", "dport", "set", "9")
    run("tc", "-n", SWITCH, "qdisc", "add", *port, "ingress")
    try:
        if not begun:
            run("tc", "-n", SWITCH, "filter", "add", *port, "ingress", *match, *elsewhere)
        before = arrived(MASTER)
        master.call("POST", "/test/start", start(master, up, LESS["down"]))
        for _ in range(300):
            if arrived(MASTER) > before + 1000:
                break
            time.sleep(0.05)
        else:
            sys.exit("the test master sent no frames")
        if begun:
            run("tc", "-n", SWITCH, "filter", "add", *port, "ingress", *match, *elsewhere)
        else:
            time.sleep(STOPS_WITHIN)
            silent(MASTER, f"{STOPS_WITHIN} s without an answer")
        failed(master, "two_way_not_reached" if way == "up" else "two_way_none_back")
    finally:
        run("tc", "-n", SWITCH, "qdisc", "del", *port, "ingress")


def deaf(master, way):
    """Nothing gets through in one direction any more. The end that hears nothing stops by itself."""
    print(f"{way} is cut in the middle of an overloaded trial", flush=True)
    overload(master)
    shape(way, "netem", "loss", "100%", "limit", "10000")
    time.sleep(STOPS_WITHIN)
    silent(PORT[way], f"{STOPS_WITHIN} s")
    # The other end may still hear it for as long.
    time.sleep(STOPS_WITHIN - 1)
    for end in ADDRESS:
        silent(end, f"{2 * STOPS_WITHIN} s")
    failed(master)


def killed(master, daemons, end):
    """Kills the program of one end in the middle of a trial. The other has to stop by itself."""
    print(f"{end} is killed in the middle of an overloaded trial", flush=True)
    runs = len(kept(master))
    overload(master)
    daemons[end].stop(signal.SIGKILL)
    time.sleep(STOPS_WITHIN)
    silent(MASTER if end == REFLECTOR else REFLECTOR, f"{STOPS_WITHIN} s")
    if end == REFLECTOR:
        failed(master)
    daemons[end].serve()
    if end == REFLECTOR:
        reflect(daemons[end])
    every = kept(master)
    new = every[: len(every) - runs]
    expect(not measured(new), f"the history has {len(new)} new run, without figures")


def refuses_an_unpaired_peer(master, reflector):
    """First the reflector no longer knows the master, then the master has no pairing."""
    before = arrived(MASTER), arrived(REFLECTOR)
    reflector.call("DELETE", "/reflector/pairing")
    for which in ("the reflector ended the pairing", "the test master has no pairing"):
        print(which, flush=True)
        reason = None
        try:
            master.request("POST", "/api/v1/test/start", start(master, 10, 10))
        except urllib.error.HTTPError as error:
            reason = f"{error.code} {error.read().decode()}"
        else:
            step = finished(master)["steps"][0]
            expect(step["status"] == "failed" and not measured(step), "the test failed, without figures")
            reason = step.get("failure") or step.get("error")
        expect(bool(reason), f"refused: {reason}")
        for device in master.call("GET", "/devices")["devices"]:
            master.call("DELETE", f"/devices/{device['id']}/pairing")
    sent = arrived(MASTER) - before[0], arrived(REFLECTOR) - before[1]
    expect(max(sent) < 300, f"{sent} frames went over the link, a trial has thousands")


def is_of_this_commit(stem):
    """An older program would prove nothing about the commit that is checked out."""
    head, version = run("git", "log", "-1", "--format=%H %s").strip(), run(stem, "version").strip()
    print(f"checked out: {head}\nthe program: {version}", flush=True)
    if head[:7] not in version:
        sys.exit("the program was not built from this commit")


def interrupts(master, reflector):
    """Everything that ends a test early, and last what keeps one from starting."""
    daemons = {MASTER: master, REFLECTOR: reflector}
    for way in PORT:
        for up in (LESS["up"], MORE["up"]):
            yield blocked, way, up
    yield blocked, "up", LESS["up"], True
    for way in PORT:
        yield deaf, way
    for end in (REFLECTOR, MASTER):
        yield killed, daemons, end
    yield refuses_an_unpaired_peer, reflector


# The cases by name. "interruptions" needs both ends and stands for itself.
INTERRUPTIONS = "interruptions"
CASES = {
    "below the limits": (passes_below_them, LINE, LESS),
    "a queue up": (finds_what_a_queue_hides, "up", 0.03),
    INTERRUPTIONS: (interrupts,),
    "a queue down": (finds_what_a_queue_hides, "down", 0.03),
    "a queue that fills slowly": (finds_what_a_queue_hides, "up", 0.005),
    "a long way": (passes_a_long_way,),
    "loss that is allowed": (shows_the_loss, 1, 3, (3, 6)),
    "far too much up": (finds_the_limits, {"up": 1, "down": 100}, {"up": 100, "down": 10}),
    "far too much down": (finds_the_limits, {"up": 100, "down": 1}, {"up": 10, "down": 100}),
    # The queue is full before the measured part, so the loss shows it.
    "a little too much": (finds_the_limits, LINE, {way: mbps * 1.02 for way, mbps in LINE.items()}),
    "too much both ways": (finds_the_limits, LINE, MORE),
    # At 1 Mbps this queue takes 5 seconds to empty.
    "a long queue up": (finds_the_limits, {"up": 1, "down": 100}, {"up": 100, "down": 10}, 400),
    "a long queue down": (finds_the_limits, {"up": 100, "down": 1}, {"up": 10, "down": 100}, 400),
    "loss up": (shows_the_loss, 1, 0, (0.1, 0)),
    "loss down": (shows_the_loss, 0, 1, (0, 0.1)),
}
# What each job runs. The first is for every change, and the night runs all. The night's cases are
# shared out by their time, about 22 minutes for each part.
WORKFLOW = pathlib.Path(__file__).parent.parent / ".github/workflows/ci.yml"
PARTS = {
    "change": ["below the limits", "a queue up", INTERRUPTIONS],
    "night-1": [
        "a queue down",
        "a queue that fills slowly",
        "a long queue up",
        "far too much up",
        "far too much down",
    ],
    "night-2": ["a little too much", "too much both ways", "a long queue down"],
    "night-3": ["loss up", "loss down", "loss that is allowed", "a long way"],
}


def cases_of(part):
    """The names of the part's cases, once every case is in exactly one part and CI runs every part."""
    placed = [name for names in PARTS.values() for name in names]
    if sorted(placed) != sorted(CASES):
        wrong = {name for name in {*placed, *CASES} if placed.count(name) != 1 or name not in CASES}
        sys.exit(f"not in exactly one part: {sorted(wrong)}")
    if part not in PARTS:
        sys.exit(f"no part {part!r}, only {', '.join(PARTS)}")
    if f"'{json.dumps(list(PARTS))}'" not in WORKFLOW.read_text():
        sys.exit(f"{WORKFLOW} does not run exactly the parts {', '.join(PARTS)}")
    return PARTS[part]


def main():
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    names = cases_of(sys.argv[2])
    is_of_this_commit(sys.argv[1])
    with ends(sys.argv[1]) as (master, reflector):
        whole_frames()

        def case(what, *args):
            """A case that cannot go on doesn't keep the others from running."""
            try:
                free(reflector)
                what(master, *args)
            except SystemExit as error:
                expect(False, f"{what.__name__} {args}: {error}")
                with contextlib.suppress(SystemExit, OSError):  # It may be over, or the program gone.
                    master.call("POST", "/test/stop")
                time.sleep(2 * STOPS_WITHIN)

        for name in names:
            began = time.monotonic()
            print(f"== {name}", flush=True)
            if name == INTERRUPTIONS:
                for each in interrupts(master, reflector):
                    case(*each)
            else:
                case(*CASES[name])
            print(f"== {name} took {time.monotonic() - began:.0f} s", flush=True)
        if faults:
            sys.exit("\n".join(["FAILED:", *faults]))


if __name__ == "__main__":
    main()

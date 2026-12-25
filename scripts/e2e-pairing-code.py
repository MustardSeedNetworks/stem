#!/usr/bin/env python3
"""Make a pairing code on the stem daemon at 127.0.0.1:8444 and print it.

usage: e2e-pairing-code.py PASSWORD_FILE HOST

HOST is the address that a test master reaches the daemon's reflector at. The
daemon has to be one started for the tests: its certificate is not checked.
"""

import json
import ssl
import sys
import urllib.request

context = ssl._create_unverified_context()
headers = {"Content-Type": "application/json"}


def call(method, path, body=None):
    request = urllib.request.Request(
        "https://127.0.0.1:8444" + path,
        method=method,
        data=None if body is None else json.dumps(body).encode(),
        headers=headers,
    )
    with urllib.request.urlopen(request, context=context) as answer:
        return json.load(answer)


if len(sys.argv) != 3:
    sys.exit("usage: e2e-pairing-code.py PASSWORD_FILE HOST")
with open(sys.argv[1], encoding="utf-8") as f:
    password = f.read().strip()
login = call("POST", "/api/v1/auth/login", {"username": "admin", "password": password})
headers["Authorization"] = "Bearer " + login["token"]
headers["X-Csrf-Token"] = call("GET", "/api/v1/auth/csrf-token")["token"]
headers["X-Stem-Step-Up"] = call(
    "POST", "/api/v1/auth/step-up", {"password": password}
)["token"]
print(call("POST", "/api/v1/reflector/pairing", {"host": sys.argv[2]})["code"])

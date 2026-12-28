# Stem - Deployment Guide

**Version**: v0.2.3+
**Last Updated**: 2026-01-06

---

## Table of Contents

1. [Prerequisites](#prerequisites)
2. [Installation](#installation)
3. [Configuration](#configuration)
4. [Running Stem](#running-stem)
5. [Production Deployment](#production-deployment)
6. [Commands That Need Root](#commands-that-need-root)
7. [Monitoring](#monitoring)
8. [Troubleshooting](#troubleshooting)

---

## Prerequisites

### Hardware Requirements

| Component | Minimum | Recommended |
| ----------- | --------- | ------------- |
| CPU | 2 cores | 4+ cores |
| RAM | 4 GB | 8+ GB |
| Storage | 1 GB | 10+ GB |
| Network | 1 Gbps NIC | 10+ Gbps NIC |

### Software Requirements

| Software | Version | Notes |
| ---------- | --------- | ------- |
| Linux | Kernel 5.9+ | Required for the XDP packet path; older kernels reflect with AF_PACKET |
| macOS | 12+ (Apple Silicon) | Runs as a launchd daemon; no dataplane |
| Go | 1.27.5 | For building from source |
| Node.js | 26.13.1 | For building WebUI |

### Network Requirements

- Network interface with promiscuous mode support
- Raw-socket access for test traffic: the packages grant it to the `stem` service account, so the
  service does not run as root (a source build run by hand needs root or `setcap`)
- Firewall rules on the path allowing UDP traffic for testing: to the reflector's port 3842, and back
  to port 12345 on this computer. If another program or a second test has port 12345, a test
  uses a free port instead, so a rule that names 12345 stops it
- For paired tests, also TCP 3842 to the reflector. For two-way tests, UDP 3843 as well, to the
  reflector and back, on every firewall on the path. The firewalls of the two computers need no
  rule for UDP 3843

---

## Installation

### Option 1: Signed package from a GitHub release

Every tag publishes a macOS .pkg, a Windows .msi, .deb, .rpm, Linux/macOS tarballs and Windows zips to
[the releases page](https://github.com/MustardSeedNetworks/stem/releases),
each with a cosign bundle, an SBOM and a SLSA provenance attestation. Asset
names carry the version, so pin one rather than using `latest/download`.

Supported Linux systems: Ubuntu 24.04 LTS or later, Debian 13 or later, RHEL 10
and its rebuilds (Rocky, AlmaLinux), and the Fedora releases that Fedora still
supports; x86_64 and ARM64.

```bash
VERSION=0.24.63   # or the tag you want

# Debian/Ubuntu (arm64: stem_${VERSION}_arm64.deb)
curl -LO https://github.com/MustardSeedNetworks/stem/releases/download/v${VERSION}/stem_${VERSION}_amd64.deb
sudo dpkg -i stem_${VERSION}_amd64.deb

# RHEL/Fedora (arm64: stem-${VERSION}-1.aarch64.rpm)
curl -LO https://github.com/MustardSeedNetworks/stem/releases/download/v${VERSION}/stem-${VERSION}-1.x86_64.rpm
sudo dnf install ./stem-${VERSION}-1.x86_64.rpm

# Portable tarball (linux-amd64, linux-arm64, darwin-arm64)
curl -LO https://github.com/MustardSeedNetworks/stem/releases/download/v${VERSION}/stem-${VERSION}-linux-amd64.tar.gz

# macOS (Apple silicon only, arm64): the .pkg, signed and notarized; double-click it.
# See "launchd Service (macOS)" below
curl -LO https://github.com/MustardSeedNetworks/stem/releases/download/v${VERSION}/stem-${VERSION}-darwin-arm64.pkg

# macOS alternative: the tarball carries install.sh, upgrade.sh and uninstall.sh
curl -LO https://github.com/MustardSeedNetworks/stem/releases/download/v${VERSION}/stem-${VERSION}-darwin-arm64.tar.gz
mkdir stem-${VERSION} && tar xzf stem-${VERSION}-darwin-arm64.tar.gz -C stem-${VERSION} && cd stem-${VERSION}
sudo ./install.sh

# Verify installation
stem version
```

To confirm the service answering on a host is that release, run
`make deploy-validate HOST=<host> RELEASE=v${VERSION}` from a stem checkout
with the tag fetched. It checks `/__version` for the release's version and
commit and a non-empty `uiBuildHash`, and fails on any other build.

### Option 2: Build from Source

```bash
# Clone repository
git clone https://github.com/MustardSeedNetworks/stem.git
cd stem

# Build UI
cd ui && npm ci && npm run build && cd ..

# Build binary
make build

# Install
sudo cp bin/stem /usr/local/bin/
```

---

## Configuration

### First-Run Setup

A fresh install has no credentials, and nothing sets them from the
environment. The service starts unclaimed and writes a one-time setup code to
`setup/setup-code` in its data directory (mode 0600 in a 0700 directory,
readable only by the service user); the startup log names the file. Open
`https://<host>:8444`: the setup page asks for that code, then for the name
of the administrator account (`admin` unless you change it; 1 to 64
characters, no spaces) and its password. The installers fill the code in for
you: the `.deb` and `.rpm` print the setup link, code included, and the macOS
`.pkg` and the Windows `.msi` open it in the browser of the user at the console.
Later, `sudo stem setup link` prints it again (exit 3 once the account exists),
or read the code on the host, for example
`sudo cat /var/lib/stem/setup/setup-code`. A code works once and for 15
minutes; the setup page shows the command for this host and when the code
stops working, and reloading the page after that writes a new one. The page
does not suggest a password: let the browser's password manager generate one,
or use `stem setup --generate-password` below. The next step asks whether Stem
checks for updates (see Updates below); creating the account saves that
choice and signs you in. Two optional steps follow: an authenticator app or a
passkey as a second sign-in factor, and the role this Stem runs as (Test
Master or Reflector; the header's role switch changes it later). Once setup completes, the
unauthenticated setup status says only that setup is done, not the
administrator's name. Until setup completes every login is refused. The account is kept in an encrypted
credential store, the `auth/` directory of the data directory
(`credentials.sealed` and the key that opens it, `credential.key`, both mode
0600 on Linux and macOS): the Argon2id password hash, and any TOTP secret and
passkeys enrolled later, so they survive restarts and upgrades.

For a headless or scripted install, set the account up from the command line
instead, with the service stopped:

```bash
sudo systemctl stop stem
sudo stem setup --generate-password      # prints a random password once
# or: sudo stem setup --password-stdin < /root/stem-admin-password
sudo systemctl start stem
```

`stem setup` takes the lock the daemon holds, so it refuses while the service
runs; run as root, it writes as the account that owns the data directory, so
the service can read the store. `--username NAME` picks a name other than
`admin`, under the same rule as the setup page. `--updates off` is the setup
page's air-gapped choice: the install never looks for updates (the default,
`on`, checks and notifies). The password must pass the same policy as the setup page. A daemon
that is already set up is refused: reset a forgotten password with recovery.

On Windows, run it in PowerShell opened as administrator:

```powershell
Stop-Service Stem
stem setup --generate-password
Start-Service Stem
```

Whatever account runs it, the files `stem setup`, `stem license` and `stem
update` write in `C:\ProgramData\stem` grant access to SYSTEM and
Administrators only, which is all the `LocalSystem` service accepts at start.

Password recovery replaces the password and removes the TOTP secret and every
passkey in one write, and ends every session: the operator signs in with the
new password and enrols the factors again. Create the trigger file
`recovery/recover` in the data directory (`sudo touch
/var/lib/stem/recovery/recover`), load the sign-in page, read the token from
`recovery/recovery-token`, and enter it with the new password within 15
minutes.

| Platform | Data directory |
| ---------- | ------------- |
| Linux `.deb` / `.rpm` | `/var/lib/stem` |
| macOS `.pkg` / tarball (`install.sh`) | `/usr/local/stem` |
| Windows `.msi` | `C:\ProgramData\stem` |

On Windows, a link (symbolic link or junction) inside the data folder isn't
supported: the service doesn't start with one, and an update is refused.

The license state (`.license`) lives in the same directory, so the daemon and
`stem license` agree on it; `STEM_DATA_DIR` moves both. With no daemon running,
`stem license` writes the file itself as the account that owns the directory,
so the service can read it: run it as root (it then becomes that account for the
write, and refuses a link at the license path) or as that account. Any other user is refused with
"run as root or as the stem user". On macOS the directory is root's, and on
Windows the directory's access list already limits it to SYSTEM and
Administrators, so no ownership change is made there.

A credential store that exists but cannot be read, fails authentication or has
lost its key is a start failure, not a return to setup. To reclaim the daemon
deliberately, stop it, delete the `auth/` directory and start it again. Back up
`auth/` together: the sealed file is unreadable without `credential.key`.

### Sessions

A browser sign-in lasts at most 12 hours; the access token inside it is
renewed every 15 minutes. Sessions live in the daemon's memory, so restarting
or upgrading the service signs everyone out, and recovery signs everyone out
at once. `stem test` and `stem reflect` on the daemon's host keep working through
restarts: the daemon publishes a new local credential each time it starts.

### Run history

Stem keeps the newest 500 runs, one file each, in `runs/` under the data
directory. **Results** shows the same runs in every browser, and they survive a
restart. When run 501 ends, the oldest is removed. Deleting a run or clearing
the history on that page removes it for everyone, after a confirmation.

`stem backup` includes the runs. `stem restore` adds them to the ones already on
the host, so nothing measured since the backup is lost; a run you deleted since
then comes back. If that makes more than 500, the oldest go when Stem starts. A
run takes a few kilobytes per test, so a full history is usually a few megabytes.

If `runs/` cannot be read or written, Stem still measures. It logs
`event=run.history_unreadable` or `event=run.record_failed`, and the runs it
could not save are lost when it stops. A run that this version cannot read is left
out, and **Results** says how many there are and in which folder.

**Upgrading from 0.54 or older:** those releases kept up to 50 runs in each
browser. They are not carried over. If you need them, export them from
**Results** before you upgrade.

### Saved devices

**Devices** keeps up to 100 reflectors, each with a name, an IPv4 address and a
UDP port. You enter them by hand: Stem does not search the network, and does not
take host names or IPv6 addresses. A result for a saved device says which address
answered. Only for a paired device does it say which machine.

**Probe** asks whether a device answers, on the VLAN that the tests are set to, and the
answer names that VLAN. The VLAN is not kept with the device.

The list is `devices.json` in the data directory. It survives a restart and is
in `stem backup`; `stem restore` replaces it. If the file cannot be read, Stem
logs `event=device.list_unusable`, does not use or change the list, and starts no test
until you restore a backup, or stop Stem, delete the file and start Stem again: without
the list it cannot know which addresses belong to paired devices.

**Pair** ties a device to one reflector, by the code made on the reflector's
Reflector page. The reflector then has to prove itself with its certificate, over
TCP port 3842, before a probe, a campaign's visit and every test. If another
reflector answers at the address, or the paired one is stopped or has a new code, no
test frame is sent. The same goes for a test that sends more than that reflector's
link or its rate limit allows, or whose frames its profile, port or vendor filter would
not answer: the error says which, and what to change. The result keeps the certificate's
fingerprint. Stem never falls back to the address alone: remove the pairing to test a
device by its address.
Broadcast forwarding and TCP throughput run only for a paired device. Pairing needs
the administrator's password, and no API token can do it. The codes are in
`session/devices/`; removing a device deletes its code.

### Campaigns

A campaign runs one test plan against several saved devices, one at a time, and
gives one result. Devices on one port share its line rate, so testing them side
by side would measure each other. For each device Stem first sends a short UDP
probe. A device that does not answer is skipped and tried once more at the end.
The probe goes out on the VLAN of the first test. If the tests in an API plan name
different VLANs, a device that is not on that one counts as not answering.
A device that fails never stops the others. The campaign passes only if every
device passed: a device that did not answer, or a test that concluded nothing,
means that it did not.

- While a campaign runs, no other test and no reflector can start, and an update
  waits until it has ended. If this Stem's own reflector is running, a campaign
  is refused until you stop the reflector.
- The broadcast test and the TCP throughput test need every chosen device to be
  paired. Otherwise the campaign is refused, and the refusal names the devices that
  are not.
- At its turn, a device has to be the one the campaign was planned with. If it was
  removed, given another address, unpaired or paired again since, or Stem cannot read
  its device list, nothing is sent: the device is `not_run` with the reason, and the
  campaign goes on and does not pass. Plan it again to test the device as it is now.
- A paired device then has to prove its certificate. If another reflector answers, the
  device fails with the reason, and no test frame is sent to it.
- A paired reflector also says how fast its link is and what rate its operator allows.
  If a test of the plan sends more, or the link speed is not known there, the device
  is `not_run` with the reason, and the campaign does not pass.
- If this Stem's own link gets slower than when the campaign started, or its speed is
  no longer known, the campaign ends there: the rest would not be tested at the same
  speed. It names the reason, and the devices it did not get to are "not run".
- A campaign can be given one start time, up to a year ahead. Stem starts it with
  no browser open. If Stem is not running then, or cannot start it within a
  minute, for example because another test is running or the clock was set
  forward, the campaign is `missed` and says why. It is not run late. A start
  that is more than a few seconds late is logged as `event=campaign.started_late`,
  and a missed one as `event=campaign.ended` with `status=missed`, both as
  warnings. The license, the API token, the interface and its line rate are
  checked again at the start. The devices are the ones saved when you
  planned it: changing the list later does not change it.
- Cancelling a campaign, pressing Stop or changing the role ends it, also between
  two tests: the device whose turn it was is `interrupted` and the ones after it
  are `not_run`. The same happens when Stem stops. A campaign does not go on after
  a restart.
- A campaign started with an API token ends when the token is revoked or expires.
- A device that is not paired is labelled `address_only`: the result says which
  address answered, not which reflector. A paired one is labelled `certificate`.

Stem keeps the newest 100 campaigns in `campaigns/` under the data directory.
Each holds what every device came to, so it can still be read when the runs it
names are gone. `stem backup` includes the ones that have started, and `stem
restore` adds them to the ones on the host. One that has yet to start is left
out: an old backup could bring back a campaign you cancelled since. Deleting a
campaign leaves its runs in the history. If the folder cannot be read or
written, Stem logs `event=campaign.history_unreadable` or
`event=campaign.save_failed`.

### API tokens

A script signs in to Stem with an API token instead of a browser session. API
tokens need a Pro license.

1. Open **Settings > Account > API tokens** and choose **Create token**.
2. Name it, choose what it may do and when it expires, and enter your password.
3. Copy the token. Stem shows it once and keeps only its hash.

Send it as a header. No CSRF token is needed:

```sh
curl -H "Authorization: Bearer $STEM_TOKEN" https://stem.example.com:8444/api/v1/stats
```

[Using the API](API_GUIDE.md) has a script that runs a test and reads its result.

| Scope  | May do                                                         |
| ------ | -------------------------------------------------------------- |
| `read` | Read live status, interfaces and results, and make PDF reports |
| `run`  | The same, and start or stop runs                               |

A token cannot sign in, or change settings, the license or updates. Nor can it enter
the speed of a link whose driver reports none, as on many virtual machines: a run there
is refused with status 400 and `"field": "linkSpeed"` until you enter it once, on the
page or on that host with `stem interface speed eth1 1000` (in Mbps).

**Expiry.** A `run` token lasts at most 365 days. Only a `read` token can be
created without an expiry.

**Without the password.** The `stem` command on the host itself uses a
credential in the data directory that only root (an administrator on Windows)
and the service can read. That credential creates tokens without asking for the
password: whoever holds it controls the host, and Stem with it.

**Revoking** a token takes effect on the next request and stops a run it
started. So does its expiry. **Results** names the token that started a run,
and the record holds its ID. Recovering the password revokes every token and
cancels every campaign that has yet to start, since someone else may have made
them. Changing it keeps both, unless you tick **Also revoke all API tokens and
cancel planned campaigns** on the form. A campaign planned in the browser starts
under the account's name, also when nobody is signed in.

**When the Pro license ends**, Stem refuses every token but keeps them. They
work again after a renewal, and you can always revoke them.

**Backups** leave API tokens out, and `stem restore` removes the ones on the
machine, so a revoked token cannot come back. Create new ones after a restore.

If Stem cannot read its token file, it refuses every token and logs
`event=auth.api_tokens.unusable`. To start again without tokens, stop Stem,
delete `api-tokens/` in the data directory and start it.

### PDF reports

**Results > Create report** makes a PDF of one stored run, in English or
Spanish, on Letter or A4 paper. It needs a Pro license or the trial. The
customer, site, circuit and technician you type are printed as they are, in a
section that says you typed them. Stem does not check, keep or log them, and
refuses characters it cannot print. A run holds at most 50 tests, and one with
more results than a report can hold is refused.

`POST /api/v1/campaigns/{id}/report` makes one such PDF of a campaign that has
ended, with every device in it. An API token with the `read` scope is enough. A
device whose stored run was deleted keeps its verdict and loses its
measurements.

A report says what the run recorded and nothing more: the verdict and its
reason, the settings and limits, the measurements, and what each test does not
show, from [TEST_METHODS.md](TEST_METHODS.md).

Stem signs the file with a key it makes at the first use and keeps in
`report/` under the data directory. The signature shows that the file has not
changed since. It does not show that the measurement is right, or who ran the
test, and a PDF reader calls the signer unknown because every Stem makes its own
key. To check a report on any computer that has the `stem` command:

```bash
stem report verify report.pdf
```

Compare the fingerprint it prints with the one the Stem's owner gives you, not
with the one in the report. The owner finds it under **Settings > Daemon > PDF
reports**, or with `sudo stem report key`. `stem backup` carries the private
key, so keep backups safe; a restored Stem keeps its fingerprint. If the key is
lost, Stem makes another and logs `event=report.key_made` with its fingerprint.
Earlier reports still verify under the old one.

### Restarting from the web UI

**Settings > Daemon > Restart Stem** restarts the service without a terminal.
It asks for your password again (a password step-up, ADR-0013), stops a
running test or reflector, signs everyone out, shuts down gracefully and
starts the same binary again in place, so systemd and launchd see the service
keep running (`NRestarts` stays 0) and the Windows service stays started. The
page waits until the daemon answers again, then shows sign-in. Use it after
editing `/etc/stem/environment`, or after an update replaced
the binary.

### Environment Variables

| Variable | Description | Default |
| ---------- | ------------- | --------- |
| `STEM_ENABLE_HIBP` | Set to `1` to check new passwords against the Have I Been Pwned breach corpus at setup and recovery. Sends the first five characters of the password's SHA-1 to `api.pwnedpasswords.com`; the password never leaves the host. Off by default, so an air-gapped install never calls out. An unreachable service never blocks a password change | unset (offline) |
| `STEM_LOG_LEVEL` | Log level (debug, info, warn, error) | `info` |
| `STEM_LOG_FORMAT` | Log format (json, text) | `json` |
| `STEM_DATA_DIR` | Data directory path, for a daemon you run by hand and for the Windows service. On Windows, a daemon you run by hand does not start on the installed service's directories: give it `STEM_DATA_DIR` and `STEM_TLS_CERTS_DIR` of its own. The packaged Linux and macOS service does not start with another directory than its own; see [Data on another disk](#data-on-another-disk) | the working directory |
| `STEM_TRUSTED_PROXIES` | Comma-separated addresses or CIDRs whose `X-Forwarded-For` may key rate limits and failed-login counters | unset (loopback only) |
| `STEM_PUBLIC_ORIGIN` | The HTTPS origin operators browse to, such as `https://stem.example.com:8444`: the host its certificate names. Passkeys work only from it. It must be a canonical HTTPS origin whose host is a DNS name, not an IP address; Stem refuses to start otherwise | `https://localhost:<bound port>` |

### Data on another disk

Updates of the packaged service copy and restore the package's own data
directory, `/var/lib/stem` on Linux. So the service refuses any other one, before
it opens anything there. To keep the data on another disk, mount the disk at
`/var/lib/stem`, or bind a directory of it there. With the disk mounted at
`/mnt/disk`:

```bash
sudo systemctl stop stem
sudo mkdir /mnt/disk/stem
sudo cp -a /var/lib/stem/. /mnt/disk/stem/
echo '/mnt/disk/stem /var/lib/stem none bind,nofail,x-systemd.requires-mounts-for=/mnt/disk 0 0' | sudo tee -a /etc/fstab
sudo mount /var/lib/stem
sudo systemctl start stem
```

The disk needs a line of its own in `/etc/fstab`.
The last option above lets the bind wait for the disk: without the disk Stem does not start,
instead of starting on an empty directory. `nofail`, here and in the disk's own line,
lets the rest of the system start without it. Once the disk is back, run
`sudo systemctl start stem`. A symbolic link in
place of the directory is not supported.

Do this with Stem 0.55.0 or later: an earlier release can't undo a failed update
there.

An update still copies the data on the disk that holds `/var/lib`. Keep three
times the size of the data free there. Compare `sudo du -sh /var/lib/stem` with
`df -h /var/lib`.

A daemon counts as the packaged service when systemd runs it as `stem.service`, or
launchd as `com.stem`. Under a copy of the unit with another name, or in a
container that does not show the service's control group, it counts as run by hand
and uses any directory.

On macOS a change to `/Library/LaunchDaemons/com.stem.plist` lasts until the next
update, which installs the file again.

### Login lockout

Five consecutive failed logins for the administrator (a wrong password, or a
wrong second-factor code after a correct password) lock password sign-in for 15
minutes, in memory, per daemon start. A locked account answers exactly like a
wrong password and logs `event=auth.forbidden reason=locked`. A completed login,
or a password set through first-run setup or file-token recovery, clears it;
passkey sign-in is not affected. Failed attempts for an unknown username never
count. The per-address limit (5 per minute) applies in front of this.

### Audit events

The service log records these as `event=…`, with the caller's address and, when
it is known, the username:

| Event | When |
| --- | --- |
| `auth.factor.enrolled`, `auth.factor.removed` | An authenticator app (`factor=totp`) or passkey (`factor=passkey`) was added or removed |
| `auth.password_changed` | A signed-in administrator changed the password |
| `auth.recovery` | A forgotten password was reset, from the host or with a passkey |
| `auth.step_up` | The password was confirmed for a sensitive action |
| `auth.forbidden` | A request was refused; `reason` says why |

### Reverse Proxies

Rate limiting and the failed-login tracker key on the immediate TCP peer, and
believe `X-Forwarded-For` / `X-Real-IP` only from a hop they trust. Loopback is
always trusted, so a reverse proxy on the same host needs no configuration.

A proxy on another host — an ingress controller, a load balancer — is not
trusted until it is named, and until then every client behind it shares one
bucket. Name it with `STEM_TRUSTED_PROXIES`:

```bash
STEM_TRUSTED_PROXIES=10.0.0.0/24,192.168.7.5/32
```

The header is read right to left, discarding entries that are themselves
trusted hops, because each proxy appends the address it saw and the leftmost
entry is whatever the client chose to send. List only the addresses your own
proxies connect from: `0.0.0.0/0` and `::/0` are refused at startup, since
trusting every peer lets any client set its own rate-limit key.

### Persistent Configuration

The packages create `/etc/stem/environment` and the shipped unit reads it.
Set the variables there:

```bash
STEM_LOG_LEVEL=info
STEM_LOG_FORMAT=json
```

### Files in the data directory

Each file in which Stem keeps settings, runs, campaigns, devices, tokens or pairings
has the number of its format. If a later version of Stem wrote a file, or the file is
damaged, Stem does not use it, says so and leaves it as it is:

| What cannot be read | What Stem does | What to do |
| --- | --- | --- |
| Reflector settings (`reflector.json`) | No reflector starts, by hand or at boot, because the file may have kept traffic out that the defaults answer | Turn on start at boot with the settings you want, or restore a settings backup |
| Link speeds you entered (`link-speeds.json`) | No test starts on an interface that does not report its speed | Enter the link speed again |
| The reflector's own pairing | The reflector does not accept paired tests | Make a new pairing code |
| The pairing with a device | No test starts to that device | Pair the device again |
| Runs and campaigns | Each one it cannot read is left out, and the page says how many | Use the version that wrote them |
| Saved devices (`devices.json`) | No test starts, because the list says which addresses belong to paired devices | Restore a backup made with `stem backup` |
| API tokens | No token is accepted | Change the administrator's password and remove the API tokens with it, then create new ones |
| The network cards Stem has changed (`vlan-stripping.json`) | Stem changes no card. Where a card takes VLAN tags out of received frames, tests and the reflector run over AF_PACKET instead of XDP, which is slower, and the packet path on the page gives the reason. A card that Stem had changed keeps leaving the tags in | Stop Stem, move the file away and start Stem. If the file named a card, set it back with `sudo ethtool -K <interface> rxvlan on` |

If Stem's account may not read a file, or other accounts can change it, Stem does not use
it either, and no action replaces it: make the account Stem runs as its owner again.

What replaces a file keeps the old one beside it, as `<name>.unread-<date and time>`.
Nothing is replaced without one of these actions. `stem restore` is different: it keeps the
whole state from before in the `.pre-restore-` folder, not beside the files.

`stem backup` stops at settings that Stem cannot read, and names the file and the way on:
a daemon could not use them after a restore either. That includes the administrator's
account and the report signing key. Runs and campaigns that Stem cannot read are left out.
The backup counts them, and `stem restore` says so again. A license of another computer,
or a damaged one, is left out too: enter its key again. An expired one is in the backup.
If the backup holds no license that works on the computer, `stem restore` keeps the one
that is there. If one that works replaces another, the old one is in the
`.pre-restore-` folder. `stem restore` says which of the two happened. On a computer without
a license, it also says when the one in the backup belongs to another computer: Stem then runs
as Free until you enter a license key in **Settings > License**. If that cannot be checked, the
restore goes on and says so.

The old files with `.unread-` in their names are in the backup too, except those of API
tokens and of the license: the newest 100, up to 16 MB together. The backup counts the
others and the old license files. To use such a license again, enter its key again. `stem restore`
adds them to those already on the computer, and never replaces one. It removes the API
tokens and their old files.

`stem restore` takes only backups that begin with a numbered `backup.json`. It refuses a
backup of a later version of Stem, and one from before backups had a number: restore that
one with the version that made it.

---

## Running Stem

### WebUI Mode

```bash
# Start web server on default port (HTTPS on 8444)
stem web

# Start on custom port
stem web -p 9443

# Listen on loopback only, keeping the web UI off the network
stem web --host 127.0.0.1
```

Without `--host` the server listens on every address. With `--host` set to one
IP address, the self-signed certificate names that address as well as
loopback, so `https://<address>:8444` matches it; a new address replaces the
certificate, so its fingerprint changes and a browser or store that trusted the
old one must trust the new one. Give `stem install-ca` the same `--host`. A port named with `-p`
must be free: `stem web` exits rather than move to another port. Without
`-p`, a busy 8444 falls back to the next free port up to 8453.

Access at: `https://localhost:8444` (self-signed cert). To stop the browser
warning, open Settings › Daemon › Trust this certificate (or the link under the
sign-in form) on the computer you browse from and install the download there: a
profile on macOS, a `.crt` on Windows and Linux. Nothing runs on the Stem host,
so this works from a remote browser. `stem install-ca` is for this host's own
system store, which `curl` and other local clients read.

Stem generates two certificates: the one it serves, and the authority that signed
it. The authority is what you trust. It can only vouch for this host's own names,
and its private key was discarded once it had signed.

To replace both, for example when the service's private key may have been copied,
run `sudo stem install-ca --new-certificate` and restart the service. The restart
makes a new key, certificate and authority. The old authority stays trusted where
it was, and whoever has the old key can still pose as this host there. So run
`sudo stem install-ca` again on this host, which removes the old authority, and
remove it from the trust store of every other computer before trusting the new one.

### Reflector Mode (CLI)

The daemon runs the reflector; `stem reflect` asks it to start one, so the
`stem` service must be running (`sudo systemctl start stem`; on macOS see
[launchd Service](#launchd-service-macos)).

```bash
# Basic reflector
stem reflect -i eth0

# With profile
stem reflect -i eth0 --profile all

# Live counters are in the web UI, which shows the same run
stem web -p 8444
```

#### A reflector-only host

For a box whose whole job is to reflect — a permanent test target — turn on
**Start at boot** on the Reflector page, or choose it with the Reflector role
during first-run setup. The daemon records the interface and profile, so the
reflector returns after a reboot without a second service. A scripted install
records the same choice from the host:

```bash
sudo stem reflect -i eth0 --profile netally --at-boot
```

`--at-boot=false` turns it off. Without the flag, `stem reflect` leaves the
recorded choice alone, and prints it.

The daemon also remembers the role: it starts in the one last chosen, and a
Test Master does not start the reflector even if start at boot is on. Do **not** add a
separate unit running `stem reflect`: the daemon owns the reflector, and two
owners would contend for the interface.

Check it came back with:

```bash
curl -sk https://localhost:8444/api/v1/reflector/stats
```

### Test Mode (CLI)

```bash
# RFC 2544 throughput test
stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput

# Multiple tests
stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput,rfc2544_latency,rfc2544_frame_loss

# Y.1564 service activation
stem test -i eth0 --peer 192.0.2.10 -t y1564 --cir 100
```

## Production Deployment

### Systemd Service

Installing a newer `.deb` or `.rpm` leaves the service as you set it: a running one runs
the new version, and one you stopped, disabled or masked stays so. The update units you
disabled stay disabled too. After you remove Stem, the next install starts them all again.
An update that you start with `sudo stem update` or in Settings starts a stopped service,
and so does finishing one that was cut off. To keep the service down, use
`sudo systemctl mask stem`.

Installed into a system image, the service starts at the first boot. To keep it down there,
use `systemctl mask stem` in the image: the first boot may enable a disabled unit again.

The `.deb` and `.rpm` install their own hardened unit at
`/usr/lib/systemd/system/stem.service`; a file at the path below overrides it,
so do not create one on a package install unless you mean to override. This
example is for a tarball install — start from `deploy/systemd/stem.service`
rather than this excerpt if you want the full hardening.

Create `/etc/systemd/system/stem.service`:

```ini
[Unit]
Description=Stem Network Testing
After=network.target

[Service]
Type=simple
User=stem
Group=stem
EnvironmentFile=-/etc/stem/environment
ExecStart=/usr/local/bin/stem web -p 8444
Restart=always
RestartSec=5
LimitNOFILE=65535

# Security hardening
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/stem

[Install]
WantedBy=multi-user.target
```

Enable and start:

```bash
sudo systemctl daemon-reload
sudo systemctl enable stem
sudo systemctl start stem
sudo systemctl status stem
```

### launchd Service (macOS)

macOS is Apple silicon only: releases publish an arm64 build and no Intel one.

The `.pkg` is the primary install. It installs `/usr/local/stem/stem` and
`/Library/LaunchDaemons/com.stem.plist` and `com.stem.update.plist`, then
bootstraps both. The `.pkg` is signed with a Developer ID Installer certificate,
notarized by Apple and stapled, so a double-click install passes Gatekeeper.
Check the download against the release's `checksums.txt` and `.cosign.bundle` first. It links
`/usr/local/bin/stem` to the binary, so the `stem` commands on this page work;
a file you put there yourself stays. Installing a newer `.pkg`
over an existing install stops the daemon, replaces the binary and plists,
and starts one that ran; `auth/`, `certs/`, `data/` and `cli/` are never touched.
The installer's "Trust Stem's certificate" choice is ticked by default ("Lets
your browser open Stem without a security warning"); it runs
`stem install-ca` once the service has written its certificate, and a failure
there never fails the install. Remove Stem with
`sudo /usr/local/stem/uninstall.sh`, which the `.pkg` puts there; it also removes
that trust, and `--purge` deletes your data. A purge deletes the license with all other data, so keep the license key.
On Linux the `.deb` and `.rpm` point the
operator at Trust this certificate in the web UI and change no trust store;
removing the package runs `stem install-ca --uninstall` in case it was used.

Installing a newer `.pkg` leaves the service as you set it: a running one runs the
new version, and one you stopped or disabled stays so. The update jobs you disabled
stay disabled too. After you remove Stem, the next install starts them all again.

`sudo apt remove stem` and `sudo dnf remove stem` keep the data in
`/var/lib/stem`, the settings in `/etc/stem` and the logs in `/var/log/stem`,
and a later install picks them up again. To delete them too, first make sure you
have the license key, which is deleted with them:

```bash
# Debian / Ubuntu
sudo apt purge stem

# RHEL / Fedora: rpm has no purge, so after `sudo dnf remove stem`
sudo rm -rf /etc/stem /var/lib/stem /var/log/stem
sudo env LC_ALL=C find /var/lib -regextype posix-extended -mindepth 1 -maxdepth 1 -user 0 \
  \( -type d -regex '.*/\.stem-(rollback|moving|updating|update-([A-Z2-7]{26}|[0-9]{1,10}|replaced-data(\.new)?)|taken-[0-9a-f]{16}-old)' \
  -o -type f -regex '.*/\.(stem-taken-[0-9a-f]{16}|\.stem-taken-[0-9a-f]{16}\.tmp-[A-Z2-7]{26})' \) \
  -exec grep -q / /proc/self/mountinfo \; ! -exec grep -q ' {}[/ ]' /proc/self/mountinfo \; \
  -exec rm -rf --one-file-system --preserve-root=all {} +
sudo userdel stem
```

Stem refuses to be removed while an update or a rollback is unfinished, because only
the installed version can finish it. It names the command that does, and says how to
remove Stem anyway.

The `.pkg` also puts Stem in `/Applications`, the `.deb` and `.rpm` list it in the
app menu, and the Windows MSI gives it a Start Menu shortcut. Each runs `stem
open`, which opens the web UI in the default browser on whichever port the
daemon bound. Removing Stem removes the entry.

The `darwin-arm64` tarball is the alternative. It holds the `stem` binary,
the plists under `launchd/` and three scripts, run as root from
the unpacked directory:

| Script | Does |
| ------ | ---- |
| `sudo ./install.sh` | Copies the binary to `/usr/local/stem`, installs `/Library/LaunchDaemons/com.stem.plist` and `com.stem.update.plist`, and starts the daemon. Refuses if Stem is already installed. |
| `sudo ./upgrade.sh` | Stops the daemon, saves the old binary as `stem.bak`, and installs the new binary and plists. It starts the daemon again if it ran before. It restores `stem.bak` if the new binary does not start. It never touches `auth/`, `certs/` or `data/`. |
| `sudo ./uninstall.sh [--purge]` | Removes the daemon and binary and keeps configuration and data; `--purge` deletes `/usr/local/stem` entirely. |

`com.stem.plist` runs `/usr/local/stem/stem web` as root and starts it at
boot. launchd starts it again after every failed exit: a kill, a crash or an
error. A daemon that refuses to start is tried again every 30 seconds, and each
try writes its reason to `stem.error.log`. After a clean stop it stays stopped.
It also stays stopped when an update was cut off while it replaced the data; run
`sudo stem update` to finish that update, then start the daemon. The same goes for
a `STEM_DATA_DIR` in the plist: remove it, then start the daemon.

```bash
sudo launchctl kickstart system/com.stem      # start (add -k to restart)
sudo launchctl print system/com.stem          # state, last exit status
sudo launchctl bootout system/com.stem        # stop and unload
sudo launchctl bootstrap system /Library/LaunchDaemons/com.stem.plist  # load again after bootout
```

Logs are in `/usr/local/stem/logs/stem.log`, which stem writes and rotates itself
(the plist sets `STEM_LOG_FILE`), and `stem.error.log` (stderr, crash traces).

### Windows Service

Windows x64 installs from `stem-<version>-windows-amd64.msi`. Double-click it,
or install it unattended in a terminal opened as administrator:

```powershell
msiexec /i stem-<version>-windows-amd64.msi /qn
```

The MSI:

- puts `stem.exe` in `C:\Program Files\Stem` and adds that directory to the
  system `PATH`;
- registers the `Stem` service (display name "Stem"), which runs
  `stem service run` on port 8444 as `LocalSystem` and restarts on failure;
- creates `C:\ProgramData\stem` owned by Administrators, inheritance removed,
  full control for SYSTEM and Administrators only;
- adds a Windows Firewall rule, "Stem web interface", for inbound TCP 8444 on
  domain and private networks, never public ones (`FIREWALL=0` skips it);
- runs `stem setup reset` before the service starts, then `stem install-ca
  --wait 60s` once it has (`TRUSTCERT=0` skips the trust);
- registers the daily `Stem Update` task, which runs `stem update --scheduled`
  as SYSTEM and makes no network call until updates are turned on in Settings;
- creates a Start Menu shortcut, Stem, that runs `stem open`;
- on an interactive fresh install, opens the setup page, code filled in, in
  the browser of the user at the console (`stem setup link --open`). A silent
  `/qn` install opens nothing; run `stem setup link` in a terminal opened as
  administrator for the link.

Uninstalling it (Apps > Installed apps, or `msiexec /x`) removes the
certificate trust, the task, the firewall rule, the service and the program,
and keeps `C:\ProgramData\stem`; `msiexec /x ... PURGE=1` removes that too.
While an update is unfinished, uninstalling fails: run `stem update` as administrator
first, or uninstall with `PURGE=1` to delete everything without finishing it.
A purge deletes the license with all other data, so keep the license key.
Installing a newer `.msi` upgrades in place and keeps the data. The MSI is not
yet code-signed, so SmartScreen warns before it runs. Windows arm64 ships only
the `.zip`, which holds `stem.exe` and does not
install the service.

State lives in `C:\ProgramData\stem`: `auth\`, `certs\`, the license
state (`.license`), the data files and `logs\stem.log`. The service runs as
`LocalSystem` and reads this directory, so whoever can write it can run code as
SYSTEM.

The service never repairs anything. At every start it resolves the data
directory and checks it with roots' `securedir`: it refuses to start if
the directory is missing, a link or junction, owned by anyone but SYSTEM,
Administrators or TrustedInstaller, if its parent lets another account delete
or replace it, or if anything under it, at any depth, is a link, has an
untrusted owner, or grants another account write, delete or permission-change
access. Inspect such a directory and reinstall Stem. `stem service install`
creates a missing directory with the same protected access and leaves an
existing one to the start-time check.

The same data directory holds the license for the service and for
`stem license` from a console.

`stem service install` also refuses to register a `stem.exe` outside
`C:\Program Files\Stem`, because a SYSTEM service runs whatever its path names.

Manage the service in a terminal opened as administrator:

```powershell
stem service status
stem service stop
stem service start
stem service uninstall     # removes the service; the data directory stays
```

The service restarts a daemon that fails twice (ten seconds apart as the MSI
registers it, five as `stem service install` does), and then
stays failed, so a refused start leaves the service stopped instead of
respinning. `stem service status` and `stem status` then show the reason, such as an
unusable data directory or port 8444 in use. A refused start is also in Event
Viewer under Windows Logs > Application, source `Stem`.
The service binds 8444 only and never falls back to a neighbouring
port, because the firewall rule opens 8444 alone; to use another port, run
`stem web --port` in a console instead of the service.

`stem service` exists only on Windows. On an install from the `.msi`, `stem update`
stops the service, installs the new release's `.msi`, which starts the service again,
and checks that it reports the new version, as on the other platforms (below).
Settings > Apps then lists the version that runs, and going back lists the older one
again. Your firewall choice and the settings you gave the service stay. A `stem.exe` from
the `.zip` is replaced from the new `.zip`.

### Updating

`sudo stem update` installs the newest release in place (Administrator on
Windows). It verifies the release's signature, checksum and build provenance
offline before touching anything, copies the state directory, and restores
both the state and the previous version if the new one is not healthy within
60 seconds. It refuses while a test or reflector run is active and only ever
installs a newer version. `--source` takes `github` (the default), an
`https://` mirror or an absolute directory for an air-gapped site; both lay
releases out as `<base>/vX.Y.Z/<asset>`.

The update mode lives under **Settings → License & updates → Updates**. First-run
setup asks **Check for updates: on or off** (`stem setup --updates on|off` for a
headless install), and Settings offers three choices:

- **Check and notify** (the default, and what "on" at setup means). Once setup
  is complete the service looks for a newer release every 6 hours and Settings
  shows it, with its release notes and an **Install** button. Install asks for
  the administrator's password, like Restart, and starts the same verified
  update as `sudo stem update`.
- **Install automatically.** As above, and the daily run installs a newer
  release unattended around 03:00 local time.
- **Off** (what "off" at setup means). Stem makes no update request at all, so
  an air-gapped install never calls out.

Nothing calls out before first-run setup is complete, whatever the mode. An
update never stops a test run: an Install pressed during a run, or an
automatic install a run blocked, waits and starts as soon as the run ends.
While it waits, Stem starts no new test, device check, campaign or reflector, so
one after the other cannot hold it back. If nothing picks the update up within
10 minutes, Stem drops the request, starts tests again, and says so under
**Updates** and in the log (`update.request_dropped`). A request that was waiting
when Stem crashed or the power failed is raised again when Stem starts.

A reflector that is the only run and has reflected nothing for a minute is
paused for a newer release and started again with the same settings
afterwards.

After a successful update the verb keeps the previous release and a copy of
the state from before it, beside the data directory (`/var/lib/.stem-rollback`
on Linux; budget about the data directory's size plus two release packages).
Settings then offers **Roll back to** the previous version, with the password.
A rollback restores that release _and that state_: everything saved since the
update (results, users, passwords) is discarded, except the update mode. It
never waits for a run: stop the reflector first, with **Stop Reflector** on the
Reflector page or Ctrl+C where `stem reflect` runs. An automatic run does not
reinstall a release that was rolled back; Install does.

Automatic updates also leave a release alone whose update failed and was undone:
for seven days, or, if it did not get done with its start, until a newer release
is out. Install still tries it at once. `update-undone-log.json` in the data
directory holds up to five of the last lines that release logged (not on
Windows). Backups and support bundles leave it out; do not send it to anyone who
may not install updates.

The same mode from a script on the host:

```bash
sudo stem update --mode check                                # look, and offer Install
sudo stem update --mode automatic                            # also install daily
sudo stem update --mode check --source /srv/stem-releases    # from a directory
sudo stem update --mode off                                  # never call out
```

Settings shows the source but does not change it; set a mirror or directory
with `--source` once, and the mode keeps it. A mirror or directory publishes no
release notes, so Settings links the release page instead, or shows none.

Root-owned triggers run `stem update --scheduled`, which acts only when Install
or Roll back was pressed or the mode is automatic, and otherwise stops before
any network call. Each attempt's outcome shows under Updates.

| Install | Daily run | Install button | Its log |
| ------- | --------- | -------------- | ------- |
| `.deb` / `.rpm` | `stem-update.timer` | `stem-update.path`, both enabled by the package | `journalctl -u stem-update` |
| macOS `.pkg` / tarball | `/Library/LaunchDaemons/com.stem.update.plist` | the same daemon (`WatchPaths`) | `/usr/local/stem/logs/update.log` |
| Windows `.msi` | the `Stem Update` task, registered by the MSI | the service starts the same task | the task's history |

**Updates cannot be installed from this page at the moment.** Settings > Updates says
so when what starts the updater is missing, switched off or failed, so nothing would
take the request. Stem leaves none behind, and refuses to roll back the same way. If it
is missing, install the newest package again. Otherwise the page shows the command for
this host, such as `sudo systemctl enable --now stem-update.path`. `sudo stem update`
works either way.

**After a power failure.** An update that lost power is finished, or undone, a few
minutes after the host starts again, whatever the update mode is. A trigger of its
own runs `stem update --settle`: `stem-update-boot.timer` on Linux, two minutes
after a boot and every five minutes from then on, and `com.stem.update-boot` on macOS,
at every start and every five minutes. It installs no other release and
uses no network. While another program is installing packages on Linux it waits for that,
so a stopped service can stay down for longer. Until then Stem may not start, and says so
in its log. To do it at once, run `sudo stem update`.

The `.deb` asks once at install whether to turn automatic updates on, and the
answer defaults to no. A noninteractive install (`DEBIAN_FRONTEND=noninteractive`,
or no terminal) takes that default without prompting. Preseed the answer for an
unattended install:

```bash
echo "stem stem/automatic-updates boolean true" | sudo debconf-set-selections
```

A yes saves the automatic mode. A choice already saved
from Settings or the CLI wins over the answer when the package is upgraded, and
`dpkg --purge` forgets it. The `.rpm` cannot prompt, so it points to
Settings → Updates instead.

The macOS `.pkg` offers the same choice as **Automatic updates** in Installer's
choices pane, unselected. A scripted `sudo installer -pkg …` takes that
default. Select it for an unattended install with a choice-changes file:

```bash
cat > stem-choices.xml <<'XML'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<array>
    <dict>
        <key>choiceIdentifier</key>
        <string>com.stem.autoupdate</string>
        <key>choiceAttribute</key>
        <string>selected</string>
        <key>attributeSetting</key>
        <integer>1</integer>
    </dict>
</array>
</plist>
XML
sudo installer -pkg stem-<version>-darwin-arm64.pkg -target / -applyChoiceChangesXML stem-choices.xml
```

As with the `.deb`, a choice already saved from Settings or the CLI wins.
`install.sh` leaves the mode to first-run setup.

### Create Service User

```bash
sudo useradd -r -s /bin/false stem
sudo mkdir -p /var/lib/stem
sudo chown stem:stem /var/lib/stem
```

### Network Capabilities

For packet capture without root:

```bash
sudo setcap cap_net_raw,cap_net_admin=eip /usr/local/bin/stem
```

### Reverse Proxy (nginx)

```nginx
server {
    listen 443 ssl http2;
    server_name stem.example.com;

    ssl_certificate /etc/ssl/certs/stem.crt;
    ssl_certificate_key /etc/ssl/private/stem.key;

    location / {
        proxy_pass https://127.0.0.1:8444;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

---

## Commands That Need Root

Day-to-day work happens in the web UI: choosing and approving interfaces, running tests, the reflector, trusting the
certificate, automatic updates and restarting the service. This table lists every command in this guide and in the
README that needs root (or Administrator on Windows), with the web UI action that replaces it or the reason it stays a
command.

Stopping or disabling the approval helper on Linux does not last, because Stem's service starts it again. To keep it
off, also over upgrades, run `sudo systemctl mask --now stem-interface-approve.socket`.

| Command | Web UI action, or why it stays a command |
| --- | --- |
| `sudo dpkg -i`, `sudo dnf install`, the macOS `.pkg`, `sudo ./install.sh`, `upgrade.sh`, `uninstall.sh`, the Windows `.msi` | **Stays.** Installing and removing software is the host's package manager's job, and there is no Stem to open until it is installed. After that, updates come from Settings (below). |
| `debconf-set-selections`, `sudo installer -applyChoiceChangesXML` | **Stays.** These set installer choices for scripted installs. Settings > Updates changes the same choice afterwards. |
| Reading the setup code (`sudo cat /var/lib/stem/setup/setup-code`), `sudo stem setup` | **Stays.** Reading a root-owned file on the host is the proof that the person setting Stem up controls the host. The setup page names the file. `stem setup` is the headless alternative to that page. |
| Recovery trigger (`sudo touch /var/lib/stem/recovery/recover`) | **Stays**, for the same reason: it is the security boundary for a forgotten password. The recovery page names the token file. |
| `sudo stem interface approve NAME` | **UI.** Settings > Daemon > Interfaces lists every interface and approves one with your password. Choosing an unapproved interface in a test or reflector picker, or choosing Approve on a refused start, asks for the same password. The command stays for scripted installs and for hosts where the approval helper is turned off. |
| `stem interface speed NAME MBPS` | **UI.** Beside the interface on every test page and on the Reflector page. Needed where the driver does not report the link's speed. The command stays for scripted installs. |
| `sudo stem interface remove NAME` | **Stays for now.** Withdrawing an approval has no web UI action yet. |
| `sudo stem reflect -i IFACE`, `sudo stem test …` | **UI.** Use the Reflector page and the test pages. The commands are for scripts on the daemon's host. They need root or the `stem` account because they read the daemon's local credential, which is mode 0600. |
| `sudo stem reflect … --at-boot` | **UI.** Use **Start at boot** on the Reflector page, or the Reflector role during first-run setup. The command stays for scripted installs. |
| `sudo stem install-ca` | **UI.** Use **Settings > Daemon > Trust this certificate**, or the link under the sign-in form. It downloads the certificate for the computer you browse from. `install-ca` stays for the Stem host's own system store, which `curl` and other local clients read. The installers run it for you. |
| `sudo stem install-ca --new-certificate` | **CLI only.** It cuts off every computer that trusted the old certificate, so it is run on the Stem host, on purpose. |
| `sudo stem update --mode off/check/automatic` | **UI.** Use **Settings > Updates**. |
| `sudo stem update` (install now) | **UI.** Use **Install** under **Settings > Updates**, which also shows the release notes and offers **Roll back** after an update. |
| `sudo stem update --mode check --source DIR` | **Stays.** An offline update directory is install-time configuration for an air-gapped site. Settings shows the source. |
| Restart: `sudo systemctl restart stem`, `launchctl kickstart -k`, `Restart-Service Stem` | **UI.** Use **Settings > Daemon > Restart Stem** ([Restarting from the web UI](#restarting-from-the-web-ui)). |
| Start, stop, enable and status: `systemctl`, `launchctl`, `sc.exe` | **Stays.** The packages enable and start the service. A stopped daemon has no web UI to start it from, and status is for diagnosing one that does not answer. |
| Manual source install: `sudo cp bin/stem`, `useradd`, `setcap` | **Stays.** These apply only to a hand-built install. The packages create the account and set the capabilities. |
| `sudo ./bin/stem web` from a source checkout | **Stays (development).** A source build has no service account and no file capabilities, so it needs root to open raw sockets. Packaged installs run as the `stem` service. |
| `sudo lsof`, `sudo kill` (Troubleshooting) | **Stays.** They diagnose another process on the host, outside Stem. |

---

## Monitoring

### Health Endpoints

| Endpoint | Purpose | Expected Response |
| ---------- | --------- | ------------------- |
| `/health/live` | Liveness probe | 200 OK |
| `/health/ready` | Readiness probe | 200 OK |
| `/api/v1/health` | Detailed health | JSON status |

### Operations commands

| Command | What it does |
| ------- | ------------ |
| `stem status [--json]` | Reports whether the daemon is running and ready, from `/__version` and `/health/ready`. For the daemon on this host it also names the reflector's packet path (XDP or AF_PACKET) and why XDP is not used |
| `stem logs [-f] [-n N]` | Shows the end of the service log: the systemd journal on Linux, `<data directory>/logs/stem.log` on macOS; `--file` names any other log |
| `stem support-bundle [-o FILE]` | Writes a redacted diagnostics archive for support; read it before sending |
| `stem backup [-o FILE]` | Archives the daemon's state: administrator credential store (sealed account and its key), reflector and update settings, saved devices, link speeds entered, TLS pair, report signing key, license, run history, campaigns, and settings that Stem set aside. Do not copy the data directory with hard links (`cp -al`) instead: Stem does not start while such a copy exists, and names the file |
| `stem report verify FILE` | Checks that a PDF report is exactly the file a Stem signed, and prints the signing key's fingerprint |
| `stem report key` | Shows the fingerprint of the key that signs this Stem's reports |
| `stem restore ARCHIVE` | Replaces the state from a backup and adds its runs and campaigns to those on the host; refused while the daemon runs, and the previous state is kept beside the data directory |
| `stem version [--json]` | Prints the build; `--json` is the document the daemon serves at `/__version` |

The web UI covers the same ground without a shell, under **Settings > Daemon**:
**Health** shows the readiness checks and downloads a support bundle, and
**Settings backup** saves the role, the reflector's configuration and the update
mode to a file and restores it. That file holds no credential, so it cannot
rebuild a lost install; `stem backup` can.

`stem status` finds the daemon through the descriptor in its data directory
(`STEM_DATA_DIR`, else the installed service's; on Windows that is the one its
own settings name) and trusts the certificate that
descriptor names. For a daemon on another host, use `--api URL --cacert FILE`.

In a container that has a network of its own, do not mount the host's `/sys`
(`-v /sys:/sys`). Stem then does not find its interfaces there, so it reflects
with the slower AF_PACKET instead of XDP, and its log says that the interface
cannot be read in `/sys`.

Exit status: `0` success, `1` failure. `stem status` reads them as niac does:
`0` running and ready, `1` not running (nothing listening, or up but not
ready), `2` the check could not be made, so a script can tell a stopped
daemon from a check that failed:

```bash
stem status > /dev/null; case $? in
  0) echo healthy ;;
  1) echo stopped ;;
  *) echo "could not check" ;;
esac
```

`stem test` returns `0` only when every test in the run passed its acceptance
criteria. `1` is a run that failed, was cancelled or did not measure. `2` is a
run that finished without a verdict. Either a test in it has no acceptance
criteria (RFC 2544 latency and frame loss, the UDP probe, custom
streams, and the RFC 2889 tests other than forwarding), or a test could not be
judged, for example because this computer was too slow. The last lines on the
error output give the reason for each test.

A backup holds credentials, the TLS private key and the secret of every
reflector this Stem is paired with. Whoever has it can use those reflectors until
their pairing codes are replaced. It is written readable by
its owner alone and is never overwritten; keep it as you would the data
directory itself. On Windows, run both commands from an administrator's console;
the archive opens for you, Administrators and SYSTEM. A restore brings the
certificate back too, so browsers that trust it still do, on a rebuilt host as
well.

A restore keeps the previous state in `<data directory>.pre-restore-<time>`.
Delete it once the restored daemon runs as you expect. It holds credentials, and
on Windows a TLS key only the service can open. There, use
`Remove-Item -Recurse` without `-Force`, which that key refuses.

### Metrics

Prometheus metrics available at `/metrics` (when enabled):

```text
stem_packets_received_total
stem_packets_sent_total
stem_bytes_received_total
stem_bytes_sent_total
stem_current_pps
stem_current_mbps
stem_test_duration_seconds
```

### Logging

Logs are output in JSON format by default:

```json
{
  "time": "2026-01-06T12:00:00Z",
  "level": "INFO",
  "msg": "Starting test via module system",
  "testType": "rfc2544_throughput",
  "module": "benchmark",
  "interface": "eth0"
}
```

Security events include:

- `auth_failure` - Failed login attempts
- `auth_success` - Successful logins
- `token_invalid` - A session token that has expired, was signed out or ended by a restart, or was never valid
- `rate_limited` - Rate limit exceeded

---

## Troubleshooting

### Common Issues

#### Permission Denied on Interface

```bash
# Check capabilities
getcap /usr/local/bin/stem

# Add network capabilities
sudo setcap cap_net_raw,cap_net_admin=eip /usr/local/bin/stem
```

#### Port Already in Use

```bash
# Find process using port
sudo lsof -i :8444

# Kill process
sudo kill -9 <PID>
```

#### Progress Stops While a Test Runs

The page reads progress from `/api/v1/stats` once a second.

1. Check that the browser still reaches Stem, directly and through the proxy
2. Verify the proxy does not cache or limit requests to `/api/v1/stats`
3. Check browser console for errors

#### Authentication Failed

1. A daemon that was never set up refuses every login: complete setup with the
   setup code, or run `stem setup`
2. Five wrong passwords lock sign-in for 15 minutes (see Login lockout)
3. A forgotten password is reset with password recovery
4. Clear browser localStorage and retry

### Debug Mode

```bash
# Enable debug logging
export STEM_LOG_LEVEL=debug
stem web -p 8444
```

### Support

- GitHub Issues: https://github.com/MustardSeedNetworks/stem/issues
- Documentation: https://github.com/MustardSeedNetworks/stem/docs

---

_Stem - Network Performance Testing_
_Mustard Seed Networks_

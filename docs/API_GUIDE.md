# Using the API

Stem's API does what the web UI does with tests and results: start a run, follow
it, and read what it measured. It needs a Pro license.

[openapi.yaml](openapi.yaml) describes every operation: what it takes, what it
answers, and what an API token needs for it. Client generators read it as it is.

## Before you start

You need `curl` 7.82 or later, `jq`, and a reflector for Stem to test against.

1. **Create an API token** in Stem under **Settings > Account > API tokens**. Choose
   the scope `run` to start tests, or `read` if you only want results.
2. **Keep it in a file** that only you can read. A command line or an environment
   variable can be seen by others on the same computer.

   ```sh
   umask 077
   printf 'Authorization: Bearer %s\n' 'stem_pat_...' > stem-token
   ```

3. **Get Stem's certificate**, unless you installed one of your own that your
   computer already trusts. `--insecure` is safe only for this step, and only if
   the fingerprint is the one that `sudo stem install-ca --print-fingerprint` prints
   on Stem's own computer.

   ```sh
   curl --insecure --output stem.crt 'https://stem.example.com:8444/api/v1/certificate?format=crt'
   openssl x509 -in stem.crt -noout -fingerprint -sha256
   ```

## Run a test from a script

This script starts an RFC 2544 throughput test, waits for it to end, and prints the
result. It exits with 0 only if the test passed.

<!-- ui/e2e/api-guide.spec.ts runs the next block as it stands. -->

```sh
#!/bin/sh
set -eu

STEM=${STEM:-https://stem.example.com:8444}
INTERFACE=${INTERFACE:-eth0}
PEER=${PEER:-192.0.2.10}

# Asks Stem for a path and prints the answer. If Stem refuses, it says why instead.
stem() {
  path=$1
  shift
  if ! answer=$(curl --silent --show-error --fail-with-body --cacert stem.crt \
    --header @stem-token "$STEM$path" "$@"); then
    printf '%s\n' "$answer" | jq --raw-output '"\(.message) \(.hint) (\(.code))"' >&2 ||
      printf '%s\n' "$answer" >&2
    return 1
  fi
  printf '%s\n' "$answer"
}

started=$(stem /api/v1/test/start --json '{
  "interface": "'"$INTERFACE"'",
  "peer": "'"$PEER"'",
  "tests": [
    {"testType": "rfc2544_throughput", "config": {"rfc2544": {"frameSizes": [512], "duration": 5}}}
  ]
}')
run=$(printf '%s\n' "$started" | jq --raw-output .suiteId)

failures=0
while :; do
  if stats=$(stem /api/v1/stats); then
    failures=0
    # Another run may have started since this one ended.
    status=$(printf '%s\n' "$stats" |
      jq --raw-output --arg run "$run" 'if .suiteId == $run then .testStatus else "ended" end')
    case $status in
      starting | running) ;;
      *) break ;;
    esac
  else
    failures=$((failures + 1))
    if [ "$failures" -ge 5 ]; then
      echo "Lost touch with Stem. Run $run may still be going." >&2
      exit 1
    fi
  fi
  sleep 1
done

stem "/api/v1/runs/$run" > result.json
jq '{status, verdict, result: .result.steps[0].result.data}' result.json
jq --exit-status '.verdict == "pass"' result.json > /dev/null
```

`stem list-tests` prints the names for `testType`. A run can hold several tests;
they run one after the other.

## What to expect

- **One run at a time.** Starting a second one answers 409 with the code
  `session_conflict`.
- **Only `"verdict": "pass"` is a pass.** A run that was stopped or could not measure
  has another verdict or none.
- **A test with limits marks each one** under `limits` in its data: `met`, `notMet` or
  `notJudged`, the last with a reason. A mark speaks for one figure of one stream. A
  limit can be `met` in a run whose verdict is not `pass`.
- **A run of an earlier version** has the verdict `notJudged` and says why. Its
  measurements stay.
- **Errors are JSON** with `code`, `message` and `hint`. Decide on `code`; the texts can
  change.
- **Answers can grow.** A later version may add fields, or codes for new errors. Ignore
  what you do not know. What there is none of is left out: a check that did not run has
  no field.
- **Results stay** in Stem, the newest 500. `GET /api/v1/runs` lists them, and
  `GET /api/v1/runs/{id}` answers one with everything it measured.
- **100 requests a minute** from one address; more answer 429. Wait as long as
  `Retry-After` says. Asking for the status once a second is fine.
- **A token ends its runs.** Revoking it, or its expiry, stops a run it started.

[Deployment](DEPLOYMENT.md#api-tokens) explains expiry, backups and what happens when
the license ends.

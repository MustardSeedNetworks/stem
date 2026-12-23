// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The guide's script against a stand-in for curl. ui/e2e/api-guide.spec.ts runs
// it against a real Stem, which does not refuse on demand.
func TestTheGuidesScriptSaysWhyItStops(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"sh", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("needs %s", tool)
		}
	}
	const (
		started = `{"suiteId":"mine"}`
		running = `{"suiteId":"mine","testStatus":"running"}`
		ended   = `{"suiteId":"mine","testStatus":"completed"}`
		others  = `{"suiteId":"other","testStatus":"running"}`
		passed  = `{"verdict":"pass","result":{"steps":[{"result":{"data":{"maxRateMbps":940}}}]}}`
		failed  = `{"verdict":"fail","result":{"steps":[{"result":{"data":{"maxRateMbps":0}}}]}}`
		busy    = `!{"code":"session_conflict","message":"A test is already running.","hint":"Wait for it."}`
		down    = `!`
		proxy   = `!<html>Bad gateway</html>`
	)
	for _, c := range []struct {
		name    string
		answers []string // of curl, in order; ! is a failure
		ok      bool
		says    string
	}{
		{"a pass", []string{started, running, ended, passed}, true, ""},
		{"a test that does not pass", []string{started, ended, failed}, false, ""},
		{"a refused start", []string{busy}, false, "A test is already running. Wait for it. (session_conflict)"},
		{"no Stem", []string{down}, false, ""},
		{"an answer that is not Stem's", []string{proxy}, false, "Bad gateway"},
		{"status requests that fail and recover", []string{started, down, busy, down, running, ended, passed}, true, ""},
		{"status requests that keep failing", []string{started, down, down, down, down, down}, false, "Run mine may still be going"},
		{"somebody else's run afterwards", []string{started, running, others, passed}, true, ""},
		{"a result that is refused", []string{started, ended, busy}, false, "A test is already running."},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			stderr, left, ok := runGuide(t, c.answers)
			if ok != c.ok || !strings.Contains(stderr, c.says) {
				t.Errorf("exit 0: %t, want %t; it said %q, want %q", ok, c.ok, stderr, c.says)
			}
			if left != 0 {
				t.Errorf("it stopped with %d answers unread", left)
			}
		})
	}
}

// runGuide runs the script with a curl that gives answers one by one. It returns
// what the script said, how many answers it did not ask for, and whether it
// exited with 0.
func runGuide(t *testing.T, answers []string) (string, int, bool) {
	t.Helper()
	guide, err := os.ReadFile("../../docs/API_GUIDE.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, found := strings.Cut(string(guide), "runs the next block as it stands. -->")
	_, after, opened := strings.Cut(after, "```sh\n")
	script, _, closed := strings.Cut(after, "```")
	if !found || !opened || !closed {
		t.Fatal("no script in the guide")
	}
	dir := t.TempDir()
	const curl = `#!/bin/sh
answer=$(head -n 1 answers)
[ -s answers ] || { echo "asked once too often" >&2; exit 2; }
sed 1d answers > rest && mv rest answers
case $answer in
  !*) printf '%s\n' "${answer#!}"; exit 22 ;;
esac
printf '%s\n' "$answer"
`
	for name, content := range map[string]string{
		"guide.sh": script, "answers": strings.Join(answers, "\n") + "\n", "curl": curl, "sleep": "#!/bin/sh\n",
	} {
		if err = os.WriteFile(filepath.Join(dir, name), []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.CommandContext(t.Context(), "sh", "guide.sh")
	command.Dir = dir
	command.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	var stderr strings.Builder
	command.Stderr = &stderr
	err = command.Run()
	if exit, stopped := errors.AsType[*exec.ExitError](err); err != nil && !stopped {
		t.Fatal(err)
	} else if stopped && strings.Contains(stderr.String(), "asked once too often") {
		t.Errorf("exit %d: it kept asking", exit.ExitCode())
	}
	left, err := os.ReadFile(filepath.Join(dir, "answers"))
	if err != nil {
		t.Fatal(err)
	}
	return stderr.String(), strings.Count(string(left), "\n"), command.ProcessState.Success()
}

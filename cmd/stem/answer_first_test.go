// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/instance"
)

// While the updater's mark is there, an update that was cut off may be undone without a
// copy of the data. So the real daemon works on nothing before it has taken the mark
// back, and if it cannot do that it answers nobody and ends with an error. Starting the
// reflector, it clears a marker of the last update away: that shows whether it got there.
func TestNothingIsSavedBeforeStemMayAnswer(t *testing.T) {
	for i, mayAnswer := range []bool{true, false} {
		t.Run(fmt.Sprintf("may answer %v", mayAnswer), func(t *testing.T) {
			port := 8564 + 10*i
			t.Setenv("STEM_DATA_DIR", t.TempDir())
			cli, err := updateCLI(io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			mark, left := afterACutUpdate(t, cli.DataDir, mayAnswer)

			ran := startUntilItAnswers(t, cli.DataDir, left, port)
			if ran.answered != mayAnswer || gone(mark) != mayAnswer || gone(left) != mayAnswer {
				t.Errorf("answered = %v, mark taken = %v, work begun = %v, want all %v\n%s",
					ran.answered, gone(mark), gone(left), mayAnswer, ran.log)
			}
			if !mayAnswer && ran.status <= 0 {
				t.Errorf("exit status = %d, want an error\n%s", ran.status, ran.log)
			}
			if gone(filepath.Join(cli.LockDir, instance.LockFileName)) {
				t.Error("the updater looks for the instance lock elsewhere")
			}
		})
	}
}

// afterACutUpdate writes what an update that was cut off leaves behind: the updater's mark
// and a marker for the reflector.
func afterACutUpdate(t *testing.T, dataDir string, mayAnswer bool) (string, string) {
	t.Helper()
	mark, left := filepath.Join(dataDir, "update-unanswered.json"), filepath.Join(dataDir, "reflector-resume.json")
	err := errors.Join(
		os.WriteFile(mark, []byte(`{"version":"0.1.0"}`), 0o600),
		os.WriteFile(left, []byte(`{"format":1}`), 0o600),
	)
	if !mayAnswer { // the mark cannot get the name of one that is taken
		err = errors.Join(err, os.MkdirAll(filepath.Join(dataDir, "update-answered.json", "in the way"), 0o700))
	}
	if err != nil {
		t.Fatal(err)
	}
	return mark, left
}

func gone(name string) bool {
	_, err := os.Lstat(name)
	return errors.Is(err, fs.ErrNotExist)
}

type daemonRun struct {
	answered bool
	// status is the exit status of a daemon that ended by itself.
	status int
	log    string
}

// startUntilItAnswers runs the daemon until it has answered a request and left is gone,
// or until it ends.
func startUntilItAnswers(t *testing.T, dataDir, left string, port int) daemonRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, testBinary(t))
	cmd.Dir = t.TempDir()
	certs := filepath.Join(cmd.Dir, "certs")
	cmd.Env = append(webDaemonEnv(t, dataDir, "--port", strconv.Itoa(port)), "STEM_TLS_CERTS_DIR="+certs)
	output, err := os.Create(filepath.Join(cmd.Dir, "daemon.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	cmd.Stdout, cmd.Stderr = output, output
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(ended)
	}()
	logged := func() string {
		text, readErr := os.ReadFile(output.Name())
		return fmt.Sprintf("%s%v", text, readErr)
	}
	answered := false
	for {
		if !answered {
			answered = answers(ctx, filepath.Join(certs, "server.crt"), port)
		}
		if answered && gone(left) {
			cancel()
			<-ended
			return daemonRun{answered: true, log: logged()}
		}
		select {
		case <-ended:
			if ctx.Err() != nil {
				t.Fatalf("answered = %v, and it neither went on nor ended\n%s", answered, logged())
			}
			return daemonRun{answered: answered, status: cmd.ProcessState.ExitCode(), log: logged()}
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func answers(ctx context.Context, certFile string, port int) bool {
	cert, err := os.ReadFile(certFile)
	if err != nil {
		return false // not made yet
	}
	trusted := x509.NewCertPool()
	trusted.AppendCertsFromPEM(cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: trusted}}
	defer transport.CloseIdleConnections()
	address := fmt.Sprintf("https://localhost:%d/__version", port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return false
	}
	resp, err := (&http.Client{Transport: transport, Timeout: time.Second}).Do(req)
	if err != nil {
		return false
	}
	return resp.Body.Close() == nil
}

// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/netif"
)

// A request can pass the door just before its token is revoked: the revocation
// finds no run to stop yet, so the start has to look again.
func TestARunWhoseTokenIsRevokedWhileItStartsIsStopped(t *testing.T) {
	ifaces, err := netif.DetectInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skip("no network interface available")
	}
	s := newTestServer(t)
	s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	executor := &blockingCancelableExecutor{
		cancelled: make(chan struct{}), done: make(chan struct{}), started: make(chan struct{}),
	}
	t.Cleanup(executor.Cancel)
	s.UseTestExecutorResolver(func(string) (TestExecutorFactory, bool) {
		return func(string) (TestExecutor, error) { return executor, nil }, true
	})
	_, token, err := s.apiTokens.Create("load", apitoken.Run, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.apiTokens.Revoke(token.ID); err != nil {
		t.Fatal(err)
	}
	body := `{"interface":"` + ifaces[0].Name + `","peer":"192.0.2.9","tests":[{"testType":"rfc2544_throughput"}]}`
	r := httptest.NewRequest(http.MethodPost, "/api/v1/test/start", strings.NewReader(body))
	w := httptest.NewRecorder()
	s.handleTestStart(w, r.WithContext(context.WithValue(r.Context(), apiTokenKey{}, token)))
	if w.Code != http.StatusOK {
		t.Fatalf("start: status %d: %s", w.Code, w.Body)
	}
	if got := s.snapshotStats().TestStatus; got != statusCancelled {
		t.Errorf("the run of a revoked token is %s, want it cancelled", got)
	}
}

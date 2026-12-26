// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"

	"github.com/MustardSeedNetworks/roots/pkg/supervise"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// BackgroundComponents owns the long-lived background goroutines attached to a
// running Server — the lifecycle scoped to Run rather than to construction.
// They register here so there is a single ordered Start/Stop seam instead of
// goroutines launched ad hoc inside Run.
//
// Unlike seed's BackgroundComponents — which holds detached feature services
// (the reporting scheduler, the Wi-Fi visibility loop) — stem's loops read
// live Server state (connections, campaigns), so the holder keeps a
// back-reference to the Server it coordinates rather than owning standalone
// services. See ADR-0005.
//
// Construction-scoped cleanup goroutines (the rate limiters, CSRF manager and
// auth manager created in NewServer) are NOT owned here: they outlive Run and
// must be stopped by Server.Shutdown even when Run was never called (the test
// suite constructs servers and calls Shutdown directly). Mixing them in would
// leak those goroutines whenever Start was skipped.
type BackgroundComponents struct {
	srv     *Server
	workers []backgroundWorker
	group   *supervise.Group
}

// backgroundWorker is one named long-lived loop. The name is what an operator
// reads in the log line when the worker faults, so it is the component's
// name, not the function's.
type backgroundWorker struct {
	name string
	run  func(context.Context)
}

// startWork starts everything that works without a request: the background
// goroutines (#296), the session port of a pairing, the update check and the
// reflector. All of them save things, so it runs only once the server serves. Until
// then an updater may take the data for data that nobody has worked with, and put the
// older data back without a copy. ctx is the server's, so that they end with it;
// Shutdown also stops the background goroutines and waits for them.
func (s *Server) startWork(ctx context.Context) {
	s.background = newBackgroundComponents(s)
	s.background.Start(ctx)
	s.resumePairing(ctx)
	go s.updates.Run(ctx)
	s.startReflectorAtBoot(ctx)
}

// newBackgroundComponents returns a holder bound to srv. Nothing is started
// until Start is called.
func newBackgroundComponents(srv *Server) *BackgroundComponents {
	b := &BackgroundComponents{
		srv: srv,
		workers: []backgroundWorker{
			{name: "connection-refresher", run: srv.runConnectionRefresher},
			{name: "reflector-update-pauser", run: srv.runReflectorUpdatePauser},
			{name: "campaign-scheduler", run: srv.runCampaignScheduler},
		},
	}
	return b
}

// backgroundRestarts is how many times a faulted background loop is restarted
// before the group gives up on it. These loops are resumable — a ticker and a
// token rotation, both stateless between iterations — so a transient fault
// should not cost the daemon that loop for the rest of its life.
// A loop that faults every time stops after this many tries rather than
// spinning, and the supervisor logs the one line that says so.
const backgroundRestarts = 3

// Start launches the background goroutines. Each runs under a context derived
// from ctx, so cancelling ctx (server shutdown signal) or calling Stop both
// terminate them; the WaitGroup lets Stop block until they have fully exited.
// Start is not safe to call twice.
func (b *BackgroundComponents) Start(ctx context.Context) {
	group := supervise.New(logging.WithComponentLogger("background"))
	for _, w := range b.workers {
		group.Add(w.name, supervise.RestartN(backgroundRestarts), func(workerCtx context.Context) error {
			w.run(workerCtx)
			return nil
		})
	}
	b.group = group
	group.Start(ctx)

	logging.Debug("background components started")
}

// Stop cancels the background goroutines and blocks until they have exited.
// It is safe to call when Start was never invoked (no-op) and idempotent.
func (b *BackgroundComponents) Stop() {
	if b.group == nil {
		return
	}
	group := b.group
	b.group = nil
	// The caller's deadline for the ordered stop is the server's own
	// shutdown timeout, applied by Server.Shutdown around this call; the
	// workers here all return on context cancellation, so a bound of their
	// own would only invent a second timeout to disagree with it.
	if err := group.Stop(context.Background()); err != nil {
		logging.Warn("background components did not stop cleanly", "error", err.Error())
	}
	logging.Debug("background components stopped")
}

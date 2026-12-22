// SPDX-License-Identifier: BUSL-1.1

package api

// Publication of the local connection descriptor (#1166). `stem test` and
// `stem reflect` control the daemon rather than opening their own dataplane,
// and a systemd unit has no operator to prompt — or any way to know which
// port the daemon ended up on once fallback (#69) has walked it. The daemon
// therefore publishes both facts, owner-only, in its data directory. See
// internal/daemonconn.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/session"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// connRefreshInterval republishes well inside the credential's lifetime, so a
// CLI never reads one that is about to expire mid-run. pkg/session keeps the
// one before, so a command still holding it is not cut off.
const connRefreshInterval = session.LocalTTL / 2

// certificateCheckInterval is how soon a certificate the listener reloaded
// from disk reaches the descriptor. Until it does, the CLI's pin refuses the
// daemon, so this stays close to the listener's own two-second file poll.
const certificateCheckInterval = 5 * time.Second

// publishConnection mints a fresh CLI credential and publishes it alongside
// the URL this daemon bound, replacing any descriptor it published earlier.
// An unclaimed daemon has no account to speak for: it publishes its URL
// marked setup-pending, with no token, and setup republishes with one.
func (s *Server) publishConnection(baseURL string) error {
	fingerprint := s.servedFingerprint()
	if fingerprint == "" {
		return errors.New("no certificate is being served to pin")
	}
	descriptor := daemonconn.Descriptor{
		URL:            baseURL,
		TLSFingerprint: fingerprint,
		SetupPending:   s.needsInitialSetup(),
	}
	if !descriptor.SetupPending {
		local, issueErr := s.sessions.IssueLocal(s.authManager.GetUsername())
		if issueErr != nil {
			return fmt.Errorf("mint the CLI credential: %w", issueErr)
		}
		descriptor.Token = local.Token
	}
	trust, err := auth.Trust(s.dataDir)
	if err != nil {
		return err
	}
	if publishErr := daemonconn.Publish(s.dataDir, descriptor, trust); publishErr != nil {
		return fmt.Errorf("publish daemon descriptor: %w", publishErr)
	}
	s.publishedURL.Store(&baseURL)
	s.publishedPin.Store(&fingerprint)
	return nil
}

// republishOnCertificateChange republishes when the listener now serves a
// certificate other than the one the descriptor pins.
func (s *Server) republishOnCertificateChange() {
	pinned := s.publishedPin.Load()
	if pinned == nil || *pinned == s.servedFingerprint() {
		return
	}
	s.republishConnection()
}

// republishConnection replaces a published CLI credential after a change that
// ended it (the account epoch moved on at setup or recovery). Without one
// published, there is nothing to replace.
func (s *Server) republishConnection() {
	baseURL := s.publishedURL.Load()
	if baseURL == nil {
		return
	}
	if err := s.publishConnection(*baseURL); err != nil {
		logging.Error("failed to republish the CLI credential", "error", err)
	}
}

// withdrawConnection removes a descriptor this daemon published. One
// published by something else is left alone: the test suite and a running
// daemon can share a data directory, and deleting a live daemon's credential
// on the way out of an unrelated Shutdown would break it.
func (s *Server) withdrawConnection() {
	if s.publishedURL.Load() == nil {
		return
	}
	if err := daemonconn.Withdraw(s.dataDir); err != nil {
		logging.Warn("failed to withdraw daemon descriptor", "error", err)
		return
	}
	s.publishedURL.Store(nil)
}

// runConnectionRefresher rotates the published token, and republishes after a
// certificate reload, until ctx is cancelled.
func (s *Server) runConnectionRefresher(ctx context.Context) {
	ticker := time.NewTicker(connRefreshInterval)
	defer ticker.Stop()
	certificates := time.NewTicker(certificateCheckInterval)
	defer certificates.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-certificates.C:
			s.republishOnCertificateChange()
		case <-ticker.C:
			baseURL := s.publishedURL.Load()
			if baseURL == nil {
				continue
			}
			if err := s.publishConnection(*baseURL); err != nil {
				logging.Error("failed to rotate daemon descriptor", "error", err)
			}
		}
	}
}

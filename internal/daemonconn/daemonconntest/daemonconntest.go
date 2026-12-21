// SPDX-License-Identifier: BUSL-1.1

// Package daemonconntest publishes daemon descriptors for tests, with the
// securedir trust of the test process standing in for the daemon's.
package daemonconntest

import (
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
)

// Publish writes d into dataDir as a daemon running as this process would.
func Publish(t testing.TB, dataDir string, d daemonconn.Descriptor) {
	t.Helper()
	if err := TryPublish(dataDir, d); err != nil {
		t.Fatalf("publish daemon descriptor: %v", err)
	}
}

// TryPublish is Publish for a test that expects the descriptor to be refused.
func TryPublish(dataDir string, d daemonconn.Descriptor) error {
	trust, err := credstore.ProcessTrust()
	if err != nil {
		return err
	}
	return daemonconn.Publish(dataDir, d, trust)
}

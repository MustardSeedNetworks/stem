// SPDX-License-Identifier: BUSL-1.1

//go:build linux

package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
)

// recordApprovalAction is the root helper's entry point, which
// stem-interface-approve@.service runs for one connection on its socket.
const recordApprovalAction = "record-approval"

// recordApproval serves the socket connection systemd passes on stdin. A
// refused request is logged and answered, not an error, so a bad request
// does not leave a failed unit behind.
func recordApproval() error {
	// Stdout is the connection: the journal line goes to stderr.
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	peer, request, reply, err := ifapproval.Product().ServeHelper(os.Stdin, os.Stdout)
	if err != nil {
		return fmt.Errorf("%w (stem-interface-approve@.service runs this)", err)
	}
	level := slog.LevelInfo
	if !reply.Done() {
		level = slog.LevelWarn
	}
	logger.Log(context.Background(), level, fmt.Sprintf("Interface approval request %q from uid %d pid %d: %s: %s",
		request, peer.UID, peer.PID, reply.Verdict, reply.Message),
		"event", "interface.approval_helper")
	return nil
}

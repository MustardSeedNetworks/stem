// SPDX-License-Identifier: BUSL-1.1

//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/user"
	"strconv"

	"github.com/MustardSeedNetworks/foundation/pkg/ifpolicy"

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
	conn, err := net.FileConn(os.Stdin)
	if err != nil {
		return fmt.Errorf("stdin is not the socket connection systemd passes "+
			"(stem-interface-approve@.service runs this): %w", err)
	}
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		_ = conn.Close()
		return errors.New("stdin is not a unix socket connection")
	}

	var peer ifpolicy.Peer
	var request string
	var reply ifpolicy.Reply
	if recorder, setupErr := approvalRecorder(); setupErr != nil {
		reply = ifpolicy.Answer(unixConn, ifpolicy.Reply{Verdict: ifpolicy.VerdictFailed, Message: setupErr.Error()})
	} else {
		peer, request, reply = recorder.Serve(unixConn)
	}
	// The daemon sees the reply end only once every descriptor on the
	// connection is closed: the copy FileConn made, stdin and stdout.
	_ = unixConn.Close()
	_ = os.Stdin.Close()
	_ = os.Stdout.Close()

	level := slog.LevelInfo
	if !reply.Done() {
		level = slog.LevelWarn
	}
	logger.Log(context.Background(), level, fmt.Sprintf("Interface approval request %q from uid %d pid %d: %s: %s",
		request, peer.UID, peer.PID, reply.Verdict, reply.Message),
		"event", "interface.approval_helper")
	return nil
}

// approvalRecorder is the installed helper's recorder: the root-owned file,
// root trust, and the stem account as the only peer.
func approvalRecorder() (ifpolicy.Recorder[string], error) {
	if os.Geteuid() != 0 {
		return ifpolicy.Recorder[string]{}, errors.New(
			"record-approval writes the root-owned interface approvals file and must run as root")
	}
	account, err := user.Lookup(ifapproval.ServiceAccount)
	if err != nil {
		return ifpolicy.Recorder[string]{}, fmt.Errorf("look up the %s service account: %w",
			ifapproval.ServiceAccount, err)
	}
	uid, err := strconv.ParseUint(account.Uid, 10, 32)
	if err != nil {
		return ifpolicy.Recorder[string]{}, fmt.Errorf("uid %q of the %s account: %w",
			account.Uid, ifapproval.ServiceAccount, err)
	}
	return ifpolicy.Recorder[string]{
		File: ifpolicy.File[string]{
			Path: ifapproval.DefaultPath(), Trust: ifpolicy.OperatorTrust(), Codec: ifpolicy.Names{},
		},
		AllowedUID: uint32(uid),
		Interfaces: ifpolicy.HostInterfaces,
	}, nil
}

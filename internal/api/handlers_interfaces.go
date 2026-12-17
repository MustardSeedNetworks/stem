// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
	"github.com/MustardSeedNetworks/foundation/pkg/ifpolicy"

	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/netif"
)

// maxApprovalBodySize caps an approval body: one interface name.
const maxApprovalBodySize = 4 << 10

// InterfaceApprovalRequest is the body of POST /api/v1/interfaces/approvals.
type InterfaceApprovalRequest struct {
	Name string `json:"name"`
}

// InterfaceApprovalResponse reports what the approval did: "added", or
// "present" when the interface was already approved.
type InterfaceApprovalResponse struct {
	Name    string `json:"name"`
	Outcome string `json:"outcome"`
}

// handleInterfaces lists every interface this host offers for testing, each
// marked with whether an administrator approved Stem to use it.
func (s *Server) handleInterfaces(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	ifaces, err := netif.DetectInterfaces()
	if err != nil {
		writeError(w, r, mapStartError(err))
		return
	}
	approved, err := s.interfaces.Approved()
	if err != nil {
		writeError(w, r, s.approvalsUnreadable(err))
		return
	}
	for i := range ifaces {
		ifaces[i].Approved = slices.Contains(approved, ifaces[i].Name)
	}

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, ifaces)
}

// handleInterfaceApproval records an administrator's approval of one host
// interface and applies it at once: the daemon reads the approvals on every
// run, so nothing restarts. requireStepUp has confirmed the password.
func (s *Server) handleInterfaceApproval(w http.ResponseWriter, r *http.Request) {
	claims, err := s.extractClaims(r)
	if err != nil {
		writeError(w, r, mapAuthError(err))
		return
	}
	var req InterfaceApprovalRequest
	if !decodeJSONStrict(w, r, &req, maxApprovalBodySize) {
		return
	}
	if !s.validateInterfaceForTest(w, r, req.Name) {
		return
	}

	outcome, err := s.interfaces.Approve(r.Context(), req.Name)
	if err != nil {
		logging.Warn("Interface approval not recorded",
			"event", "interface.approval_failed", "user", claims.Username,
			"interface", req.Name, "error", err)
		writeError(w, r, s.approvalFailure(req.Name, err))
		return
	}
	logging.Info("Interface approved for test traffic",
		"event", "interface.approved", "user", claims.Username,
		"interface", req.Name, "outcome", string(outcome),
		"client_ip", logging.SecurityClientIP(r, s.trustedProxies))
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK,
		InterfaceApprovalResponse{Name: req.Name, Outcome: string(outcome)})
}

// requireApprovedInterface refuses an interface no administrator approved.
// Every run checks it just before it opens the interface, so a new approval
// applies without a restart and a withdrawn one stops the next run.
func (s *Server) requireApprovedInterface(name string) error {
	approved, err := s.interfaces.IsApproved(name)
	if err != nil {
		return s.approvalsUnreadable(err)
	}
	if !approved {
		return interfaceNotApproved(name)
	}
	return nil
}

// interfaceNotApproved is the refusal the UI answers with the approval
// prompt; its code tells it apart from every other refusal.
func interfaceNotApproved(name string) *apierr.Error {
	return apierr.New(
		apierr.InterfaceNotApproved,
		fmt.Sprintf("Interface %s needs administrator approval before Stem sends test traffic on it.", name),
		fmt.Sprintf("An administrator approves it once in the web UI: choose Approve beside this error, or open "+
			"Settings > Daemon > Interfaces, and confirm with the password. Without the web UI, run `%s` on this host.",
			ifapproval.Command(name)),
	).WithField("interface")
}

// approvalsUnreadable is an approvals file Stem will not trust or cannot
// parse: nothing is approved until the operator fixes it.
func (s *Server) approvalsUnreadable(err error) *apierr.Error {
	path := s.interfaces.Path()
	if errors.Is(err, ifpolicy.ErrUntrusted) {
		return apierr.Wrap(err, apierr.ConfigInvalid,
			fmt.Sprintf("The interface approvals file %s is not trusted, so no interface is approved.", path),
			fmt.Sprintf("Make it owned by the administrator account and writable only by it "+
				"(`sudo chown root %s && sudo chmod 644 %s`), then retry.", path, path))
	}
	return apierr.Wrap(err, apierr.ConfigInvalid,
		fmt.Sprintf("The interface approvals file %s cannot be read, so no interface is approved.", path),
		"Fix or remove the line the service log (`stem logs`) names: the file holds one interface name per line.")
}

// approvalFailure turns a failed approval into the next step: the exact
// command when this daemon cannot record approvals itself.
func (s *Server) approvalFailure(name string, err error) error {
	if errors.Is(err, ifapproval.ErrNeedsOperator) {
		hint := fmt.Sprintf("Run `%s` on this host, then choose the interface again.", ifapproval.Command(name))
		if helper := ifapproval.HelperHint(); helper != "" {
			hint = fmt.Sprintf("Run `%s` on this host, or turn the approval helper on with `%s`, "+
				"then choose the interface again.", ifapproval.Command(name), helper)
		}
		return apierr.Wrap(err, apierr.PermissionDenied,
			"This Stem service cannot record interface approvals itself.", hint)
	}
	if refused, ok := errors.AsType[*ifapproval.RefusedError](err); ok {
		if refused.Reply.Verdict == ifpolicy.VerdictNotFound {
			return interfaceMissing(name).WithCause(err)
		}
		if refused.Reply.Verdict == ifpolicy.VerdictUntrusted {
			return s.approvalsUnreadable(fmt.Errorf("%w: %s", ifpolicy.ErrUntrusted, refused.Reply.Message))
		}
		return apierr.Wrap(err, apierr.Internal,
			"The approval helper did not record the approval: "+refused.Reply.Message+".",
			fmt.Sprintf("Check its journal (`journalctl -u 'stem-interface-approve@*'`), or run `%s`.",
				ifapproval.Command(name)))
	}
	if errors.Is(err, ifpolicy.ErrUntrusted) || errors.Is(err, ifpolicy.ErrMalformed) {
		return s.approvalsUnreadable(err)
	}
	return storageError(err, "The interface approval")
}

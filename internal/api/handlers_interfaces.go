// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"slices"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/ifpolicy"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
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
	approved, err := s.interfaces.Load()
	if err != nil {
		writeError(w, r, s.approvalsUnreadable(err))
		return
	}
	for i := range ifaces {
		ifaces[i].Approved = slices.Contains(approved, ifaces[i].Name)
	}

	s.addLinkSpeeds(ifaces)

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
	if err = checkInterfaceExists(req.Name); err != nil {
		writeError(w, r, err)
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
	return refuse(
		apierr.InterfaceNotApproved,
		i18n.RefusedInterfaceNotApproved,
		apierr.Values{valueInterface: name, "command": ifapproval.Command(name)},
	).WithField("interface")
}

// approvalsUnreadable is an approvals file Stem will not trust or cannot
// parse: nothing is approved until the operator fixes it.
func (s *Server) approvalsUnreadable(err error) *apierr.Error {
	path := s.interfaces.Path()
	if errors.Is(err, ifpolicy.ErrUntrusted) {
		if runtime.GOOS == "windows" {
			return refuse(apierr.ConfigInvalid, i18n.RefusedApprovalsUntrustedWindows, apierr.Values{"path": path}).
				WithCause(err)
		}
		return refuse(apierr.ConfigInvalid, i18n.RefusedApprovalsUntrusted,
			apierr.Values{"path": path, "aside": ifapproval.FileName + ".untrusted"}).WithCause(err)
	}
	return refuse(apierr.ConfigInvalid, i18n.RefusedApprovalsUnreadable, apierr.Values{"path": path}).WithCause(err)
}

// approvalNeedsOperator refuses for a daemon that can record no approval of name: the
// Linux package turns the root helper on, and any other install records it with the command.
func approvalNeedsOperator(name string) *apierr.Error {
	command := "stem interface approve " + name
	if runtime.GOOS != "linux" {
		return refuse(apierr.PermissionDenied, i18n.RefusedApprovalByCommand, apierr.Values{"command": command})
	}
	return refuse(apierr.PermissionDenied, i18n.RefusedApprovalHelperOff,
		apierr.Values{"command": command, "unit": ifapproval.SocketUnit})
}

// approvalFailure turns a failed approval into the next step.
func (s *Server) approvalFailure(name string, err error) error {
	if errors.Is(err, ifpolicy.ErrNeedsOperator) {
		return approvalNeedsOperator(name).WithCause(err)
	}
	if refused, ok := errors.AsType[*ifpolicy.RefusedError](err); ok {
		if refused.Reply.Verdict == ifpolicy.VerdictNotFound {
			return interfaceMissing(name).WithCause(err)
		}
		if refused.Reply.Verdict == ifpolicy.VerdictUntrusted {
			return s.approvalsUnreadable(fmt.Errorf("%w: %s", ifpolicy.ErrUntrusted, refused.Reply.Message))
		}
		return refuse(apierr.Internal, i18n.RefusedApprovalNotRecorded, nil).WithCause(err)
	}
	if errors.Is(err, ifpolicy.ErrUntrusted) || errors.Is(err, ifpolicy.ErrMalformed) {
		return s.approvalsUnreadable(err)
	}
	return storageError(err, "the interface approval")
}

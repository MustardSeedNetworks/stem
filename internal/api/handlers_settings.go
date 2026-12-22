// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/api/sse"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/netif"
)

// handleSettings handles settings get/update.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.statsMu.RLock()
		mode := s.mode
		iface := s.selectedIface
		s.statsMu.RUnlock()

		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, SettingsResponse{
			Mode:      mode,
			Interface: iface,
			Theme:     "system",
		})

	case http.MethodPost:
		var update SettingsUpdate
		if !decodeJSONStrict(w, r, &update, maxRequestBodySize) {
			return
		}

		if update.Interface != "" {
			// Validate that the interface exists.
			if !validateInterfaceExists(w, r, update.Interface) {
				return
			}

			s.statsMu.Lock()
			s.selectedIface = update.Interface
			s.statsMu.Unlock()
			logging.Info("interface selected", "interface", update.Interface)
		}

		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, StatusResponse{Status: "updated"})

	default:
		writeMethodNotAllowed(w, r)
	}
}

// handleMode handles mode switching between reflector and test_master.
//
// GET returns the current mode. POST validates the request body and
// switches modes, performing the role-change side effects in this
// order:
//
//  1. Reject unknown mode values (400).
//  2. If the binary cannot support the requested mode on this platform
//     (e.g. reflector on macOS / Windows pure-Go builds), reject with
//     403 and a reason from the dataplane availability probe — the
//     same probe /api/v1/capabilities uses.
//  3. If the requested mode equals the current mode, save it as the
//     operator's choice and return 200 with previous == new; nothing
//     that runs is touched.
//  4. Save the role, so the daemon starts in it after a restart. A role
//     that cannot be saved is refused and nothing changes.
//  5. Tear down any running role-bound work before swapping the mode
//     flag: stop the active reflector executor (if any) and cancel any
//     running / starting test. This mirrors the user-facing semantics
//     described by the RoleChip confirm dialog ("any in-progress test
//     will be cancelled").
//  6. Update [Server.mode] under the stats lock.
//  7. Emit an api.mode.changed audit log line with previous, new, and
//     caller IP so operators can trace role flips.
//
// Returns a [ModeUpdateResponse] with the new mode plus the previous
// mode it replaced.
func (s *Server) handleMode(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.statsMu.RLock()
		mode := s.mode
		s.statsMu.RUnlock()
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, ModeResponse{Mode: mode})

	case http.MethodPost:
		s.handleModeUpdate(w, r)

	default:
		writeMethodNotAllowed(w, r)
	}
}

// handleModeUpdate is the POST branch of [Server.handleMode], split out
// to keep the dispatch handler well within the cyclomatic-complexity
// budget enforced by golangci-lint.
func (s *Server) handleModeUpdate(w http.ResponseWriter, r *http.Request) {
	var req ModeRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	// The accepted values live on the DTO as `oneof=reflector test_master`.
	// They used to be repeated here as an if, which is how the tag and the
	// check get to disagree.
	if !validateStruct(w, r, &req) {
		logging.Warn("mode update failed: invalid mode", "mode", req.Mode)
		return
	}

	// Only the reflector role needs the dataplane to be adopted; the daemon
	// boots as test_master and must be able to return to it anywhere.
	if req.Mode == modeReflector && s.refuseWithoutDataplane(w, r, "mode update") {
		return
	}
	s.testRunMu.Lock()
	defer s.testRunMu.Unlock()
	s.reflectorMu.Lock()
	defer s.reflectorMu.Unlock()

	s.statsMu.RLock()
	oldMode := s.mode
	state := savedReflectorState{ReflectorConfig: s.reflectorConfig, Mode: s.bootMode}
	s.statsMu.RUnlock()

	if state.Mode != req.Mode {
		state.Mode = req.Mode
		if err := s.saveReflectorState(state); err != nil {
			writeError(w, r, storageError(err, "The role"))
			return
		}
	}

	// No-op same-mode: short-circuit before tearing anything down.
	// The audit trail still logs nothing because nothing changed.
	if oldMode == req.Mode {
		resp := ModeUpdateResponse{
			Status:   "unchanged",
			Mode:     req.Mode,
			Previous: oldMode,
		}
		// Broadcast even on "unchanged" so a browser tab that missed
		// the original change still gets a confirmation frame.
		s.sseBroadcaster.Publish(sse.Frame{Type: "mode_changed", Payload: resp})
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, resp)
		return
	}

	// Side effects of a real role change: stop the active reflector
	// (if any) and cancel any running / starting test. We do this
	// before flipping the mode flag so observers (e.g. the stats
	// handler) never see a window where the mode says "test_master"
	// while the reflector executor is still alive.
	s.teardownForModeSwitch()

	s.statsMu.Lock()
	s.mode = req.Mode
	s.statsMu.Unlock()

	logging.Info("api.mode.changed",
		"previous", oldMode,
		"new", req.Mode,
		"caller_ip", logging.GetClientIP(r),
	)

	resp := ModeUpdateResponse{
		Status:   "updated",
		Mode:     req.Mode,
		Previous: oldMode,
	}
	// Push to every connected SSE subscriber so other browser tabs /
	// CLI watchers see the mode change in real time (#296).
	s.sseBroadcaster.Publish(sse.Frame{Type: "mode_changed", Payload: resp})
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, resp)
}

// teardownForModeSwitch stops the running reflector (if any) and
// cancels any in-progress test. Called from the mode-update path
// before swapping s.mode so the binary never serves a request from an
// inconsistent state (e.g. mode=test_master with a live reflector
// executor still attached).
//
// This is intentionally narrower than [Server.Shutdown]: it does not
// touch the rate limiters, auth manager, or HTTP server. It only
// reverses the side effects of the previous role.
func (s *Server) teardownForModeSwitch() {
	s.statsMu.Lock()
	exec := s.reflectorExec
	testExec := s.activeTestExec
	wasRunning := s.testStatus == statusRunning || s.testStatus == statusStarting
	if wasRunning {
		s.testRunID++
		s.activeTestExec = nil
		s.testStatus = statusCancelled
		s.currentTest = ""
		s.currentRunID = ""
		s.currentModule = ""
		s.cancelRunPlanLocked("Run plan cancelled by role change")
	}
	if exec != nil {
		s.reflectorExec = nil
	}
	releaseReflector := s.takeReflectorReleaseLocked()
	s.statsMu.Unlock()

	if cancellable, ok := testExec.(interface{ Cancel() }); ok {
		cancellable.Cancel()
	}
	if exec != nil {
		logging.Info("stopping reflector for mode switch")
		exec.Stop()
	}
	releaseReflector()
	if wasRunning {
		logging.Info("test cancelled for mode switch")
	}
}

// validateInterfaceExists checks if an interface exists and returns false if not (writing error to response).
func validateInterfaceExists(w http.ResponseWriter, r *http.Request, ifaceName string) bool {
	ifaces, detectErr := netif.DetectInterfaces()
	if detectErr != nil {
		writeError(w, r, mapStartError(detectErr))
		return false
	}

	for _, iface := range ifaces {
		if iface.Name == ifaceName {
			return true
		}
	}

	writeError(w, r, interfaceMissing(ifaceName))
	return false
}

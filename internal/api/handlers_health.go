// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

// handleHealth returns server health status.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, HealthResponse{
		Status:  "healthy",
		Version: version.GetVersion(),
		Commit:  version.GetCommit(),
		Product: "Stem",
		Company: "Mustard Seed Networks",
		Uptime:  int64(time.Since(s.startTime).Seconds()),
	})
}

// handleStats returns current runtime statistics.
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, s.snapshotStats())
}

// snapshotStats builds the runtime view /api/v1/stats reports.
//
// The run ID comes from the plan when there is one and from the run itself
// otherwise: a reflector is a single-step run with no plan, and reporting no
// ID for it left the CLI and the web UI unable to agree on the run they were
// both watching (#1193).
func (s *Server) snapshotStats() Stats {
	s.statsMu.RLock()
	defer s.statsMu.RUnlock()

	stats := *s.stats
	stats.Uptime = int64(time.Since(s.startTime).Seconds())
	stats.TestStatus = s.testStatus
	stats.ErrorMessage = s.testError.Message
	stats.ErrorHint = s.testError.Hint
	stats.Failure = s.testError.Failure
	if s.currentTest != "" {
		currentTest := s.currentTest
		stats.CurrentTest = &currentTest
	}
	stats.SuiteID = s.currentRunID
	s.runPlan.describe(&stats)
	if s.reflectorExec != nil {
		if path, ok := s.reflectorExec.PacketPath(); ok {
			stats.ReflectorPacketPath = &path
		}
	}

	return stats
}

// handleHealthLive is the Kubernetes liveness probe endpoint.
// Returns 200 OK if the server process is running.
func (s *Server) handleHealthLive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, LivenessResponse{
		Status: "ok",
	})
}

// handleHealthReady is the Kubernetes readiness probe endpoint.
// Returns 200 OK if the server is ready to accept traffic.
func (s *Server) handleHealthReady(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	report := s.readiness()
	httpStatus := http.StatusOK
	if report.Status != readinessReady {
		httpStatus = http.StatusServiceUnavailable
	}
	apierr.WriteJSON(w, r, logging.Get(), httpStatus, report)
}

const readinessReady = "ready"

// readinessWarning is the status of a check that found something to put right and
// does not make the daemon not ready.
const readinessWarning = "warning"

// readiness runs the checks the probe and the support bundle report:
// authentication, the license manager, the server itself and the reflector's
// saved settings.
func (s *Server) readiness() ReadinessResponse {
	checks := make(map[string]ReadinessCheck)
	allHealthy := true

	// Check auth manager readiness.
	if s.authManager != nil {
		checks["auth"] = ReadinessCheck{Status: "ok", Error: ""}
	} else {
		checks["auth"] = ReadinessCheck{Status: "error", Error: "auth manager not initialized"}
		allHealthy = false
	}

	// Without a usable license Stem runs with the Free features, so this never
	// makes it not ready.
	switch {
	case s.licenseManager == nil:
		checks["license"] = ReadinessCheck{
			Status: readinessWarning, Error: "licensing cannot start on this host; `stem license` says why",
		}
	case !s.licenseManager.LoadStatus().Usable():
		checks["license"] = ReadinessCheck{
			Status: readinessWarning, Error: "the saved license cannot be used; `stem license` says why",
		}
	default:
		checks["license"] = ReadinessCheck{Status: "ok", Error: ""}
	}

	// Check that server has started properly.
	if s.startTime.IsZero() {
		checks["server"] = ReadinessCheck{Status: "error", Error: "server not started"}
		allHealthy = false
	} else {
		checks["server"] = ReadinessCheck{Status: "ok", Error: ""}
	}

	// The probe needs no credential, so it names the file and not where it is.
	s.statsMu.RLock()
	stateUnreadable := s.stateUnreadable
	s.statsMu.RUnlock()
	if stateUnreadable {
		checks["reflector"] = ReadinessCheck{
			Status: "error",
			Error:  "the reflector is not running: " + reflectorStateFile + " cannot be read; Stem's log says why",
		}
		allHealthy = false
	}

	status := readinessReady
	if !allHealthy {
		status = "not_ready"
	}
	return ReadinessResponse{Status: status, Checks: checks}
}

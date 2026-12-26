// SPDX-License-Identifier: BUSL-1.1

package api

// Run history: every run that ended, kept on disk by internal/runstore, so a
// result outlives a restart and is the same in every browser.

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
)

// runOrigin is what a run's record says about its start. The zero value is no
// run, and it is reset when the run is recorded, so one run is stored once.
type runOrigin struct {
	id        string
	iface     string
	peer      string
	peerPort  uint16
	device    runDevice
	startedBy requester
}

// requester is who asked for a run; the zero value is the daemon itself.
type requester struct {
	account string
	token   apitoken.Token // the API token the request came with, if it did
	// campaign is the one the run belongs to, "" for a run of its own (holdRuns).
	campaign string
	// probe is a short run that only finds out whether a device answers. It is
	// not kept in the history; awaitRun returns its record.
	probe bool
}

// RunList is the run history, newest first. A run carries its result only when
// the request asked for results.
type RunList struct {
	Runs []runstore.Record `json:"runs"`
	// Limit is how many runs Stem keeps; the oldest is removed first.
	Limit   int      `json:"limit"`
	LeftOut *LeftOut `json:"leftOut,omitempty"`
}

// LeftOut is what a list does not show, since another version of Stem wrote the files or
// they are damaged.
type LeftOut struct {
	Count int `json:"count"`
	// Folder is where the files are. Stem changes nothing in them.
	Folder string `json:"folder"`
}

func leftOut(count int, folder string) *LeftOut {
	if count == 0 {
		return nil
	}
	return &LeftOut{Count: count, Folder: folder}
}

// runRoutes serve the run history. An API token reads it. Deleting is not
// undone by anything, so only the browser can, and the UI asks first.
func (s *Server) runRoutes() []route.Route {
	methods := []string{http.MethodGet, http.MethodDelete}
	return []route.Route{
		{
			Path:    "/api/v1/runs",
			Handler: s.handleRuns,
			Methods: methods,
			Auth:    true,
			CSRF:    true,
			Scope:   ScopeRead,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/runs/{id}",
			Handler: s.handleRun,
			Methods: methods,
			Auth:    true,
			CSRF:    true,
			Scope:   ScopeRead,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/report-key",
			Handler: s.handleReportKey,
			Methods: []string{http.MethodGet},
			Auth:    true,
			Scope:   ScopeRead,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/runs/{id}/report",
			Handler: s.handleRunReport,
			Methods: []string{http.MethodPost},
			Auth:    true,
			CSRF:    true,
			Scope:   ScopeReadPost,
			Feature: license.FeatureReports,
			Limiter: limitAPI,
		},
	}
}

// openRuns opens the run history under dataDir. A history that cannot be read
// is reported and the daemon runs on: it is a record of measurements, not a
// condition for making them.
func openRuns(dataDir string, trust securedir.Options) (*runstore.Store, error) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(abs, runstore.DirName)
	runs, err := runstore.Open(dir, trust)
	if err != nil {
		logging.Error("the run history could not be read in full; a run that cannot be saved is kept until Stem stops",
			"event", "run.history_unreadable", "path", dir, "error", err)
	}
	return runs, nil
}

// recordRunLocked stores a run that has ended. The run is readable as soon as
// statsMu is released; the write to disk follows without holding it. Callers
// hold statsMu.
func (s *Server) recordRunLocked(result *TestResultResponse) {
	origin := s.runOrigin
	if s.runs == nil || origin.id == "" {
		return
	}
	s.runOrigin = runOrigin{}
	encoded, err := json.Marshal(result)
	if err != nil {
		logging.Error("run result could not be encoded",
			"event", "run.record_failed", "suiteId", origin.id, "error", err)
		s.runEndedLocked(runstore.Record{ID: origin.id, Status: result.Status, Error: result.Error})
		return
	}
	record := runstore.Record{
		ID:          origin.id,
		TestType:    result.TestType,
		Module:      result.Module,
		Status:      result.Status,
		Verdict:     string(result.Verdict),
		Error:       result.Error,
		Failure:     result.Failure,
		StartedAt:   *result.StartedAt,
		CompletedAt: *result.CompletedAt,
		DurationMs:  *result.DurationMs,
		Interface:   origin.iface,
		Peer:        origin.peer,
		PeerPort:    origin.peerPort,
		DeviceID:    origin.device.id,
		Fingerprint: origin.device.fingerprint(),
		StartedBy:   origin.startedBy.account,
		APIToken:    origin.startedBy.token.Name,
		APITokenID:  origin.startedBy.token.ID,
		LimitMarks:  true,
		StemVersion: result.StemVersion,
		StemCommit:  result.StemCommit,
		Result:      encoded,
	}
	if result.LinkSpeed != nil {
		record.LinkSpeed = *result.LinkSpeed
	}
	if origin.startedBy.probe {
		s.runEndedLocked(record)
		return
	}
	save, err := s.runs.Add(record)
	s.runEndedLocked(record)
	if err != nil {
		logging.Error("run could not be recorded",
			"event", "run.record_failed", "suiteId", origin.id, "error", err)
		return
	}
	s.runWrites.Go(func() {
		if saveErr := save(); saveErr != nil {
			logging.Error("run could not be saved; it is lost when Stem stops",
				"event", "run.record_failed", "suiteId", origin.id, "error", saveErr)
		}
	})
}

// attributeRun records where a run with no plan (the reflector) sends its
// answers and who started it, the zero requester when the daemon did.
func (s *Server) attributeRun(iface string, startedBy requester) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	s.runOrigin.iface = iface
	s.runOrigin.startedBy = startedBy
}

// startedBy names who is behind a request that has passed authentication. An
// API token acts for the administrator, the one account there is.
func (s *Server) startedBy(r *http.Request) requester {
	by, _ := s.requesterOf(r)
	return by
}

// requesterOf is startedBy, or an error if the session has ended since the request
// was let in.
func (s *Server) requesterOf(r *http.Request) (requester, error) {
	if token, ok := apiTokenFrom(r.Context()); ok {
		return requester{account: s.authManager.GetUsername(), token: token}, nil
	}
	claims, err := s.extractClaims(r)
	if err != nil {
		return requester{}, err
	}
	return requester{account: claims.Username}, nil
}

// handleRuns lists the run history, with each run's result when the query says
// results=true, or clears it.
func (s *Server) handleRuns(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		if err := s.runs.Clear(); err != nil {
			writeError(w, r, runHistoryError(err, "The run history could not be cleared in full."))
			return
		}
		logging.Info("Run history cleared", "event", "run.history_cleared", "user", s.startedBy(r).account)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	withResults := false
	if raw := r.URL.Query().Get("results"); raw != "" {
		var err error
		if withResults, err = strconv.ParseBool(raw); err != nil {
			writeError(w, r, apierr.Invalid("results", "results must be true or false.",
				"Ask for /api/v1/runs?results=true to include every run's result, or leave it out."))
			return
		}
	}
	summaries := s.runs.List()
	list := RunList{
		Runs: make([]runstore.Record, 0, len(summaries)), Limit: runstore.Limit,
		LeftOut: leftOut(s.runs.Unread(), s.runs.Dir()),
	}
	for _, run := range summaries {
		record := runstore.Record{Run: withoutOldVerdict(run)}
		if withResults {
			var err error
			record, err = s.storedRun(run.ID)
			if errors.Is(err, runstore.ErrNotFound) {
				continue // removed since it was listed
			}
			if err != nil {
				writeError(w, r, runHistoryError(err, "A stored run could not be read."))
				return
			}
		}
		list.Runs = append(list.Runs, record)
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, list)
}

// handleRun answers one stored run with its result, or deletes it.
func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.Method == http.MethodDelete {
		if err := s.runs.Delete(id); err != nil {
			writeError(w, r, runHistoryError(err, "The run could not be deleted."))
			return
		}
		logging.Info("Run deleted", "event", "run.deleted", "suiteId", id, "user", s.startedBy(r).account)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	record, err := s.storedRun(id)
	if err != nil {
		writeError(w, r, runHistoryError(err, "The stored run could not be read."))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, record)
}

func runHistoryError(err error, message string) *apierr.Error {
	if errors.Is(err, runstore.ErrNotFound) {
		return apierr.Wrap(err, apierr.NotFound, "Stem holds no run with that ID.",
			"It may have been deleted, or removed to make room for newer runs. "+
				"Refresh the Results page to see the runs it holds.")
	}
	return apierr.Wrap(err, apierr.Internal, message,
		"Check that the `runs` folder in Stem's data directory belongs to the service, and the service log "+
			"(`stem logs`) for the cause, then retry.")
}

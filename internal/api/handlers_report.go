// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
)

// RunReportRequest is the choices for a PDF report of one stored run. The
// names are printed in the report as they are typed; Stem checks none of them
// and does not keep them.
type RunReportRequest struct {
	Language   string `json:"language"             validate:"required,oneof=en es"     jsonschema:"required,enum=en,enum=es"`
	Paper      string `json:"paper"                validate:"required,oneof=letter a4" jsonschema:"required,enum=letter,enum=a4"`
	Customer   string `json:"customer,omitempty"   validate:"max=100"`
	Site       string `json:"site,omitempty"       validate:"max=100"`
	Circuit    string `json:"circuit,omitempty"    validate:"max=100"`
	Technician string `json:"technician,omitempty" validate:"max=100"`
}

// reportMaker makes this Stem's reports, one at a time: laying one out and
// signing it is work for a processor that may be measuring.
type reportMaker struct {
	mu     sync.Mutex
	turn   chan struct{}  // holds one value while a report is being made
	signer *report.Signer // read, or made, for the first use
}

// begin waits for the turn to make a report. It returns the function that ends
// the turn, or false when the caller has gone.
func (m *reportMaker) begin(ctx context.Context) (func(), bool) {
	m.mu.Lock()
	if m.turn == nil {
		m.turn = make(chan struct{}, 1)
	}
	turn := m.turn
	m.mu.Unlock()
	select {
	case turn <- struct{}{}:
		return func() { <-turn }, true
	case <-ctx.Done():
		return nil, false
	}
}

// key opens the key that signs reports, making it if there is none. A failure
// is not kept, so a repaired key works at once.
func (m *reportMaker) key(dataDir string, trust securedir.Options) (*report.Signer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.signer != nil {
		return m.signer, nil
	}
	signer, made, err := report.OpenSigner(dataDir, trust)
	if err != nil {
		return nil, apierr.Wrap(err, apierr.Internal, "The key that signs reports could not be used.",
			"Check that the `report` folder in Stem's data directory belongs to the service, or restore it from a "+
				"backup, then retry.")
	}
	if made {
		// Reports signed before this, if there were any, carry another fingerprint.
		logging.Warn(
			"a new key to sign reports was made",
			"event",
			"report.key_made",
			"fingerprint",
			signer.Fingerprint(),
		)
	}
	m.signer = signer
	return signer, nil
}

// ReportKey is the public side of the key that signs this Stem's reports.
type ReportKey struct {
	// Fingerprint is what `stem report verify` prints for a report from here.
	Fingerprint string `json:"fingerprint"`
}

// handleReportKey answers with the fingerprint that the owner gives to whoever
// checks a report.
func (s *Server) handleReportKey(w http.ResponseWriter, r *http.Request) {
	signer, err := s.reports.key(s.dataDir, s.stateTrust)
	if err != nil {
		writeError(w, r, err)
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, ReportKey{Fingerprint: signer.Fingerprint()})
}

// handleRunReport answers a stored run as a signed PDF. It is a POST because
// the names in it do not belong in a URL; it changes nothing.
func (s *Server) handleRunReport(w http.ResponseWriter, r *http.Request) {
	options, signer, ok := s.reportOptions(w, r)
	if !ok {
		return
	}
	end, ok := s.reports.begin(r.Context())
	if !ok {
		return // nobody is waiting for the answer
	}
	defer end()
	id := r.PathValue("id")
	record, err := s.runs.Get(id)
	if err != nil {
		writeError(w, r, runHistoryError(err, "The stored run could not be read."))
		return
	}
	doc, err := runreport.Build(record, options)
	if errors.Is(err, runreport.ErrOtherVersion) && !record.LimitMarks {
		writeError(w, r, apierr.Wrap(err, apierr.Precondition,
			"This run cannot be reported. "+failed(i18n.RecordedBy(record.StemVersion)).Message,
			"Make the report from the new run."))
		return
	}
	if err != nil {
		writeError(w, r, reportError(err))
		return
	}
	if sendReport(w, r, signer, doc) {
		logging.Info("Run report made", "event", "run.report_made", "suiteId", id, "user", s.startedBy(r).account)
	}
}

// reportOptions reads the choices for a report and opens the key that will sign
// it, or answers with the refusal.
func (s *Server) reportOptions(
	w http.ResponseWriter, r *http.Request,
) (runreport.Options, *report.Signer, bool) {
	var req RunReportRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) || !validateStruct(w, r, &req) {
		return runreport.Options{}, nil, false
	}
	if err := req.checkPrintable(); err != nil {
		writeError(w, r, err)
		return runreport.Options{}, nil, false
	}
	signer, err := s.reports.key(s.dataDir, s.stateTrust)
	if err != nil {
		writeError(w, r, err)
		return runreport.Options{}, nil, false
	}
	paper := report.Letter
	if req.Paper == "a4" {
		paper = report.A4
	}
	return runreport.Options{
		Language: runreport.Language(req.Language), Paper: paper, Fingerprint: signer.Fingerprint(),
		Job: runreport.Job{Customer: req.Customer, Site: req.Site, Circuit: req.Circuit, Technician: req.Technician},
	}, signer, true
}

// sendReport answers with doc as a signed PDF, named by the time of what it
// reports, or with the refusal. It says whether the report was made.
func sendReport(w http.ResponseWriter, r *http.Request, signer *report.Signer, doc report.Document) bool {
	unsigned, err := report.Render(doc)
	if err != nil {
		writeError(w, r, reportError(err))
		return false
	}
	signed, err := signer.Sign(unsigned, doc.Footer)
	if err != nil {
		writeError(w, r, reportError(err))
		return false
	}
	setDownload(w, "stem-report-"+doc.Created.UTC().Format(downloadStamp)+".pdf")
	w.Header().Set("Content-Type", "application/pdf")
	if _, err = w.Write(signed); err != nil {
		logging.Warn("report download ended early", "error", err)
	}
	return true
}

// checkPrintable refuses a job detail with a character that a report cannot
// show: one its fonts lack, or one that would move or hide the text around it. The
// characters go to the caller as details, which are not logged: they are part of
// somebody's name.
func (r RunReportRequest) checkPrintable() error {
	for _, field := range []struct{ name, value string }{
		{"customer", r.Customer}, {"site", r.Site}, {"circuit", r.Circuit}, {"technician", r.Technician},
	} {
		unprintable := report.Unprintable(field.value)
		if len(unprintable) == 0 {
			continue
		}
		return apierr.New(apierr.InvalidInput, "The report cannot print every character in the "+field.name+".",
			"Write it on one line in Latin, Greek or Cyrillic letters, without emoji.").
			WithField(field.name).
			WithDetails(apierr.Detail{Field: field.name, Reason: "cannot be printed: " + shown(unprintable)})
	}
	return nil
}

// shown is characters as a message can show them.
func shown(characters []rune) string {
	names := make([]string, len(characters))
	for i, r := range characters {
		names[i] = strings.Trim(strconv.QuoteRune(r), "'")
	}
	return strings.Join(names, " ")
}

func reportError(err error) *apierr.Error {
	switch {
	case errors.Is(err, runreport.ErrNotReportable):
		return apierr.Wrap(err, apierr.Precondition, "This run holds no test results to report.",
			"Choose a run of one or more tests. A reflector's run measures nothing itself.")
	case errors.Is(err, runreport.ErrOtherVersion):
		return apierr.Wrap(err, apierr.Precondition,
			"Another version of Stem recorded this run, and this version cannot print its results.",
			"Run the test again, then make the report from the new run.")
	case errors.Is(err, runreport.ErrTooLarge):
		return apierr.Wrap(err, apierr.Precondition, "This run holds too many results for one report.",
			"Run fewer tests or frame sizes at a time, and make a report of each run.")
	default:
		return apierr.Wrap(err, apierr.Internal, "The report could not be made.",
			"Look in the service log (`stem logs`) for the cause, then retry or run the test again.")
	}
}

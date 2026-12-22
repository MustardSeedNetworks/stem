// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"net/http"
	"sync"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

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

// reportSigner is the key that signs this Stem's reports, read, or made, for
// the first of them. A failure is not kept, so a repaired key works at once.
type reportSigner struct {
	mu     sync.Mutex
	signer *report.Signer
}

func (r *reportSigner) open(dataDir string, trust securedir.Options) (*report.Signer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.signer == nil {
		signer, err := report.OpenSigner(dataDir, trust)
		if err != nil {
			return nil, err
		}
		r.signer = signer
	}
	return r.signer, nil
}

// handleRunReport answers a stored run as a signed PDF. It is a POST because
// the names in it do not belong in a URL; it changes nothing.
func (s *Server) handleRunReport(w http.ResponseWriter, r *http.Request) {
	options, signer, ok := s.reportOptions(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	record, err := s.runs.Get(id)
	if err != nil {
		writeError(w, r, runHistoryError(err, "The stored run could not be read."))
		return
	}
	doc, err := runreport.Build(record, options)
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
	signer, err := s.reports.open(s.dataDir, s.stateTrust)
	if err != nil {
		writeError(w, r, apierr.Wrap(err, apierr.Internal, "The key that signs reports could not be used.",
			"Check that the `report` folder in Stem's data directory belongs to the service, or restore it from a "+
				"backup, then retry."))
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

func reportError(err error) *apierr.Error {
	if unprintable, ok := errors.AsType[*report.UnprintableError](err); ok {
		return apierr.Wrap(err, apierr.InvalidInput,
			"The report cannot print "+string(unprintable.Characters)+".",
			"Write the job details in Latin, Greek or Cyrillic letters, without emoji.")
	}
	switch {
	case errors.Is(err, runreport.ErrNotReportable):
		return apierr.Wrap(err, apierr.Precondition, "This run holds no test results to report.",
			"Choose a run of one or more tests. A reflector's run measures nothing itself.")
	case errors.Is(err, runreport.ErrOtherVersion):
		return apierr.Wrap(err, apierr.Precondition,
			"Another version of Stem recorded this run, and this version cannot print its results.",
			"Run the test again, then make the report from the new run.")
	default:
		return apierr.Wrap(err, apierr.Internal, "The report could not be made.",
			"Look in the service log (`stem logs`) for the cause, then retry or run the test again.")
	}
}

// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

// campaignCancelWait bounds how long a cancel request waits for the test in
// progress to let go.
const campaignCancelWait = 10 * time.Second

// CampaignRequest is the body of POST /api/v1/campaigns.
type CampaignRequest struct {
	// DeviceIDs are the saved devices to test, in this order.
	DeviceIDs []string `json:"deviceIds" jsonschema:"required"`
	// Interface is where to test from; empty is the selected one.
	Interface string `json:"interface,omitempty"`
	// Tests is the plan that runs against each device.
	Tests []TestStepRequest `json:"tests" jsonschema:"required"`
	// StartAt is when to start; absent is now.
	StartAt time.Time `json:"startAt,omitzero"`
}

// CampaignList is the campaigns, newest first, without their devices.
type CampaignList struct {
	Campaigns []campaign.Summary `json:"campaigns"`
	// Limit is how many campaigns Stem keeps; the oldest is removed first.
	Limit   int      `json:"limit"`
	LeftOut *LeftOut `json:"leftOut,omitempty"`
}

func (s *Server) campaignRoutes() []route.Route {
	return []route.Route{
		{
			Path:    "/api/v1/campaigns",
			Handler: s.handleCampaigns,
			Methods: []string{http.MethodGet, http.MethodPost},
			Auth:    true,
			CSRF:    true,
			Feature: license.FeatureCampaigns,
			Scope:   ScopeRun,
			Limiter: limitAPI,
		},
		{
			// Deleting cannot be undone, so an API token may not, as with runs.
			Path:    "/api/v1/campaigns/{id}",
			Handler: s.handleCampaign,
			Methods: []string{http.MethodGet, http.MethodDelete},
			Auth:    true,
			CSRF:    true,
			Scope:   ScopeRead,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/campaigns/{id}/report",
			Handler: s.handleCampaignReport,
			Methods: []string{http.MethodPost},
			Auth:    true,
			CSRF:    true,
			Feature: license.FeatureReports,
			Scope:   ScopeReadPost,
			Limiter: limitAPI,
		},
		{
			// Stopping what is running never needs a licence.
			Path:    "/api/v1/campaigns/{id}/cancel",
			Handler: s.handleCampaignCancel,
			Methods: []string{http.MethodPost},
			Auth:    true,
			CSRF:    true,
			Scope:   ScopeRun,
			Limiter: limitAPI,
		},
	}
}

// openCampaigns opens the campaigns under dataDir. Ones that cannot be read are
// reported and the daemon runs on.
func openCampaigns(dataDir string, trust securedir.Options) (*campaign.Store, error) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(abs, campaign.DirName)
	campaigns, err := campaign.Open(dir, trust)
	if err != nil {
		logging.Error("the campaigns could not be read in full",
			"event", "campaign.history_unreadable", "path", dir, "error", err)
	}
	return campaigns, nil
}

func (s *Server) handleCampaigns(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK,
			CampaignList{
				Campaigns: s.campaigns.List(), Limit: campaign.Limit,
				LeftOut: leftOut(s.campaigns.Unread(), s.campaigns.Dir()),
			})
		return
	}
	var req CampaignRequest
	if !decodeTests(w, r, &req) {
		return
	}
	made, err := s.makeCampaign(r, req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusCreated, made)
}

// makeCampaign starts or plans what r asks for. The answer is written after it: a
// client that does not read must not hold unattendedMu.
func (s *Server) makeCampaign(r *http.Request, req CampaignRequest) (campaign.Campaign, error) {
	s.unattendedMu.RLock()
	defer s.unattendedMu.RUnlock()
	by, err := s.requesterOf(r)
	if err != nil {
		return campaign.Campaign{}, mapAuthError(err)
	}
	planned, err := s.planCampaign(req, by)
	if err != nil {
		return campaign.Campaign{}, err
	}
	if !req.StartAt.IsZero() {
		return s.scheduleCampaign(planned)
	}
	return s.startCampaign(planned)
}

// handleCampaign answers one campaign, or deletes it. Its stored runs stay.
func (s *Server) handleCampaign(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		s.deleteCampaign(w, r)
		return
	}
	c, err := s.campaigns.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, r, errNoCampaign.WithCause(err))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, c)
}

func (s *Server) deleteCampaign(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	if active := s.activeCampaign.Load(); active != nil && active.id == id {
		writeError(w, r, errCampaignInUse)
		return
	}
	err := s.campaigns.Delete(id)
	if errors.Is(err, campaign.ErrNotFound) {
		writeError(w, r, errNoCampaign.WithCause(err))
		return
	}
	if err != nil {
		writeError(w, r, storageError(err, "The removal of the campaign"))
		return
	}
	logging.Info("Campaign deleted", "event", "campaign.deleted", "campaignId", id, "user", s.startedBy(r).account)
	w.WriteHeader(http.StatusNoContent)
}

// handleCampaignReport answers a campaign that has ended as one signed PDF of
// all its devices.
func (s *Server) handleCampaignReport(w http.ResponseWriter, r *http.Request) {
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
	c, err := s.campaigns.Get(id)
	if err != nil {
		writeError(w, r, errNoCampaign.WithCause(err))
		return
	}
	doc, err := runreport.BuildCampaign(c, s.runs.Get, options)
	if errors.Is(err, runreport.ErrNotEnded) {
		writeError(w, r, errCampaignNotEnded.WithCause(err))
		return
	}
	if err != nil {
		writeError(w, r, reportError(err))
		return
	}
	if sendReport(w, r, signer, doc) {
		logging.Info("Campaign report made",
			"event", "campaign.report_made", "campaignId", id, "user", s.startedBy(r).account)
	}
}

// handleCampaignCancel ends a campaign and answers with what it came to.
func (s *Server) handleCampaignCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), campaignCancelWait)
	defer cancel()
	ended, err := s.cancelCampaign(ctx, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	c, err := s.campaigns.Get(id)
	switch {
	case err != nil:
		writeError(w, r, errNoCampaign.WithCause(err))
	case !ended:
		writeError(w, r, errCampaignOver)
	default:
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, c)
	}
}

var (
	errNoCampaign = apierr.New(apierr.NotFound, "Stem holds no campaign with that ID.",
		"It may have been removed to make room for newer ones. List the campaigns to see those there are.")
	errCampaignInUse = apierr.New(apierr.Conflict, "The campaign is running, so it cannot be deleted.",
		"Cancel it first, then delete it.")
	errCampaignNotEnded = apierr.New(apierr.Conflict, "The campaign has not ended, so there is nothing to report yet.",
		"Make the report when it has ended.")
	errCampaignOver = apierr.New(apierr.Conflict, "The campaign is not running, so there is nothing to cancel.",
		"Read the campaign to see how it ended.")
)

// planCampaign checks req as a start of its tests would be checked, once, so
// that a plan no device could run is refused before the first of them.
func (s *Server) planCampaign(req CampaignRequest, by requester) (campaign.Campaign, error) {
	var none campaign.Campaign
	request := TestStartRequest{Interface: req.Interface, Tests: req.Tests}
	devices, err := s.campaignDevices(req.DeviceIDs)
	if err != nil {
		return none, err
	}
	plan, err := planRun(request)
	if err != nil {
		return none, err
	}
	if err = checkCampaignSteps(plan.Steps, devices); err != nil {
		return none, err
	}
	if request.Interface, _, err = s.checkRun(request, plan.Steps); err != nil {
		return none, err
	}
	tests, err := json.Marshal(req.Tests)
	if err != nil {
		return none, fmt.Errorf("encode the campaign's plan: %w", err)
	}
	if len(tests) > campaign.MaxPlanBytes {
		return none, apierr.Invalid("tests", "The test plan is too large to keep with a campaign.",
			"Choose fewer tests.")
	}
	startAt, err := s.campaignStart(req.StartAt, by)
	if err != nil {
		return none, err
	}
	return campaign.Campaign{
		ID:          rand.Text(),
		StartAt:     startAt,
		Interface:   request.Interface,
		DeviceCount: len(devices),
		StartedBy:   by.account,
		APIToken:    by.token.Name,
		APITokenID:  by.token.ID,
		StemVersion: version.GetVersion(),
		StemCommit:  version.GetCommit(),
		Tests:       campaign.Plan{RawMessage: tests},
		Devices:     devices,
	}, nil
}

// checkCampaignSteps refuses the reflector, and a test that needs a paired reflector
// when one of devices has none.
func checkCampaignSteps(steps []RunPlanStep, devices []campaign.DeviceResult) error {
	var unpaired []string
	for _, d := range devices {
		if d.Fingerprint == "" {
			unpaired = append(unpaired, d.Name)
		}
	}
	for _, step := range steps {
		if step.Module == moduleReflector {
			return apierr.Invalid("tests", "A campaign cannot run the reflector.",
				"Choose tests that send to a reflector.")
		}
		if len(unpaired) > 0 && certify.NeedsPairing(step.TestType) {
			return apierr.Invalid("tests",
				step.TestType+" needs a paired reflector, and these devices are not paired: "+
					strings.Join(unpaired, ", ")+".",
				"Pair them on the Devices page, or leave them or the test out.")
		}
	}
	return nil
}

// campaignDevices are the saved devices with the given IDs, as they are now:
// changing the list later does not change a campaign.
func (s *Server) campaignDevices(ids []string) ([]campaign.DeviceResult, error) {
	if len(ids) == 0 {
		return nil, apierr.Invalid("deviceIds", "No device is chosen.", "Choose at least one saved device.")
	}
	seen := make(map[string]bool, len(ids))
	devices := make([]campaign.DeviceResult, 0, min(len(ids), device.MaxDevices))
	for _, id := range ids {
		if seen[id] {
			return nil, apierr.Invalid("deviceIds", "A device is chosen twice.", "Choose each device once.")
		}
		seen[id] = true
		saved, err := s.devices.Get(id)
		if errors.Is(err, device.ErrNotFound) {
			return nil, errUnknownDevice.WithCause(err)
		}
		if err != nil {
			return nil, s.deviceError(err)
		}
		if err = checkTestable(saved.Target); err != nil {
			return nil, err
		}
		paired, err := s.runDeviceOf(id)
		if err != nil {
			return nil, err
		}
		identity := campaign.AddressOnly
		if paired.paired != nil {
			identity = campaign.Certificate
		}
		devices = append(devices, campaign.DeviceResult{
			DeviceID: saved.ID,
			Name:     saved.Name,
			Address:  saved.Address,
			Port:     saved.Port,
			Identity: identity,
			State:    campaign.Waiting,

			Fingerprint: paired.fingerprint(),
		})
	}
	return devices, nil
}

var errUnknownDevice = apierr.New(apierr.NotFound, "One of the chosen devices is not in the list.",
	"It may have been removed. Refresh the list and choose again.").WithField("deviceIds")

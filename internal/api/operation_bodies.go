// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
)

// OperationBodies is what one operation takes and what it answers when it
// succeeds, as zero values of the Go types. cmd/stem-openapi publishes their
// schemas.
type OperationBodies struct {
	// Request is nil for an operation that takes no body.
	Request any
	Status  int
	// Answer is nil when Status has no JSON body.
	Answer any
	// File is the media type of an answer that is a file, such as
	// application/pdf. It has no Answer.
	File string
	// Refuses is the statuses this operation refuses a request with, beyond those
	// that follow from its path, its body and its access.
	Refuses []int
}

// Bodies lists the bodies of the operations a script uses, keyed "<METHOD>
// <path>" as the route table names them. Every operation that an API token
// reaches has an entry; TestEveryTokenOperationIsDescribed holds that.
func Bodies() map[string]OperationBodies {
	return map[string]OperationBodies{
		"GET /health/live":         {Status: http.StatusOK, Answer: LivenessResponse{}},
		"GET /health/ready":        {Status: http.StatusOK, Answer: ReadinessResponse{}},
		"GET /api/v1/health":       {Status: http.StatusOK, Answer: HealthResponse{}},
		"GET /api/v1/capabilities": {Status: http.StatusOK, Answer: CapabilitiesResponse{}},

		"GET /api/v1/interfaces":      {Status: http.StatusOK, Answer: []netif.InterfaceInfo{}},
		"GET /api/v1/stats":           {Status: http.StatusOK, Answer: Stats{}},
		"GET /api/v1/reflector/stats": {Status: http.StatusOK, Answer: ReflectorStats{}},

		"POST /api/v1/test/start": {
			Request: TestStartRequest{}, Status: http.StatusOK, Answer: TestStartResponse{},
			Refuses: []int{http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		},
		"POST /api/v1/test/stop": {
			Status: http.StatusOK, Answer: StatusResponse{}, Refuses: []int{http.StatusConflict},
		},
		"GET /api/v1/test/result": {Status: http.StatusOK, Answer: TestResultResponse{}},
		"GET /api/v1/runs":        {Status: http.StatusOK, Answer: RunList{}},
		"GET /api/v1/runs/{id}":   {Status: http.StatusOK, Answer: runstore.Record{}},
		"GET /api/v1/report-key":  {Status: http.StatusOK, Answer: ReportKey{}},
		"POST /api/v1/runs/{id}/report": {
			Request: RunReportRequest{}, Status: http.StatusOK, File: "application/pdf",
		},

		"GET /api/v1/devices": {Status: http.StatusOK, Answer: DeviceList{}},
		"POST /api/v1/devices": {
			Request: device.Target{}, Status: http.StatusCreated, Answer: device.Device{},
			Refuses: []int{http.StatusConflict},
		},
		"PUT /api/v1/devices/{id}": {
			Request: device.Target{}, Status: http.StatusOK, Answer: device.Device{},
			Refuses: []int{http.StatusConflict},
		},
		"DELETE /api/v1/devices/{id}": {Status: http.StatusNoContent},
		"POST /api/v1/devices/{id}/probe": {
			Request: DeviceProbeRequest{}, Status: http.StatusOK, Answer: DeviceProbe{},
			Refuses: []int{http.StatusForbidden, http.StatusConflict},
		},

		"GET /api/v1/campaigns": {Status: http.StatusOK, Answer: CampaignList{}},
		"POST /api/v1/campaigns": {
			Request: CampaignRequest{}, Status: http.StatusCreated, Answer: campaign.Campaign{},
			Refuses: []int{http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		},
		"GET /api/v1/campaigns/{id}": {Status: http.StatusOK, Answer: campaign.Campaign{}},
		"POST /api/v1/campaigns/{id}/cancel": {
			Status: http.StatusOK, Answer: campaign.Campaign{}, Refuses: []int{http.StatusConflict},
		},
		"POST /api/v1/campaigns/{id}/report": {
			Request: RunReportRequest{}, Status: http.StatusOK, File: "application/pdf",
		},
	}
}

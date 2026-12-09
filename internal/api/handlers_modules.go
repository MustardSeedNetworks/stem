// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/services"
)

// handleModules returns the list of all modules.
func (s *Server) handleModules(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	moduleInfos := services.GetAllModuleInfos()
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, map[string]any{
		"modules": moduleInfos,
		"count":   len(moduleInfos),
	})
}

// handleModuleByName handles requests for specific modules.
// Supports: GET /api/v1/modules/{name} and GET /api/v1/modules/{name}/tests.
func (s *Server) handleModuleByName(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	// Parse path: /api/v1/modules/{name} or /api/v1/modules/{name}/tests.
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/modules/")
	parts := strings.Split(path, "/")

	if len(parts) == 0 || parts[0] == "" {
		writeError(w, r, apierr.New(apierr.NotFound, "No module was named in the path.",
			"Request /api/v1/modules/<name>; /api/v1/modules lists the names."))
		return
	}

	moduleName := parts[0]
	module := services.GetModule(moduleName)

	if module == nil {
		writeError(w, r, apierr.New(apierr.NotFound, fmt.Sprintf("There is no module named %q.", moduleName),
			"Request /api/v1/modules for the module names."))
		return
	}

	// Check for /tests subpath.
	if len(parts) > 1 && parts[1] == "tests" {
		// Return just the test types for this module.
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, map[string]any{
			"module": moduleName,
			"tests":  module.TestTypes(),
			"count":  len(module.TestTypes()),
		})
		return
	}

	// Return full module info.
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, services.ToInfo(module))
}

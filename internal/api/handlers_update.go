// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
	"github.com/MustardSeedNetworks/foundation/pkg/apierr/classify"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/update"
)

// handleUpdateSettings reads and changes the automatic update opt-in, the
// Settings toggle of ADR-0012. The daemon only writes the persisted setting;
// the root-owned timer reads it and runs `stem update`, so turning it on
// grants the service nothing it could not already do.
func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settings, err := update.LoadSettings(s.dataDir)
		if err != nil {
			writeError(w, r, updateSettingsUnreadable(err))
			return
		}
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, updateSettingsOf(settings))

	case http.MethodPost:
		var req UpdateSettingsRequest
		if !decodeJSONStrict(w, r, &req, maxRequestBodySize) || !validateStruct(w, r, &req) {
			return
		}
		s.updateSettingsMu.Lock()
		defer s.updateSettingsMu.Unlock()
		settings, err := update.LoadSettings(s.dataDir)
		if err != nil {
			writeError(w, r, updateSettingsUnreadable(err))
			return
		}
		previous := settings.Automatic
		settings.Automatic = *req.Automatic
		if err = update.SaveSettings(s.dataDir, settings); err != nil {
			writeError(w, r, storageError(err, "The automatic update setting"))
			return
		}
		logging.Info("api.update.automatic.changed",
			"previous", previous,
			"new", settings.Automatic,
			"source", settings.SourceSpec(),
			"caller_ip", logging.GetClientIP(r),
		)
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, updateSettingsOf(settings))

	default:
		writeMethodNotAllowed(w, r)
	}
}

// updateSettingsUnreadable is a settings file the daemon could not read.
func updateSettingsUnreadable(err error) error {
	if e := classify.Cause(err); e != nil {
		return e
	}
	return apierr.Wrap(
		err,
		apierr.Internal,
		"The update settings could not be read.",
		"Check the service log (`stem logs`) for the file and the cause; deleting a damaged settings file restores the default (automatic updates off).",
	)
}

func updateSettingsOf(settings update.Settings) UpdateSettings {
	return UpdateSettings{Automatic: settings.Automatic, Source: settings.SourceSpec()}
}

// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	reflectorConfig "github.com/MustardSeedNetworks/stem/internal/reflector/config"
	reflectorDP "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/reflector"
)

// Rate calculation constants.
const (
	bitsPerByte      = 8.0
	bitsPerMegabit   = 1000000.0
	defaultZeroRatio = 0
)

// handleReflectorConfig handles reflector configuration.
func (s *Server) handleReflectorConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.statsMu.RLock()
		cfg := s.reflectorConfig
		s.statsMu.RUnlock()
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, cfg)
	case http.MethodPost:
		s.handleReflectorConfigUpdate(w, r)
	default:
		writeMethodNotAllowed(w, r)
	}
}

// handleReflectorConfigUpdate handles POST requests to update reflector configuration.
func (s *Server) handleReflectorConfigUpdate(w http.ResponseWriter, r *http.Request) {
	var cfg ReflectorConfig
	if !decodeJSONStrict(w, r, &cfg, maxRequestBodySize) {
		return
	}
	s.reflectorMu.Lock()
	defer s.reflectorMu.Unlock()
	s.statsMu.RLock()
	exec := s.reflectorExec
	s.statsMu.RUnlock()
	if exec != nil && exec.IsRunning() {
		writeError(w, r, apierr.New(apierr.Conflict,
			"The reflector is running, and its configuration cannot change while it runs.",
			"Stop the reflector, save the configuration, then start it again."))
		return
	}

	err := s.validateReflectorProfile(cfg.Profile)
	if err != nil {
		writeError(w, r, unknownReflectorProfile(cfg.Profile).WithCause(err))
		return
	}
	// Without a profile the request changes some of the settings, and Stem does not know
	// the others.
	save := s.saveReflectorState
	if refused := s.checkSettingsFile(); refused != nil {
		if cfg.Profile == "" {
			writeError(w, r, mapStartError(refused))
			return
		}
		save = s.replaceReflectorState
	}

	changes, dpUpdate, invalid := s.buildReflectorConfigUpdate(&cfg)
	if invalid != nil {
		writeError(w, r, invalid)
		return
	}
	if s.refuseWithoutDataplane(w, r, "reflector config update") {
		return
	}

	err = s.applyReflectorDataplaneUpdate(dpUpdate, changes)
	if err != nil {
		writeError(w, r, mapStartError(err))
		return
	}
	s.commitReflectorConfigUpdate(&cfg)

	// Remember it across restarts: the daemon owns the reflector now, so
	// losing this on reboot is what used to need a hand-written unit.
	// A failed write is not a failed update: the running reflector has the
	// new settings. The operator is told it will not survive a restart.
	response := StatusResponse{Status: "updated"}
	if persistErr := s.persistReflectorState(save); persistErr != nil {
		logging.Error("failed to persist reflector config",
			"event", "reflector.persist.failed", "error", persistErr)
		response.Warning = "The configuration is in effect but was not saved, so a restart will lose it. " +
			"Check that the service's data directory is writable (`stem logs` has the cause), then save again."
	}

	if len(changes) > 0 {
		logging.Info("reflector config updated", "changes", changes)
	}

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, response)
}

// validateReflectorProfile validates the reflector profile value.
func (s *Server) validateReflectorProfile(profile string) error {
	if profile == "" {
		return nil
	}
	return reflectorConfig.ValidateProfile(profile)
}

// buildReflectorConfigUpdate builds the config update and returns changes
// list, or the field at fault and its accepted values.
func (s *Server) buildReflectorConfigUpdate(cfg *ReflectorConfig) ([]string, *reflectorDP.ConfigUpdate, *apierr.Error) {
	var changes []string
	var safePort uint16
	if cfg.PortFilter > 0 {
		var ok bool
		safePort, ok = safeIntToUint16(cfg.PortFilter)
		if !ok {
			return nil, nil, apierr.Invalid("portFilter",
				fmt.Sprintf("Port %d is outside the UDP port range.", cfg.PortFilter),
				fmt.Sprintf("Enter a port from 1 to %d, or 0 for the profile's default.", math.MaxUint16))
		}
	}
	if cfg.SignatureFilter != nil {
		if len(cfg.SignatureFilter) != 1 {
			return nil, nil, apierr.Invalid(
				"signatureFilter",
				fmt.Sprintf(
					"%d signature filters were given; the reflector takes exactly one.",
					len(cfg.SignatureFilter),
				),
				"Send a single signature filter.",
			)
		}
		if err := reflectorConfig.ValidateSignatureFilter(cfg.SignatureFilter[0]); err != nil {
			return nil, nil, apierr.Wrap(
				err,
				apierr.InvalidInput,
				fmt.Sprintf("Signature filter %q is not one stem knows.", cfg.SignatureFilter[0]),
				"Choose all, ito, probeot, dataot, latency, rfc2544, y1564, custom or msn.",
			).WithField("signatureFilter")
		}
	}
	if cfg.OUIFilter != "" {
		candidate := reflectorConfig.Config{Filtering: reflectorConfig.FilterConfig{OUI: cfg.OUIFilter}}
		if _, err := candidate.ParseOUI(); err != nil {
			return nil, nil, apierr.Wrap(err, apierr.InvalidInput,
				fmt.Sprintf("OUI filter %q is not a vendor prefix.", cfg.OUIFilter),
				"Enter three bytes in hex, such as 00:C0:17.").WithField("ouiFilter")
		}
	}

	dpUpdate := &reflectorDP.ConfigUpdate{}

	if cfg.Profile != "" {
		changes = append(changes, "profile="+cfg.Profile)
		settings := reflectorConfig.SettingsForProfile(cfg.Profile)
		dpUpdate.Mode = &settings.Mode
		dpUpdate.SignatureFilter = &settings.SignatureFilter
		dpUpdate.Port = &settings.Port
		filterOUI := false // The profile's settings replace the last ones, an old vendor's too.
		dpUpdate.FilterOUI = &filterOUI
	}

	if cfg.OUIFilter != "" {
		changes = append(changes, "ouiFilter="+cfg.OUIFilter)
		dpUpdate.OUI = &cfg.OUIFilter
		filterOUI := true
		dpUpdate.FilterOUI = &filterOUI
	}

	if cfg.PortFilter > 0 {
		changes = append(changes, fmt.Sprintf("portFilter=%d", cfg.PortFilter))
		dpUpdate.Port = &safePort
	}

	if cfg.SignatureFilter != nil {
		changes = append(changes, "signatureFilter updated")
		sigFilter := cfg.SignatureFilter[0]
		dpUpdate.SignatureFilter = &sigFilter
	}

	return changes, dpUpdate, nil
}

func (s *Server) commitReflectorConfigUpdate(cfg *ReflectorConfig) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()

	if cfg.Profile != "" {
		settings := reflectorConfig.SettingsForProfile(cfg.Profile)
		s.reflectorConfig.Profile = cfg.Profile
		s.reflectorConfig.SignatureFilter = []string{settings.SignatureFilter}
		s.reflectorConfig.PortFilter = int(settings.Port)
		s.reflectorConfig.OUIFilter = ""
	}
	if cfg.OUIFilter != "" {
		s.reflectorConfig.OUIFilter = cfg.OUIFilter
	}
	if cfg.PortFilter > 0 {
		s.reflectorConfig.PortFilter = cfg.PortFilter
	}
	if cfg.SignatureFilter != nil {
		s.reflectorConfig.SignatureFilter = append([]string(nil), cfg.SignatureFilter...)
	}
	if cfg.Interface != "" {
		s.reflectorConfig.Interface = cfg.Interface
	}
	// Autostart is taken as given rather than only when set: an operator
	// turning it off has to be able to, and a field that only latches true
	// could never be switched off through this endpoint.
	s.reflectorConfig.Autostart = cfg.Autostart
	if cfg.Autostart {
		s.bootMode = modeReflector
	}
}

// handleReflectorAutostart records whether the reflector starts with the
// daemon, and on which interface with which profile (stem#2353). It touches
// nothing that runs, so an operator can set it beside a running reflector,
// which [Server.handleReflectorConfig] refuses.
func (s *Server) handleReflectorAutostart(w http.ResponseWriter, r *http.Request) {
	var req ReflectorAutostartRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	if req.Enabled && !s.acceptReflectorAutostart(w, r, req) {
		return
	}

	s.reflectorMu.Lock()
	defer s.reflectorMu.Unlock()
	s.statsMu.RLock()
	state := savedReflectorState{ReflectorConfig: s.reflectorConfig, Mode: s.bootMode}
	s.statsMu.RUnlock()

	refused := s.checkSettingsFile()
	save := s.saveReflectorState
	if refused != nil {
		if !req.Enabled {
			writeError(w, r, mapStartError(refused))
			return
		}
		save = func(state savedReflectorState) error {
			if err := s.replaceReflectorState(state); err != nil {
				return err
			}
			s.adoptReflectorState(state)
			return nil
		}
	}

	state.Autostart = req.Enabled
	if req.Enabled {
		state.Interface = req.Interface
		state.Mode = modeReflector
		if refused != nil || state.Profile != req.Profile {
			settings := reflectorConfig.SettingsForProfile(req.Profile)
			state.Profile = req.Profile
			state.SignatureFilter = []string{settings.SignatureFilter}
			state.PortFilter = int(settings.Port)
			state.OUIFilter = ""
		}
	}
	if err := save(state); err != nil {
		writeError(w, r, storageError(err, "The start-at-boot choice"))
		return
	}
	logging.Info("reflector start at boot changed",
		"event", "reflector.autostart.changed",
		"enabled", state.Autostart, "interface", state.Interface, "profile", state.Profile)
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, state.ReflectorConfig)
}

// acceptReflectorAutostart holds a start at boot to what a manual start is
// held to, so the choice is refused now rather than at the next boot.
func (s *Server) acceptReflectorAutostart(
	w http.ResponseWriter, r *http.Request, req ReflectorAutostartRequest,
) bool {
	if req.Profile == "" || s.validateReflectorProfile(req.Profile) != nil {
		writeError(w, r, unknownReflectorProfile(req.Profile))
		return false
	}
	if s.refuseWithoutDataplane(w, r, "reflector autostart") {
		return false
	}
	if err := checkInterfaceExists(req.Interface); err != nil {
		writeError(w, r, err)
		return false
	}
	if err := s.requireApprovedInterface(req.Interface); err != nil {
		writeError(w, r, err)
		return false
	}
	return true
}

func unknownReflectorProfile(profile string) *apierr.Error {
	return apierr.Invalid("profile",
		fmt.Sprintf("Reflector profile %q is not one stem knows.", profile),
		"Choose "+reflectorConfig.ProfileChoices()+".")
}

// applyReflectorDataplaneUpdate applies the config update to the dataplane.
func (s *Server) applyReflectorDataplaneUpdate(dpUpdate *reflectorDP.ConfigUpdate, changes []string) error {
	s.statsMu.RLock()
	exec := s.reflectorExec
	s.statsMu.RUnlock()

	if exec == nil || dpUpdate == nil {
		return nil
	}

	dp := exec.Dataplane()
	if dp != nil {
		err := dp.UpdateConfig(dpUpdate)
		if err != nil {
			return fmt.Errorf("update dataplane config: %w", err)
		}
		logging.Info("reflector dataplane config updated", "changes", changes)
	}
	return nil
}

// handleReflectorStats returns reflector-specific statistics.
func (s *Server) handleReflectorStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	s.statsMu.RLock()
	exec := s.reflectorExec
	elapsed := time.Since(s.startTime).Seconds()
	s.statsMu.RUnlock()

	// If we have an active reflector executor, get stats from it.
	if exec != nil {
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, s.buildActiveReflectorStats(exec, elapsed))
		return
	}

	// Fallback: return stats from internal counters (for non-CGO builds or when reflector not active).
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, s.buildFallbackReflectorStats(elapsed))
}

// buildActiveReflectorStats builds stats from the active reflector executor.
func (s *Server) buildActiveReflectorStats(exec *reflector.Executor, elapsed float64) ReflectorStats {
	dpStats := exec.GetStats()

	// Calculate rates based on uptime.
	ratePPS := float64(defaultZeroRatio)
	rateMbps := float64(defaultZeroRatio)
	if elapsed > 0 {
		ratePPS = float64(dpStats.PacketsReflected) / elapsed
		rateMbps = float64(dpStats.BytesReflected) * bitsPerByte / (elapsed * bitsPerMegabit)
	}

	return ReflectorStats{
		Running:          exec.IsRunning(),
		PacketsReceived:  dpStats.PacketsReceived,
		PacketsReflected: dpStats.PacketsReflected,
		BytesReceived:    dpStats.BytesReceived,
		BytesReflected:   dpStats.BytesReflected,
		TxErrors:         dpStats.TxErrors,
		RxInvalid:        dpStats.RxInvalid,
		InterfaceReopens: dpStats.InterfaceReopens,
		RatePPS:          ratePPS,
		RateMbps:         rateMbps,
		Signatures: struct {
			ProbeOT uint64 `json:"probeot"`
			DataOT  uint64 `json:"dataot"`
			Latency uint64 `json:"latency"`
			RFC2544 uint64 `json:"rfc2544"`
			Y1564   uint64 `json:"y1564"`
			MSN     uint64 `json:"msn"`
		}{
			ProbeOT: dpStats.SigProbeOT,
			DataOT:  dpStats.SigDataOT,
			Latency: dpStats.SigLatency,
			RFC2544: dpStats.SigRFC2544,
			Y1564:   dpStats.SigY1564,
			MSN:     dpStats.SigMSN,
		},
		Latency: struct {
			MinUs float64 `json:"minUs"`
			AvgUs float64 `json:"avgUs"`
			MaxUs float64 `json:"maxUs"`
			Count uint64  `json:"count"`
		}{
			MinUs: dpStats.LatencyMin,
			AvgUs: dpStats.LatencyAvg,
			MaxUs: dpStats.LatencyMax,
			Count: dpStats.LatencyCount,
		},
		Uptime:     elapsed,
		PacketPath: reflectorPacketPath(exec),
	}
}

func reflectorPacketPath(exec *reflector.Executor) *packetpath.PacketPath {
	path, ok := exec.PacketPath()
	if !ok {
		return nil
	}
	return &path
}

// buildFallbackReflectorStats builds stats from internal counters when executor is unavailable.
func (s *Server) buildFallbackReflectorStats(elapsed float64) ReflectorStats {
	s.statsMu.RLock()
	defer s.statsMu.RUnlock()

	pps := float64(defaultZeroRatio)
	mbps := float64(defaultZeroRatio)
	if elapsed > 0 && s.stats.PacketsSent > 0 {
		pps = float64(s.stats.PacketsSent) / elapsed
		mbps = float64(s.stats.BytesSent) * bitsPerByte / (elapsed * bitsPerMegabit)
	}

	return ReflectorStats{
		Running:          s.mode == moduleReflector && s.testStatus == statusRunning,
		PacketsReceived:  s.stats.PacketsReceived,
		PacketsReflected: s.stats.PacketsSent,
		BytesReceived:    s.stats.BytesReceived,
		BytesReflected:   s.stats.BytesSent,
		TxErrors:         0,
		RxInvalid:        0,
		RatePPS:          pps,
		RateMbps:         mbps,
		Signatures: struct {
			ProbeOT uint64 `json:"probeot"`
			DataOT  uint64 `json:"dataot"`
			Latency uint64 `json:"latency"`
			RFC2544 uint64 `json:"rfc2544"`
			Y1564   uint64 `json:"y1564"`
			MSN     uint64 `json:"msn"`
		}{
			ProbeOT: 0,
			DataOT:  0,
			Latency: 0,
			RFC2544: 0,
			Y1564:   0,
			MSN:     0,
		},
		Latency: struct {
			MinUs float64 `json:"minUs"`
			AvgUs float64 `json:"avgUs"`
			MaxUs float64 `json:"maxUs"`
			Count uint64  `json:"count"`
		}{
			MinUs: 0,
			AvgUs: 0,
			MaxUs: 0,
			Count: 0,
		},
		Uptime:     elapsed,
		PacketPath: notBuiltPacketPath(),
	}
}

// notBuiltPacketPath is the status of an edition with no reflector dataplane;
// a build that has one reports its path only while it runs.
func notBuiltPacketPath() *packetpath.PacketPath {
	if reflectorDP.Available() {
		return nil
	}
	path := packetpath.NotBuilt()
	return &path
}

// safeIntToUint16 safely converts an int to uint16.
// Returns the converted value and true if in range, or 0 and false if out of range.
func safeIntToUint16(v int) (uint16, bool) {
	if v < 0 || v > math.MaxUint16 {
		return 0, false
	}
	return uint16(v), true
}

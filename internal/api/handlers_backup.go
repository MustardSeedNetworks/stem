// SPDX-License-Identifier: BUSL-1.1

package api

// Backup and restore of the settings, and the support bundle, from the web UI
// (FR-STEM-4). A settings backup holds no credential: the full state, with the
// administrator account and the TLS key, is `stem backup`, which needs the
// daemon stopped and a shell on the host.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

const (
	backupProduct = "stem"

	// backupVersion changes when a backup's meaning does.
	backupVersion = 1

	// downloadStamp dates a downloaded file's name.
	downloadStamp = "20060102-150405"
)

// SettingsBackup is a backup of the settings: the role the daemon starts in,
// the reflector's configuration and the update mode. It is the body of GET
// /api/v1/settings/backup and of POST /api/v1/settings/restore.
type SettingsBackup struct {
	Product   string          `json:"product"        validate:"eq=stem"`
	Version   int             `json:"version"        validate:"eq=1"`
	Mode      string          `json:"mode,omitempty" validate:"omitempty,oneof=reflector test_master"`
	Reflector ReflectorConfig `json:"reflector"`
	Updates   update.Mode     `json:"updates"        validate:"required,oneof=off check automatic"`
}

// handleSettingsBackup downloads the settings as a file.
func (s *Server) handleSettingsBackup(w http.ResponseWriter, r *http.Request) {
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil {
		writeError(w, r, updateSettingsUnreadable(err))
		return
	}
	s.statsMu.RLock()
	if s.stateRefused != nil {
		s.statsMu.RUnlock()
		writeError(w, r, apierr.New(apierr.Precondition,
			"Stem cannot read its reflector settings, so a backup would hold the defaults in their place.",
			"Save the reflector settings again, or restore an earlier backup, then back up."))
		return
	}
	backup := SettingsBackup{
		Product:   backupProduct,
		Version:   backupVersion,
		Mode:      s.bootMode,
		Reflector: s.reflectorConfig,
		Updates:   settings.Mode,
	}
	s.statsMu.RUnlock()

	setDownload(w, "stem-settings-"+time.Now().UTC().Format(downloadStamp)+".json")
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, backup)
}

// handleSettingsRestore replaces the settings with a backup's, now and for the
// next start. The whole backup is checked first, so a refused one changes
// nothing. requireStepUp has confirmed the password.
func (s *Server) handleSettingsRestore(w http.ResponseWriter, r *http.Request) {
	var file json.RawMessage
	if !decodeJSONStrict(w, r, &file, maxRequestBodySize) {
		return
	}
	if fromLaterVersion(file) {
		writeError(w, r, apierr.Invalid("version", "A later version of Stem made this backup.",
			"Restore it on that version or a newer one."))
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(file))
	var backup SettingsBackup
	if !decodeJSONStrict(w, r, &backup, maxRequestBodySize) || !validateStruct(w, r, &backup) {
		return
	}
	if err := s.checkReflectorBackup(backup.Reflector); err != nil {
		writeError(w, r, err)
		return
	}

	s.testRunMu.Lock()
	defer s.testRunMu.Unlock()
	s.reflectorMu.Lock()
	defer s.reflectorMu.Unlock()
	if s.runActive() {
		writeError(w, r, apierr.New(apierr.Conflict,
			"A test or the reflector is running, and the settings cannot change under it.",
			"Stop it, then restore the backup again."))
		return
	}

	warning := s.fitToHost(&backup)
	if err := s.adoptBackup(backup); err != nil {
		writeError(w, r, storageError(err, "The settings"))
		return
	}

	claims, _ := s.extractClaims(r)
	logging.Info("settings restored from a backup",
		"event", "settings.restored", "user", claims.Username,
		"mode", backup.Mode, "autostart", backup.Reflector.Autostart, "updates", backup.Updates)
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, StatusResponse{Status: "restored", Warning: warning})
}

// fromLaterVersion reports a backup in a format this version does not know. That comes
// before the strict reading, which would refuse the first field that is new to it.
func fromLaterVersion(file []byte) bool {
	var head struct {
		Product string `json:"product"`
		Version int    `json:"version"`
	}
	return json.Unmarshal(file, &head) == nil && head.Product == backupProduct && head.Version > backupVersion
}

// checkReflectorBackup holds a backup's reflector settings to what the
// configuration endpoint accepts.
func (s *Server) checkReflectorBackup(cfg ReflectorConfig) error {
	if err := s.validateReflectorProfile(cfg.Profile); err != nil {
		return unknownReflectorProfile(cfg.Profile).WithCause(err)
	}
	if _, _, invalid := s.buildReflectorConfigUpdate(&cfg); invalid != nil {
		return invalid
	}
	return nil
}

// fitToHost turns off a start at boot this host cannot carry out, and says so.
// A backup may come from another host, whose interfaces and approvals differ;
// everything else in it still applies.
func (s *Server) fitToHost(backup *SettingsBackup) string {
	cfg := &backup.Reflector
	if !cfg.Autostart {
		return ""
	}
	available, _ := s.dataplaneAvailable()
	ifaces, err := netif.DetectInterfaces()
	present := err == nil && slices.ContainsFunc(ifaces, func(i netif.InterfaceInfo) bool {
		return i.Name == cfg.Interface
	})
	if available && present && s.requireApprovedInterface(cfg.Interface) == nil {
		return ""
	}
	cfg.Autostart = false
	return fmt.Sprintf("The reflector will not start at boot: interface %q cannot carry it on this host. "+
		"Choose an approved interface on the Reflector page, then turn start at boot on.", cfg.Interface)
}

// adoptBackup saves the backup and puts it into effect. The update mode is put
// back when the rest cannot be saved. Callers hold testRunMu and reflectorMu.
func (s *Server) adoptBackup(backup SettingsBackup) error {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	previous, err := update.LoadSettings(s.dataDir)
	if err != nil {
		previous = update.Settings{Mode: update.ModeOff, Source: ""}
	}
	settings := previous
	settings.Mode = backup.Updates
	if err = update.SaveSettings(s.dataDir, settings); err != nil {
		return err
	}
	state := savedReflectorState{ReflectorConfig: backup.Reflector, Mode: backup.Mode}
	if err = s.replaceReflectorState(state); err != nil {
		if undoErr := update.SaveSettings(s.dataDir, previous); undoErr != nil {
			logging.Error("the update mode was not put back after a failed restore",
				"event", "settings.restore_undo_failed", "error", undoErr)
		}
		return err
	}
	s.adoptReflectorState(state)
	available, _ := s.dataplaneAvailable()
	if backup.Mode == modeTestMaster || (backup.Mode == modeReflector && available) {
		s.statsMu.Lock()
		s.mode = backup.Mode
		s.statsMu.Unlock()
	}
	return nil
}

// handleSupportBundle downloads the diagnostics `stem support-bundle` collects,
// from inside the daemon: redacted settings, the build and host facts, the
// readiness checks, the license and the end of this process's log. Nothing is sent anywhere.
func (s *Server) handleSupportBundle(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	report := s.readiness()
	report.Checks["license"] = s.licenseCheck()
	status, err := bundleStatus(report)
	if err != nil {
		writeError(w, r, err)
		return
	}
	// Collected before the first byte is sent, so a failure is still an error
	// response and not a damaged download.
	var bundle bytes.Buffer
	if err = support.WriteBundle(support.BundleOptions{
		DataDir:     s.dataDir,
		Log:         logging.Recent(),
		Status:      status,
		Environment: os.Environ(),
		Now:         now,
	}, &bundle); err != nil {
		writeError(w, r, err)
		return
	}

	claims, _ := s.extractClaims(r)
	logging.Info("support bundle downloaded", "event", "support.bundle_downloaded", "user", claims.Username)
	setDownload(w, "stem-support-"+now.UTC().Format(downloadStamp)+".tar.gz")
	w.Header().Set("Content-Type", "application/gzip")
	if _, err = w.Write(bundle.Bytes()); err != nil {
		logging.Warn("support bundle download ended early", "error", err)
	}
}

// licenseCheck is at most a warning: without a usable license Stem runs with the
// Free features.
func (s *Server) licenseCheck() ReadinessCheck {
	switch {
	case s.licenseManager == nil:
		return ReadinessCheck{
			Status: "warning", Error: "licensing cannot start on this host; `stem license` says why",
		}
	case !s.licenseManager.LoadStatus().Usable():
		return ReadinessCheck{
			Status: "warning", Error: "the saved license cannot be used; `stem license` says why",
		}
	default:
		return ReadinessCheck{Status: "ok", Error: ""}
	}
}

// bundleStatus renders the readiness report with each check's name as a value:
// the bundle's redactor removes whatever follows a key named "auth".
func bundleStatus(report ReadinessResponse) ([]byte, error) {
	type check struct {
		Check  string `json:"check"`
		Status string `json:"status"`
		Error  string `json:"error,omitempty"`
	}
	out := struct {
		Status string  `json:"status"`
		Checks []check `json:"checks"`
	}{Status: report.Status, Checks: make([]check, 0, len(report.Checks))}
	for _, name := range slices.Sorted(maps.Keys(report.Checks)) {
		found := report.Checks[name]
		out.Checks = append(out.Checks, check{Check: name, Status: found.Status, Error: found.Error})
	}
	return json.MarshalIndent(out, "", "  ")
}

func setDownload(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
}

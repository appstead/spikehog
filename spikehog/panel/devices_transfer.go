package panel

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

const (
	devicesFormat  = "spikehog-devices"
	devicesVersion = 1

	codeBadDevices = "bad_devices"
)

// deviceExport is the devices file: the devices the user named, typed or gave a profile, with the MAC
// address and the IP addresses that find them again on another install.
type deviceExport struct {
	Format    string         `json:"format"`
	Version   int            `json:"version"`
	CreatedAt time.Time      `json:"createdAt,omitzero"`
	Devices   []BackupDevice `json:"devices"`
}

// deviceImport is a devices file, or a full backup: an import of devices leaves its other parts alone.
type deviceImport struct {
	deviceExport

	Rules       json.RawMessage `json:"rules,omitempty"`
	Settings    json.RawMessage `json:"settings,omitempty"`
	Preferences json.RawMessage `json:"preferences,omitempty"`
	Quarantine  json.RawMessage `json:"quarantine,omitempty"`
}

type deviceImportResult struct {
	// Added are devices spikehog did not know: it knows them once they query.
	Added int `json:"added"`
	// Updated are devices it knew, found by MAC address (or IP address, for one without).
	Updated int `json:"updated"`
}

// handleExportDevices serves GET /api/devices/export as a file to download.
func (s *Server) handleExportDevices(w http.ResponseWriter, _ *http.Request) {
	now := time.Now().UTC()

	file := deviceExport{Format: devicesFormat, Version: devicesVersion, CreatedAt: now, Devices: s.devices.Customized()}
	if file.Devices == nil {
		file.Devices = []BackupDevice{}
	}

	body, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		s.serverError(w, "encode the devices", err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="spikehog-devices-`+now.Format(time.DateOnly)+`.json"`)
	_, _ = w.Write(body)
}

// handleImportDevices serves POST /api/devices/import: gives the file's devices their names, kinds and
// profiles. Rules and settings stay as they are, even when the file is a full backup.
func (s *Server) handleImportDevices(w http.ResponseWriter, r *http.Request) {
	var in deviceImport

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBackupBytes))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&in); err != nil {
		if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the file is too large")

			return
		}

		writeError(w, http.StatusUnprocessableEntity, codeBadDevices, "not a spikehog devices file or backup")

		return
	}

	known := (in.Format == devicesFormat && in.Version == devicesVersion) ||
		(in.Format == backupFormat && in.Version >= 1 && in.Version <= backupVersion)
	if !known {
		writeError(w, http.StatusUnprocessableEntity, codeBadDevices, "not a devices file or backup of a known version")

		return
	}

	if err := checkBackupDevices(in.Devices); err != nil {
		writeError(w, http.StatusUnprocessableEntity, codeBadDevices, err.Error())

		return
	}

	added, err := s.devices.Import(in.Devices, importOptions{})
	if err != nil {
		s.serverError(w, "import devices", err)

		return
	}

	if _, err := s.syncProfiles(); err != nil {
		s.serverError(w, "write profiles", err)

		return
	}

	// the background sync tries again within a minute; the devices are restored either way
	if _, err := s.syncCategories(); err != nil {
		s.log.Error("Server.handleImportDevices: giving the DNS server the categories failed", "error", err)
	}

	s.log.Info("devices imported", "added", added, "updated", len(in.Devices)-added, "client", clientAddr(r))
	writeJSON(w, http.StatusOK, deviceImportResult{Added: added, Updated: len(in.Devices) - added})
}

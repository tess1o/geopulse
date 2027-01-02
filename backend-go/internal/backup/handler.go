package backup

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/oidc"
	"github.com/tess1o/geopulse/backend-go/internal/pg"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, s *Service) {
	h, api := handler{s}, r.API("Admin: Backups")
	api.Admin("GET /admin/backups/config", "AdminFullBackupResource_getConfig", h.config)
	api.Admin("PUT /admin/backups/config", "AdminFullBackupResource_updateConfig", h.configure)
	api.Admin("PUT /admin/backups/password", "AdminFullBackupResource_updatePassword", h.password)
	api.Admin("GET /admin/backups/files", "AdminFullBackupResource_listFiles", h.files)
	api.Admin("GET /admin/backups/files/{fileName}", "AdminFullBackupResource_downloadLocalBackup", h.download, web.Sends("application/octet-stream"))
	api.Admin("DELETE /admin/backups/files/{fileName}", "AdminFullBackupResource_deleteLocalBackup", h.delete)
	api.Admin("POST /admin/backups/run-now", "AdminFullBackupResource_runBackupNow", h.make, web.Slow)
	api.Admin("GET /admin/backups/download", "AdminFullBackupResource_downloadFullBackup", h.makeAndDownload, web.Sends("application/octet-stream"))
	api.Admin("POST /admin/backups/restore/upload", "AdminFullBackupResource_restoreUploaded", h.restoreUploaded, web.Accepted)
	api.Admin("POST /admin/backups/restore/local", "AdminFullBackupResource_restoreLocal", h.restoreLocal, web.Accepted)
	api.Admin("POST /admin/backups/restore/retry", "AdminFullBackupResource_retryPreparedRestore", h.retry, web.Accepted)
	api.Admin("POST /admin/backups/restore/discard", "AdminFullBackupResource_discardPreparedRestore", h.discard)
	api.Admin("GET /admin/backups/status", "AdminFullBackupResource_status", h.report)
	system := r.API("System")
	system.Public("GET /system/maintenance", "MaintenanceStatusResource_status", h.maintenance, web.Internal)
	// While the database is replaced only this works: looking what is going on, repairing it, and signing out.
	r.BlockWhen(s.Blocked, "GET /system/maintenance", "GET /system/health", "GET /system/version", "GET /system/version/status", "GET /admin/backups/status",
		"POST /admin/backups/restore/retry", "POST /admin/backups/restore/discard", "DELETE /auth/sessions/current")
}

// log writes down what was done with a backup. It is done already, so it does not fail when that does not work.
func (h handler) log(r *http.Request, by uuid.UUID, action, file, operation string, more map[string]any) {
	details := map[string]any{"fileName": file, "operationId": operation}
	for name, v := range more {
		details[name] = v
	}
	if err := audit.Log(context.WithoutCancel(r.Context()), h.db, audit.Entry{Admin: &by, Action: action, Target: "BACKUP", TargetID: file, Details: details, IP: web.ClientIP(r)}); err != nil {
		slog.Error("not in the audit log", "action", action, "error", err)
	}
}

// Get backup settings
//
// Returns the backup settings: whether a password is configured (the password itself is never returned), scheduled backup and cron expression, backup
// folder, retention count, operation timeout, and backup health alerts.
func (h handler) config(r *http.Request, _ uuid.UUID, _ web.None) (*Config, error) {
	return h.Config(r.Context())
}

func (h handler) saved(r *http.Request, err error) (*Config, error) {
	if why, ok := settings.Invalid(err); ok {
		return nil, errInvalid(why)
	}
	if err != nil {
		return nil, err
	}
	return h.Config(r.Context())
}

// Update backup settings
//
// Updates the backup settings and reschedules automatic backups. A new password applies to new backups only.
func (h handler) configure(r *http.Request, userID uuid.UUID, body Config) (*Config, error) {
	return h.saved(r, h.Configure(r.Context(), settings.By{ID: userID, IP: web.ClientIP(r)}, &body))
}

//openapi:schema AdminBackupPasswordRequest
type backupPasswordInput struct {
	Password string `json:"password" openapi:"writeOnly" example:"a-long-backup-passphrase"`
}

// Set or change the backup password
//
// Updates the password used to encrypt new full backups. This does not require a valid scheduled-backup configuration or a writable backup folder.
// Changing the password affects new backups only.
//
//openapi:answer Backup password updated
func (h handler) password(r *http.Request, userID uuid.UUID, body backupPasswordInput) (*Config, error) {
	return h.saved(r, h.setPassword(r.Context(), settings.By{ID: userID, IP: web.ClientIP(r)}, body.Password))
}

// List backup files
//
// Returns the backup files in the configured backup folder with their sizes and modification times.
func (h handler) files(r *http.Request, _ uuid.UUID, _ web.None) ([]File, error) {
	return h.Files(r.Context())
}

// Get backup and restore status
//
// Returns the state of the current or last backup or restore operation, including restore preparation and activation progress and errors.
func (h handler) report(_ *http.Request, _ uuid.UUID, _ web.None) (Status, error) {
	return h.status(), nil
}

// Get maintenance status
//
// Returns whether the server is in maintenance mode, for example while a backup is being restored, so clients can show a notice and pause requests.
//
//openapi:answer Public restore maintenance status
func (h handler) maintenance(_ *http.Request, _ web.None) (web.With[maintenanceStatus], error) {
	return web.With[maintenanceStatus]{
		Body: h.maintenanceStatus(),
		Before: func(w http.ResponseWriter) {
			w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
			w.Header().Set("Pragma", "no-cache")
		},
	}, nil
}

//openapi:schema AdminBackupCreatedResponse
type backupCreated struct {
	FileName string `json:"fileName"`
	Size     int64  `json:"sizeBytes"`
}

// Create a local backup
//
// Creates an encrypted full database backup in the backup folder and returns its file name and size. The file is listed by the files endpoint and counts
// toward retention. Requires a backup password to be configured.
func (h handler) make(r *http.Request, userID uuid.UUID, _ web.None) (backupCreated, error) {
	f, operation, err := h.Make(web.WithoutTimeout(r), "manual-local")
	if err != nil {
		return backupCreated{}, err
	}
	h.log(r, userID, "ADMIN_FULL_BACKUP_CREATED", f.Name, operation, nil)
	return backupCreated{f.Name, f.Size}, nil
}

// Create and download a backup
//
// Creates a temporary encrypted full database backup under the backup work path and streams it as the response. The archive is deleted after the
// transfer, is not saved in the local backup folder, is not listed by the files endpoint, and does not affect retention. Requires a backup password to
// be configured. Fails with `409` while another backup or restore is running.
//
//openapi:answer Encrypted backup file
func (h handler) makeAndDownload(r *http.Request, userID uuid.UUID, _ web.None) (web.Raw, error) {
	return func(w http.ResponseWriter) error {
		web.WithoutDeadlines(w)
		path, f, operation, err := h.makeDownload(web.WithoutTimeout(r))
		if err != nil {
			return err
		}
		defer os.Remove(path)
		for _, action := range []string{"ADMIN_FULL_BACKUP_CREATED", "ADMIN_FULL_BACKUP_DOWNLOADED"} {
			h.log(r, userID, action, f.Name, operation, map[string]any{"ephemeral": true})
		}
		return send(w, path, f.Name, func(out io.Writer, in io.Reader) error { return h.transfer(operation, f.Size, out, in) })
	}, nil
}

func send(w http.ResponseWriter, path, name string, copy func(io.Writer, io.Reader) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	return web.WriteFile(w, name, "application/octet-stream", func(out io.Writer) error { return copy(out, file) })
}

type backupFile struct{ Name string }

func (q *backupFile) Read(p *web.Parameters) {
	p.Path("fileName", &q.Name, "Backup file name, as returned by `GET /api/v1/admin/backups/files`.")
}

// Download a backup file
//
// Downloads an existing encrypted backup file from the backup folder.
//
//openapi:answer Encrypted backup file
func (h handler) download(r *http.Request, userID uuid.UUID, q backupFile) (web.Raw, error) {
	return func(w http.ResponseWriter) error {
		web.WithoutDeadlines(w)
		path, err := h.path(r.Context(), q.Name)
		if err != nil {
			return err
		}
		h.log(r, userID, "ADMIN_FULL_BACKUP_DOWNLOADED", q.Name, uuid.New().String(), nil)
		return send(w, path, q.Name, func(out io.Writer, in io.Reader) error {
			_, err := io.Copy(out, in)
			return err
		})
	}, nil
}

// Delete a backup file
//
// Deletes a backup file from the backup folder. Not allowed while a backup or restore is running.
func (h handler) delete(r *http.Request, userID uuid.UUID, q backupFile) (web.None, error) {
	if err := h.deleteFile(r.Context(), q.Name); err != nil {
		return web.None{}, err
	}
	h.log(r, userID, "ADMIN_FULL_BACKUP_DELETED", q.Name, uuid.New().String(), nil)
	return web.None{}, nil
}

//openapi:schema RestoreAcceptedResponse
type restoreAccepted struct {
	ID    string `json:"operationId"`
	State State  `json:"state"`
}

func (h handler) accepted(r *http.Request, userID uuid.UUID, restore *Restore, err error) (restoreAccepted, error) {
	if err != nil {
		return restoreAccepted{}, err
	}
	h.log(r, userID, "ADMIN_FULL_BACKUP_IMPORTED", restore.FileName, restore.OperationID, nil)
	return restoreAccepted{restore.OperationID, preparing}, nil
}

//openapi:schema -
type restoreForm struct {
	File     web.Upload `json:"file"`
	Password string     `json:"password"`
}

type restoreUpload struct{}

func (*restoreUpload) Read(p *web.Parameters) {
	p.Form("multipart/form-data", &restoreForm{}, func(w http.ResponseWriter, _ *http.Request) error {
		web.WithoutDeadlines(w)
		return nil
	})
}

// Restore an uploaded backup
//
// Starts restoring an uploaded backup file (multipart fields `file` and `password`). GeoPulse prepares the restore in a separate database while the
// application keeps running, then switches to it and the backend process exits so it can be restarted on the restored data. All current data is
// replaced. Poll `GET /api/v1/admin/backups/status` for progress. See [Backup and
// Restore](https://geopulse.cc/docs/system-administration/maintenance/backup-restore).
//
//openapi:answer Restore preparation accepted
func (h handler) restoreUploaded(r *http.Request, userID uuid.UUID, _ restoreUpload) (out restoreAccepted, err error) {
	// Save the file first, because the password may come after it.
	form, err := r.MultipartReader()
	if err != nil {
		return out, errInvalid("Backup file is required")
	}
	var path, name, password string
	defer func() {
		if path != "" {
			os.Remove(path)
		}
	}()
	for {
		part, err := form.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, errInvalid("The upload is not complete")
		}
		switch {
		case part.FormName() == "file" && path == "":
			if path, err = h.saveUpload(part); err != nil {
				return out, err
			}
			name = part.FileName()
		case part.FormName() == "password":
			text, err := io.ReadAll(io.LimitReader(part, 8*mostPassword))
			if err != nil {
				return out, errInvalid("The upload is not complete")
			}
			password = string(text)
		}
	}
	if path == "" {
		return out, errInvalid("Backup file is required")
	}
	restore, err := h.Restore(web.WithoutTimeout(r), func(to string) error { return os.Rename(path, to) }, name, password)
	return h.accepted(r, userID, restore, err)
}

func (h handler) saveUpload(part *multipart.Part) (string, error) {
	directory := h.engine.journal.path("downloads") // what is left there is deleted after two days
	if err := private(string(h.engine.journal)); err != nil {
		return "", err
	}
	if err := private(directory); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(directory, "upload-*.part")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, part); err != nil {
		os.Remove(f.Name())
		return "", errInvalid("The upload is not complete")
	}
	return f.Name(), nil
}

//openapi:schema RestoreLocalBackupRequest
type localRestore struct {
	Password string `json:"password" openapi:"writeOnly" example:"a-long-backup-passphrase"`
	FileName string `json:"fileName" example:"geopulse-backup-20250601-030000.gpb"`
}

// Restore a backup file
//
// Starts restoring a backup file that is already in the backup folder, with the password used to create it. Works like restoring an uploaded backup: all
// current data is replaced and the backend restarts. See [Backup and
// Restore](https://geopulse.cc/docs/system-administration/maintenance/backup-restore).
//
//openapi:answer Restore preparation accepted
func (h handler) restoreLocal(r *http.Request, userID uuid.UUID, body localRestore) (out restoreAccepted, err error) {
	path, err := h.path(r.Context(), body.FileName)
	if err != nil {
		return out, err
	}
	ctx := web.WithoutTimeout(r)
	restore, err := h.Restore(ctx, func(to string) error {
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		return save(ctx, in, to)
	}, body.FileName, body.Password)
	return h.accepted(r, userID, restore, err)
}

// Retry restore activation
//
// Retries switching to a prepared restore after activation could not complete, for example after an interrupted cutover that PostgreSQL rolled back. See
// [Backup and Restore](https://geopulse.cc/docs/system-administration/maintenance/backup-restore).
//
//openapi:answer Restore activation retry accepted
func (h handler) retry(r *http.Request, userID uuid.UUID, _ web.None) (out Status, err error) {
	restore, err := h.Service.retry(r.Context())
	if err != nil {
		return out, err
	}
	h.log(r, userID, "ADMIN_FULL_RESTORE_RETRIED", restore.FileName, restore.OperationID, nil)
	return h.status(), nil
}

// Discard a prepared restore
//
// Deletes a prepared restore that was not activated and returns to normal operation on the current data.
//
//openapi:answer Prepared restore discarded
func (h handler) discard(r *http.Request, userID uuid.UUID, _ web.None) (out Status, err error) {
	restore, err := h.drop(r.Context())
	if err != nil {
		return out, err
	}
	h.log(r, userID, "ADMIN_FULL_RESTORE_DISCARDED", restore.FileName, restore.OperationID, nil)
	return h.status(), nil
}

type transferHandler struct {
	*Transfer
	db pg.DB
}

func TransferRoutes(r *web.Router, t *Transfer, db pg.DB) {
	h, api := transferHandler{t, db}, r.API("Admin: Backups")
	api.Admin("GET /admin/backups/settings/exports", "AdminSettingsBackupResource_exportSettingsBackup", h.downloadSettings)
	api.Admin("POST /admin/backups/settings/imports", "AdminSettingsBackupResource_importSettingsBackup", h.load)
}

// Export admin settings
//
// Downloads the administrator-configured settings as JSON: system settings saved in the database, OIDC providers, and custom geocoding providers. User
// data and the backup password are not included. The file can contain provider credentials in plain text.
//
//openapi:answer Admin settings backup
func (h transferHandler) downloadSettings(r *http.Request, userID uuid.UUID, _ web.None) (out web.JSONFile[*Portable], err error) {
	p, err := h.export(r.Context())
	if err != nil {
		return out, err
	}
	if err := audit.Log(r.Context(), h.db, audit.Entry{Admin: &userID, Action: "ADMIN_SETTINGS_EXPORTED", Target: "SETTING", TargetID: "admin-settings-backup", IP: web.ClientIP(r),
		Details: map[string]any{"settings": len(p.Settings), "oidcProviders": len(p.OIDC), "customGeocodingProviders": len(p.Geocoding)}}); err != nil {
		return out, err
	}
	name := fmt.Sprintf("geopulse-admin-settings-%d.json", time.Now().Unix())
	return web.JSONFile[*Portable]{Name: name, Body: p}, nil
}

//openapi:schema -
type settingsBackupForm struct {
	File web.Upload `json:"file"`
}

type settingsBackupInput struct{ writer http.ResponseWriter }

func (q *settingsBackupInput) Read(p *web.Parameters) {
	p.Form("multipart/form-data", &settingsBackupForm{}, func(w http.ResponseWriter, _ *http.Request) error {
		q.writer = w
		return nil
	})
}

// Import admin settings
//
// Imports a settings file created by the export endpoint (multipart field `file`). Replaces the saved system settings and provider configuration, and
// reports what was imported, removed, or not supported.
func (h transferHandler) load(r *http.Request, userID uuid.UUID, q settingsBackupInput) (*imported, error) {
	r.Body = http.MaxBytesReader(q.writer, r.Body, 16<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		return nil, errPortable("Admin settings backup file is required")
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	return h.Transfer.load(r.Context(), settings.By{ID: userID, IP: web.ClientIP(r)}, content)
}

func (Portable) SchemaOf() any { return portableSchema{} }

//openapi:schema AdminSettingsBackupDto
type portableSchema struct {
	SchemaVersion int                   `json:"schemaVersion"`
	Scope         string                `json:"scope"`
	Excluded      string                `json:"excludedConfigurationSummary"`
	ExportedAt    *time.Time            `json:"exportedAt"`
	Settings      []setting             `json:"settings"`
	OIDC          []oidc.Definition     `json:"oidcProviders"`
	Geocoding     []geocodingDefinition `json:"customGeocodingProviders"`
}

//openapi:schema CustomGeocodingProviderBackupDto
type geocodingDefinition geocode.Definition

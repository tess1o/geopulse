package backup

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/pg"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, s *Service) {
	h := handler{s}
	r.Admin("GET /admin/backups/config", h.config)
	r.Admin("PUT /admin/backups/config", h.configure)
	r.Admin("PUT /admin/backups/password", h.password)
	r.Admin("GET /admin/backups/status", func(w http.ResponseWriter, _ *http.Request, _ uuid.UUID) error { return web.WriteJSON(w, s.status()) })
	r.Admin("GET /admin/backups/files", h.files)
	r.Admin("GET /admin/backups/files/{fileName}", h.download)
	r.Admin("DELETE /admin/backups/files/{fileName}", h.delete)
	r.Admin("POST /admin/backups/run-now", h.make)
	r.Admin("GET /admin/backups/download", h.makeAndDownload)
	r.Admin("POST /admin/backups/restore/upload", h.restoreUploaded)
	r.Admin("POST /admin/backups/restore/local", h.restoreLocal)
	r.Admin("POST /admin/backups/restore/retry", h.retry)
	r.Admin("POST /admin/backups/restore/discard", h.discard)
	r.Public("GET /system/maintenance", func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
		w.Header().Set("Pragma", "no-cache")
		return web.WriteJSON(w, s.maintenanceStatus())
	})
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

func (h handler) config(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	c, err := h.Config(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, c)
}

// saved answers with the settings as they are after a change.
func (h handler) saved(w http.ResponseWriter, r *http.Request, err error) error {
	if why, ok := settings.Invalid(err); ok {
		return errInvalid(why)
	}
	if err != nil {
		return err
	}
	return h.config(w, r, uuid.UUID{})
}

type mode apprise.Mode

func (m *mode) UnmarshalText(text []byte) error {
	return web.OneOf(m, text, mode(apprise.URLs), mode(apprise.KeyTag))
}

func (h handler) configure(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body struct {
		Config
		Mode mode `json:"healthAppriseRoutingMode"` // instead of that of Config, which accepts everything
	}
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	c := body.Config
	c.Mode = apprise.Mode(body.Mode)
	return h.saved(w, r, h.Configure(r.Context(), settings.By{ID: userID, IP: web.ClientIP(r)}, &c))
}

func (h handler) password(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body struct {
		Password string `json:"password"`
	}
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return h.saved(w, r, h.setPassword(r.Context(), settings.By{ID: userID, IP: web.ClientIP(r)}, body.Password))
}

func (h handler) files(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	files, err := h.Files(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, files)
}

func (h handler) make(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	web.WithoutDeadlines(w)
	f, operation, err := h.Make(web.WithoutTimeout(r), "manual-local")
	if err != nil {
		return err
	}
	h.log(r, userID, "ADMIN_FULL_BACKUP_CREATED", f.Name, operation, nil)
	return web.WriteJSON(w, map[string]any{"fileName": f.Name, "sizeBytes": f.Size})
}

func (h handler) makeAndDownload(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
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

func (h handler) download(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	web.WithoutDeadlines(w)
	name := r.PathValue("fileName")
	path, err := h.path(r.Context(), name)
	if err != nil {
		return err
	}
	h.log(r, userID, "ADMIN_FULL_BACKUP_DOWNLOADED", name, uuid.New().String(), nil)
	return send(w, path, name, func(out io.Writer, in io.Reader) error {
		_, err := io.Copy(out, in)
		return err
	})
}

func (h handler) delete(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	name := r.PathValue("fileName")
	if err := h.deleteFile(r.Context(), name); err != nil {
		return err
	}
	h.log(r, userID, "ADMIN_FULL_BACKUP_DELETED", name, uuid.New().String(), nil)
	return web.NoContent(w)
}

// accepted answers that a restore has begun.
func (h handler) accepted(w http.ResponseWriter, r *http.Request, userID uuid.UUID, restore *Restore, err error) error {
	if err != nil {
		return err
	}
	h.log(r, userID, "ADMIN_FULL_BACKUP_IMPORTED", restore.FileName, restore.OperationID, nil)
	return web.WriteAccepted(w, map[string]any{"operationId": restore.OperationID, "state": preparing})
}

// restoreUploaded saves the file first, because the password may come after it.
func (h handler) restoreUploaded(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	web.WithoutDeadlines(w)
	form, err := r.MultipartReader()
	if err != nil {
		return errInvalid("Backup file is required")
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
			return errInvalid("The upload is not complete")
		}
		switch {
		case part.FormName() == "file" && path == "":
			if path, err = h.saveUpload(part); err != nil {
				return err
			}
			name = part.FileName()
		case part.FormName() == "password":
			text, err := io.ReadAll(io.LimitReader(part, 8*mostPassword))
			if err != nil {
				return errInvalid("The upload is not complete")
			}
			password = string(text)
		}
	}
	if path == "" {
		return errInvalid("Backup file is required")
	}
	restore, err := h.Restore(web.WithoutTimeout(r), func(to string) error { return os.Rename(path, to) }, name, password)
	return h.accepted(w, r, userID, restore, err)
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

func (h handler) restoreLocal(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body struct {
		FileName string `json:"fileName"`
		Password string `json:"password"`
	}
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	path, err := h.path(r.Context(), body.FileName)
	if err != nil {
		return err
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
	return h.accepted(w, r, userID, restore, err)
}

func (h handler) retry(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	restore, err := h.Service.retry(r.Context())
	if err != nil {
		return err
	}
	h.log(r, userID, "ADMIN_FULL_RESTORE_RETRIED", restore.FileName, restore.OperationID, nil)
	return web.WriteAccepted(w, h.status())
}

func (h handler) discard(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	restore, err := h.drop(r.Context())
	if err != nil {
		return err
	}
	h.log(r, userID, "ADMIN_FULL_RESTORE_DISCARDED", restore.FileName, restore.OperationID, nil)
	return web.WriteJSON(w, h.status())
}

type transferHandler struct{ *Transfer }

// TransferRoutes registers the export and import of settings.
func TransferRoutes(r *web.Router, t *Transfer, db pg.DB) {
	h := transferHandler{t}
	r.Admin("GET /admin/backups/settings/exports", func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		p, err := t.export(r.Context())
		if err != nil {
			return err
		}
		if err := audit.Log(r.Context(), db, audit.Entry{Admin: &userID, Action: "ADMIN_SETTINGS_EXPORTED", Target: "SETTING", TargetID: "admin-settings-backup", IP: web.ClientIP(r),
			Details: map[string]any{"settings": len(p.Settings), "oidcProviders": len(p.OIDC), "customGeocodingProviders": len(p.Geocoding)}}); err != nil {
			return err
		}
		name := fmt.Sprintf("geopulse-admin-settings-%d.json", time.Now().Unix())
		return web.WriteFile(w, name, "application/json; charset=utf-8", func(out io.Writer) error { return json.MarshalWrite(out, p, jsontext.WithIndent("  ")) })
	})
	r.Admin("POST /admin/backups/settings/imports", h.load)
}

func (h transferHandler) load(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		return errPortable("Admin settings backup file is required")
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	result, err := h.Transfer.load(r.Context(), settings.By{ID: userID, IP: web.ClientIP(r)}, content)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, result)
}

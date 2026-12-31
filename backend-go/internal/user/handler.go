package user

import (
	"cmp"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ service *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.Public("POST /registrations", h.register)
	r.User("GET /users/me", h.profile)
	r.User("PATCH /users/me", h.updateProfile)
	r.User("PUT /users/me/avatar", h.setAvatar)
	r.User("GET /users/{id}/avatar", h.avatar)
	r.User("PUT /users/me/password", h.changePassword, web.ScopeAll)
	r.User("POST /users/me/deletion", h.deleteAccount, web.ScopeAll)
	r.User("GET /preferences/timeline-display", h.display)
	r.User("PUT /preferences/timeline-display", h.updateDisplay)

	r.AdminView("GET /admin/users", h.accounts)
	r.AdminView("GET /admin/users/{id}", h.account)
	r.Admin("PUT /admin/users/{id}/status", h.setActive)
	r.Admin("PUT /admin/users/{id}/role", h.setRole)
	r.Admin("POST /admin/users/{id}/password-resets", h.resetPassword)
	r.Admin("DELETE /admin/users/{id}", h.delete)
	r.AdminView("GET /admin/users/{id}/deletion", h.deletion)
	r.Admin("POST /admin/users/{id}/deletion/retries", h.retryDeletion)
}

func (h handler) register(w http.ResponseWriter, r *http.Request) error {
	var body Registration
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	profile, err := h.service.Register(r.Context(), body.New())
	if err != nil {
		return err
	}
	return web.WriteCreated(w, profile)
}

func (h handler) profile(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	profile, err := h.service.Profile(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, profile)
}

func (h handler) updateProfile(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body profileRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	update := Update{FullName: body.FullName, Avatar: body.Avatar, Timezone: body.Timezone}
	if body.UIPreferences != nil {
		var err error
		if update.UI, err = changes(body.UIPreferences); err != nil {
			return err
		}
	}
	profile, err := h.service.UpdateProfile(r.Context(), userID, update)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, profile)
}

func (h handler) setAvatar(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	const form = 64 << 10 // what the form around the picture may add
	r.Body = http.MaxBytesReader(w, r.Body, int64(h.service.cfg.AvatarMaxBytes)+form)
	file, header, err := r.FormFile("file")
	if err != nil {
		return invalidAvatar("No avatar file uploaded, or it is too large")
	}
	defer file.Close()
	image, err := io.ReadAll(file)
	if err != nil {
		return invalidAvatar("Avatar image is too large")
	}
	path, err := h.service.SetAvatar(r.Context(), userID, header.Header.Get("Content-Type"), image)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]string{"avatar": path})
}

func (h handler) avatar(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return problem.NotFound("NOT_FOUND", "Resource not found")
	}
	a, err := h.service.Avatar(r.Context(), id)
	if err != nil {
		return err
	}
	if a == nil {
		return problem.NotFound("NOT_FOUND", "Avatar not found")
	}
	etag := fmt.Sprintf(`"%d-%d"`, a.UpdatedAt.UnixMilli(), a.SizeBytes)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache, max-age=0")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	w.Header().Set("Content-Type", a.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(a.ImageData)))
	_, err = w.Write(a.ImageData)
	return err
}

func (h handler) changePassword(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body passwordRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	if err := h.service.ChangePassword(r.Context(), userID, web.WhoIs(r).Session, body.OldPassword, body.NewPassword); err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]bool{"hasPassword": true})
}

func (h handler) deleteAccount(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body deletionRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	d, err := h.service.DeleteAccount(r.Context(), userID, body.Password, body.Email, web.ClientIP(r))
	if err != nil {
		return err
	}
	return web.WriteAccepted(w, newDeletionResponse(d))
}

func (h handler) display(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	settings, err := h.service.Display(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, settings)
}

func (h handler) updateDisplay(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body displayRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	fields, err := changes(&body)
	if err != nil {
		return err
	}
	settings, err := h.service.UpdateDisplay(r.Context(), userID, fields)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, settings)
}

func (h handler) accounts(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	page, err := web.ReadPage(r, 10, 200)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	search := Search{Text: q.Get("search"), SortBy: cmp.Or(q.Get("sortBy"), "createdAt"), Offset: page.Offset(), Limit: int64(page.Size),
		Descending: strings.EqualFold(cmp.Or(q.Get("sortDirection"), "desc"), "desc")}
	accounts, total, err := h.service.Accounts(r.Context(), search)
	if err != nil {
		return err
	}
	items := make([]accountResponse, len(accounts))
	for i := range accounts {
		items[i] = newAccountResponse(&accounts[i])
	}
	return web.WritePage(w, page, items, total)
}

// about calls work with the user in the path and the administrator who asks.
func about(r *http.Request, by uuid.UUID, work func(by By, id uuid.UUID) error) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	return work(By{by, web.ClientIP(r)}, id)
}

func (h handler) account(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return about(r, userID, func(_ By, id uuid.UUID) error {
		a, err := h.service.Account(r.Context(), id)
		if err != nil {
			return err
		}
		return web.WriteJSON(w, accountDetails{newAccountResponse(a), a.EmailVerified, a.Avatar, a.Timezone, a.LastGpsPointAt, a.HasPassword})
	})
}

func (h handler) setActive(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return about(r, userID, func(by By, id uuid.UUID) error {
		var body struct {
			Active bool `json:"active"`
		}
		if err := web.ReadJSON(w, r, &body); err != nil {
			return err
		}
		if err := h.service.SetActive(r.Context(), by, id, body.Active); err != nil {
			return err
		}
		return web.NoContent(w)
	})
}

func (h handler) setRole(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return about(r, userID, func(by By, id uuid.UUID) error {
		var body roleRequest
		if err := web.ReadJSON(w, r, &body); err != nil {
			return err
		}
		if err := h.service.SetRole(r.Context(), by, id, string(body.Role)); err != nil {
			return err
		}
		return web.NoContent(w)
	})
}

func (h handler) resetPassword(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return about(r, userID, func(by By, id uuid.UUID) error {
		temporary, err := h.service.ResetPassword(r.Context(), by, id)
		if err != nil {
			return err
		}
		return web.WriteJSON(w, map[string]string{"temporaryPassword": temporary})
	})
}

func (h handler) delete(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return about(r, userID, func(by By, id uuid.UUID) error {
		d, err := h.service.Delete(r.Context(), by, id)
		if err != nil {
			return err
		}
		return web.WriteAccepted(w, newDeletionResponse(d))
	})
}

func (h handler) deletion(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return about(r, userID, func(_ By, id uuid.UUID) error {
		d, err := h.service.Deletion(r.Context(), id)
		if err != nil {
			return err
		}
		return web.WriteJSON(w, newDeletionResponse(d))
	})
}

func (h handler) retryDeletion(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return about(r, userID, func(_ By, id uuid.UUID) error {
		d, err := h.service.RetryDeletion(r.Context(), id)
		if err != nil {
			return err
		}
		return web.WriteJSON(w, newDeletionResponse(d))
	})
}

package user

import (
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
	registration := r.API("Registration")
	registration.Public("POST /registrations", "UserResource_registerUser", h.register, web.Created)
	api := r.API("Profile & Preferences")
	api.User("GET /users/me", "UserResource_getCurrentUserProfile", h.profile)
	api.User("PATCH /users/me", "UserResource_updateProfile", h.updateProfile)
	api.User("PUT /users/me/avatar", "UserResource_uploadAvatar", h.setAvatar)
	api.User("GET /users/{userId}/avatar", "UserResource_getUserAvatar", h.avatar, web.Sends("image/jpeg", "image/png", "image/webp"))
	api.User("PUT /users/me/password", "UserResource_changePassword", h.changePassword, web.Scopes(web.ScopeAll))
	api.User("POST /users/me/deletion", "UserResource_deleteAccount", h.deleteAccount, web.Accepted, web.Scopes(web.ScopeAll))
	api.User("GET /preferences/timeline-display", "UserResource_getTimelineDisplayPreferences", h.display)
	api.User("PUT /preferences/timeline-display", "UserResource_updateTimelineDisplayPreferences", h.updateDisplay)

	admin := r.API("Admin: Users")
	admin.AdminView("GET /admin/users", "AdminUserResource_getUsers", h.accounts)
	admin.AdminView("GET /admin/users/{id}", "AdminUserResource_getUserById", h.account)
	admin.Admin("PUT /admin/users/{id}/status", "AdminUserResource_updateUserStatus", h.setActive)
	admin.Admin("PUT /admin/users/{id}/role", "AdminUserResource_updateUserRole", h.setRole)
	admin.Admin("POST /admin/users/{id}/password-resets", "AdminUserResource_resetPassword", h.resetPassword)
	admin.Admin("DELETE /admin/users/{id}", "AdminUserResource_deleteUser", h.delete, web.Accepted)
	admin.AdminView("GET /admin/users/{id}/deletion", "AdminUserResource_getUserDeletion", h.deletion)
	admin.Admin("POST /admin/users/{id}/deletion/retries", "AdminUserResource_retryUserDeletion", h.retryDeletion)
}

// Register an account
//
// Creates an account with email and password. Only available when password registration is enabled by the administrator; otherwise use an invitation
// link. The new user signs in afterwards.
//
//openapi:answer Account created
func (h handler) register(r *http.Request, body Registration) (*Profile, error) {
	return h.service.Register(r.Context(), body.New())
}

// Get your profile
//
// Returns the signed-in user: ID, email, name, role, timezone, avatar, and preferences. Useful for checking which user an API token belongs to.
func (h handler) profile(r *http.Request, userID uuid.UUID, _ web.None) (*Profile, error) {
	return h.service.Profile(r.Context(), userID)
}

// Update your profile
//
// Updates the signed-in user's full name, avatar choice, timezone, and UI preferences such as the distance unit. The timezone is used for daily
// statistics, digests, and other day-based views.
func (h handler) updateProfile(r *http.Request, userID uuid.UUID, body profileRequest) (*Profile, error) {
	update := Update{FullName: body.FullName, Avatar: body.Avatar, Timezone: body.Timezone}
	if body.UIPreferences != nil {
		var err error
		if update.UI, err = changes(body.UIPreferences); err != nil {
			return nil, err
		}
	}
	return h.service.UpdateProfile(r.Context(), userID, update)
}

//openapi:schema -
type avatarForm struct {
	File web.Upload `json:"file"`
}

type avatarInput struct{ writer http.ResponseWriter }

func (q *avatarInput) Read(p *web.Parameters) {
	p.Form("multipart/form-data", &avatarForm{}, func(w http.ResponseWriter, _ *http.Request) error {
		q.writer = w
		return nil
	})
}

//openapi:schema AvatarResponse
type avatarResponse struct {
	Avatar string `json:"avatar"`
}

// Upload an avatar image
//
// Uploads a custom avatar image (multipart field `file`) for the signed-in user and returns its path.
func (h handler) setAvatar(r *http.Request, userID uuid.UUID, q avatarInput) (out avatarResponse, err error) {
	const form = 64 << 10 // what the form around the picture may add
	r.Body = http.MaxBytesReader(q.writer, r.Body, int64(h.service.cfg.AvatarMaxBytes)+form)
	file, header, err := r.FormFile("file")
	if err != nil {
		return out, invalidAvatar("No avatar file uploaded, or it is too large")
	}
	defer file.Close()
	image, err := io.ReadAll(file)
	if err != nil {
		return out, invalidAvatar("Avatar image is too large")
	}
	path, err := h.service.SetAvatar(r.Context(), userID, header.Header.Get("Content-Type"), image)
	if err != nil {
		return out, err
	}
	return avatarResponse{path}, nil
}

type avatarQuery struct {
	ID          uuid.UUID
	IfNoneMatch string
}

func (q *avatarQuery) Read(p *web.Parameters) {
	p.Path("userId", &q.ID, "User ID.")
	p.Header("If-None-Match", &q.IfNoneMatch, "ETag from a previous response, to receive `304 Not Modified` when the avatar is unchanged.")
}

// Get a user's avatar
//
// Returns the custom avatar image of a user. Supports `If-None-Match` with the returned `ETag`, answering `304 Not Modified` when the image has not
// changed.
//
//openapi:answer User avatar
func (h handler) avatar(r *http.Request, _ uuid.UUID, q avatarQuery) (web.Raw, error) {
	a, err := h.service.Avatar(r.Context(), q.ID)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, problem.NotFound("NOT_FOUND", "Avatar not found")
	}
	etag := fmt.Sprintf(`"%d-%d"`, a.UpdatedAt.UnixMilli(), a.SizeBytes)
	return func(w http.ResponseWriter) error {
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "private, no-cache, max-age=0")
		if q.IfNoneMatch == etag {
			w.WriteHeader(http.StatusNotModified)
			return nil
		}
		w.Header().Set("Content-Type", a.ContentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(a.ImageData)))
		_, err := w.Write(a.ImageData)
		return err
	}, nil
}

//openapi:schema PasswordStatusResponse
type passwordStatus struct {
	HasPassword bool `json:"hasPassword"`
}

// Change your password
//
// Changes the signed-in user's password. The current password is required when one is set; accounts created through OIDC can set a first password this
// way. All other sessions of the user are signed out.
func (h handler) changePassword(r *http.Request, userID uuid.UUID, body passwordRequest) (passwordStatus, error) {
	err := h.service.ChangePassword(r.Context(), userID, web.WhoIs(r).Session, body.OldPassword, body.NewPassword)
	return passwordStatus{true}, err
}

// Delete your account
//
// Starts permanently deleting the signed-in user's account and all of its data, and returns at once. Confirm with the current password, or with the
// account's email address when it has no password. All sessions, API tokens, GPS sources, shares and friendships end immediately; the data is then
// deleted in the background. The last active administrator cannot be deleted. This cannot be undone.
//
//openapi:answer Deletion started
func (h handler) deleteAccount(r *http.Request, userID uuid.UUID, body deletionRequest) (*deletionResponse, error) {
	d, err := h.service.DeleteAccount(r.Context(), userID, body.Password, body.Email, web.ClientIP(r))
	return newDeletionResponse(d), err
}

// Get timeline display settings
//
// Returns the signed-in user's timeline display settings with defaults applied, and related server capabilities.
func (h handler) display(r *http.Request, userID uuid.UUID, _ web.None) (DisplaySettings, error) {
	return h.service.Display(r.Context(), userID)
}

// Update timeline display settings
//
// Changes how the timeline is shown, such as path styles and map options. Does not regenerate the timeline. Fields that are not sent stay unchanged;
// empty strings reset a field to its default.
//
//openapi:answer Updated timeline display settings
func (h handler) updateDisplay(r *http.Request, userID uuid.UUID, body displayRequest) (DisplaySettings, error) {
	fields, err := changes(&body)
	if err != nil {
		return DisplaySettings{}, err
	}
	return h.service.UpdateDisplay(r.Context(), userID, fields)
}

type accountsQuery struct {
	web.Page
	Text, Sort, Direction string
}

func (q *accountsQuery) Read(p *web.Parameters) {
	q.Size, q.Sort, q.Direction = 10, "createdAt", "desc"
	p.Query("page", &q.Number, "Page number, starting at 0.")
	p.Query("size", &q.Size, "Page size, from 1 to 200. Defaults to 10.")
	p.Query("search", &q.Text, "Text to search for in email or full name.")
	p.Query("sortBy", &q.Sort, "Sort field, such as `createdAt` (default), `email`, `fullName`, `role`, or `active`.")
	p.Query("sortDirection", &q.Direction, "Sort direction: `asc` or `desc`. Defaults to `desc`.")
}

func (q *accountsQuery) Validate(c *problem.Check) { q.Page.Check(c, 200) }

// List users
//
// Returns user accounts one page at a time, with role, status, number of GPS points, and linked OIDC providers.
func (h handler) accounts(r *http.Request, _ uuid.UUID, q accountsQuery) (out web.PageOf[accountResponse], err error) {
	search := Search{Text: q.Text, SortBy: q.Sort, Offset: q.Offset(), Limit: int64(q.Size), Descending: strings.EqualFold(q.Direction, "desc")}
	accounts, total, err := h.service.Accounts(r.Context(), search)
	if err != nil {
		return out, err
	}
	items := make([]accountResponse, len(accounts))
	for i := range accounts {
		items[i] = newAccountResponse(&accounts[i])
	}
	return q.Page.Of(items, total), nil
}

type adminUserID struct{ ID uuid.UUID }

func (q *adminUserID) Read(p *web.Parameters) { p.Path("id", &q.ID, "User ID.") }

// Get a user
//
// Returns a user's account details, including timezone, last GPS point time, linked OIDC providers, and whether a password is set.
func (h handler) account(r *http.Request, _ uuid.UUID, q adminUserID) (*accountDetails, error) {
	a, err := h.service.Account(r.Context(), q.ID)
	if err != nil {
		return nil, err
	}
	return &accountDetails{
		ID: a.ID, Email: a.Email, FullName: a.FullName, Role: a.Role, Active: a.IsActive, EmailVerified: a.EmailVerified,
		Avatar: a.Avatar, Timezone: a.Timezone, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt, GpsPointsCount: a.GpsPointsCount,
		LastGpsPointAt: a.LastGpsPointAt, LinkedOidcProviders: a.LinkedProviders, Deletion: newDeletionResponse(a.Deletion), HasPassword: a.HasPassword,
	}, nil
}

//openapi:schema UpdateUserStatusRequest
type activeRequest struct {
	Active bool `json:"active" example:"false"`
}

type activeInput struct {
	adminUserID
	Body activeRequest
}

func (q *activeInput) Read(p *web.Parameters) {
	q.adminUserID.Read(p)
	p.Body(&q.Body)
}

// Enable or disable a user
//
// Enables or disables a user account. Disabled users cannot sign in. Administrators cannot disable their own account. The change is recorded in the
// audit log.
func (h handler) setActive(r *http.Request, userID uuid.UUID, q activeInput) (web.None, error) {
	return web.None{}, h.service.SetActive(r.Context(), By{userID, web.ClientIP(r)}, q.ID, q.Body.Active)
}

type roleInput struct {
	adminUserID
	Body roleRequest
}

func (q *roleInput) Read(p *web.Parameters) {
	q.adminUserID.Read(p)
	p.Body(&q.Body)
}

// Change a user's role
//
// Sets a user's role to `USER` or `ADMIN`. The last administrator cannot be demoted. The change is recorded in the audit log.
func (h handler) setRole(r *http.Request, userID uuid.UUID, q roleInput) (web.None, error) {
	return web.None{}, h.service.SetRole(r.Context(), By{userID, web.ClientIP(r)}, q.ID, string(q.Body.Role))
}

//openapi:schema ResetPasswordResponse
type passwordResetResponse struct {
	Password string `json:"temporaryPassword"`
}

// Reset a user's password
//
// Replaces a user's password with a generated temporary password and returns it once. Give it to the user so they can sign in and change it. The reset
// is recorded in the audit log.
func (h handler) resetPassword(r *http.Request, userID uuid.UUID, q adminUserID) (passwordResetResponse, error) {
	password, err := h.service.ResetPassword(r.Context(), By{userID, web.ClientIP(r)}, q.ID)
	return passwordResetResponse{password}, err
}

// Delete a user
//
// Starts permanently deleting a user and all of their data, and returns at once. The user is locked out immediately: sessions, API tokens, GPS sources,
// shares and friendships are removed. The data is then deleted in the background; follow it with `GET /admin/users/{id}/deletion` or the `deletion`
// field of the user. Repeating the request returns the deletion in progress. Administrators cannot delete their own account or the last active
// administrator. This cannot be undone. The request is recorded in the audit log.
//
//openapi:answer Deletion started
func (h handler) delete(r *http.Request, userID uuid.UUID, q adminUserID) (*deletionResponse, error) {
	d, err := h.service.Delete(r.Context(), By{userID, web.ClientIP(r)}, q.ID)
	return newDeletionResponse(d), err
}

// Get a user deletion
//
// Returns the progress of a user's deletion. It stays available after the user is gone, with status `COMPLETED`.
func (h handler) deletion(r *http.Request, _ uuid.UUID, q adminUserID) (*deletionResponse, error) {
	d, err := h.service.Deletion(r.Context(), q.ID)
	return newDeletionResponse(d), err
}

// Retry a user deletion
//
// Starts a failed user deletion again where it stopped. The user stays locked out while the deletion is pending, including after it failed.
func (h handler) retryDeletion(r *http.Request, _ uuid.UUID, q adminUserID) (*deletionResponse, error) {
	d, err := h.service.RetryDeletion(r.Context(), q.ID)
	return newDeletionResponse(d), err
}

package user

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

type UIPreferences map[string]any

func (UIPreferences) SchemaOf() any { return uiRequest{} }

//openapi:schema UserResponse
type Profile struct {
	UserID          uuid.UUID       `json:"userId"`
	FullName        *string         `json:"fullName"`
	Role            string          `json:"role"`
	DemoMode        bool            `json:"demoMode"`
	CanViewAdmin    bool            `json:"canViewAdmin"`
	AdminReadOnly   bool            `json:"adminReadOnly"`
	Email           string          `json:"email"`
	Timezone        string          `json:"timezone"`
	Avatar          *string         `json:"avatar"`
	HasPassword     bool            `json:"hasPassword"`
	CreatedAt       *time.Time      `json:"createdAt"`
	UIPreferences   UIPreferences   `json:"uiPreferences"`
	TimelineDisplay DisplaySettings `json:"timelineDisplay"`
}

func (s *Service) Profile(ctx context.Context, id uuid.UUID) (*Profile, error) {
	u, err := s.Find(ctx, id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, problem.NotFound("NOT_FOUND", "User not found")
	}
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	return s.profileOf(u, v), nil
}

func (s *Service) profileOf(u *User, v settings.Values) *Profile {
	isAdmin := u.Role == administrator
	demoAdmin := !isAdmin && s.cfg.Demo.Enabled && s.cfg.Demo.AdminReadOnly
	return &Profile{UserID: u.ID, FullName: u.FullName, Role: u.Role, DemoMode: s.cfg.Demo.Enabled, CanViewAdmin: isAdmin || demoAdmin,
		AdminReadOnly: demoAdmin, Email: u.Email, Timezone: u.Timezone, Avatar: u.Avatar, HasPassword: u.PasswordHash != "", CreatedAt: u.CreatedAt,
		UIPreferences: withDefaults(u.UI, defaultUI), TimelineDisplay: displaySettings(u, v)}
}

// Update is what users change about themselves. Nil stays as it is, except the name, which is then removed.
type Update struct {
	FullName *string
	Avatar   *string
	Timezone *string
	UI       map[string]any // a patch, see patch
}

var (
	defaultAvatar = regexp.MustCompile(`^/avatars/avatar(1[0-9]|20|[1-9])\.png$`)
	customAvatar  = regexp.MustCompile(`^/api/v1/users/[0-9a-fA-F-]{36}/avatar$`)
)

func (s *Service) UpdateProfile(ctx context.Context, userID uuid.UUID, update Update) (*Profile, error) {
	err := pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		u, err := st.toChange(ctx, userID)
		if err != nil {
			return err
		}
		u.FullName = update.FullName
		if update.Avatar != nil {
			path := strings.TrimSpace(*update.Avatar)
			if path != "" && !defaultAvatar.MatchString(path) && !customAvatar.MatchString(path) {
				return invalidProfile("Invalid avatar path. Allowed values: /avatars/avatar{1-20}.png or /api/v1/users/{uuid}/avatar")
			}
			if !customAvatar.MatchString(path) {
				if err := st.deleteAvatar(ctx, userID); err != nil {
					return err
				}
			}
			u.Avatar = &path
			if path == "" {
				u.Avatar = nil
			}
		}
		if update.Timezone != nil {
			u.Timezone = timezone(*update.Timezone)
		}
		if update.UI != nil {
			u.UI = patch(u.UI, update.UI)
			if target, ok := u.UI["defaultRedirectUrl"].(string); ok && !isInternalPath(target) {
				return invalidProfile("Default redirect URL must be an internal path")
			}
		}
		return st.update(ctx, u)
	})
	if err != nil {
		return nil, err
	}
	return s.Profile(ctx, userID)
}

func invalidProfile(detail string) error { return problem.BadRequest("BAD_REQUEST", detail) }

// isInternalPath keeps a redirect from leading to another site.
func isInternalPath(path string) bool {
	lower := strings.ToLower(path)
	for _, part := range []string{"http:", "https:", "javascript:", "data:", ".."} {
		if strings.Contains(lower, part) {
			return false
		}
	}
	return strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//")
}

// signatures are how files of the allowed types begin.
var signatures = map[string]func([]byte) bool{
	"image/jpeg": func(b []byte) bool { return bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}) },
	"image/png":  func(b []byte) bool { return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) },
	"image/webp": func(b []byte) bool { return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" },
}

// SetAvatar saves a picture and returns its path.
func (s *Service) SetAvatar(ctx context.Context, userID uuid.UUID, contentType string, image []byte) (string, error) {
	contentType, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(contentType)), ";")
	if contentType = strings.TrimSpace(contentType); contentType == "image/jpg" {
		contentType = "image/jpeg"
	}
	fits, allowed := signatures[contentType]
	switch {
	case len(image) == 0:
		return "", invalidAvatar("No avatar file uploaded")
	case len(image) > s.cfg.AvatarMaxBytes:
		return "", invalidAvatar("Avatar image is too large")
	case !allowed:
		return "", invalidAvatar("Unsupported avatar format. Allowed formats: JPEG, PNG, WEBP")
	case !fits(image):
		return "", invalidAvatar("Avatar file content does not match declared image type")
	}
	path := "/api/v1/users/" + userID.String() + "/avatar"
	return path, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if err := (store{tx}).saveAvatar(ctx, userID, contentType, image); err != nil {
			return err
		}
		return store{tx}.setAvatar(ctx, userID, path)
	})
}

func invalidAvatar(detail string) error { return problem.BadRequest("INVALID_AVATAR", detail) }

// Avatar returns nil when the user has not uploaded a picture.
func (s *Service) Avatar(ctx context.Context, userID uuid.UUID) (*avatar, error) {
	return store{s.db}.avatar(ctx, userID)
}

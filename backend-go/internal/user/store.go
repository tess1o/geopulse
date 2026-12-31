package user

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// User is an account.
type User struct {
	ID            uuid.UUID
	Email         string
	FullName      *string
	Role          string // USER or ADMIN
	EmailVerified bool   `db:"-"`
	Active        bool   // false when an administrator has disabled it or it is being deleted
	PasswordHash  string // or "" when the user signs in with a provider
	Timezone      string
	Avatar        *string
	CreatedAt     *time.Time
	UI            map[string]any // only what the user has changed
	Display       map[string]any
}

const selectUser = `
	SELECT u.id, u.email, u.full_name, u.role, coalesce(u.password_hash, '') AS password_hash, u.timezone, u.avatar, u.created_at,
		jsonb_strip_nulls(u.ui_preferences) AS ui, jsonb_strip_nulls(u.timeline_display_preferences) AS display,
		u.is_active AND NOT EXISTS (SELECT 1 FROM user_deletions d WHERE d.user_id = u.id AND d.status <> 'COMPLETED') AS active
	FROM users u `

// byID returns nil when there is no such user.
func (s store) byID(ctx context.Context, id uuid.UUID) (*User, error) {
	return pg.One[User](ctx, s.db, selectUser+`WHERE u.id = @id`, pg.Args{"id": id})
}

// toChange is byID for a change that saves what was read: until the transaction ends nobody else changes the user.
func (s store) toChange(ctx context.Context, id uuid.UUID) (*User, error) {
	if _, err := s.db.Exec(ctx, `SELECT FROM users WHERE id = @id FOR NO KEY UPDATE`, pg.Args{"id": id}); err != nil {
		return nil, err
	}
	return s.byID(ctx, id)
}

// byEmail ignores case, but an exact match wins: accounts from before that rule may differ only in case.
func (s store) byEmail(ctx context.Context, email string) (*User, error) {
	return pg.One[User](ctx, s.db, selectUser+`WHERE lower(u.email) = lower(@email) ORDER BY u.email = @email DESC, u.created_at, u.id LIMIT 1`,
		pg.Args{"email": email})
}

func (s store) insert(ctx context.Context, u *User, coverage bool) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO users (id, email, emailverified, password_hash, full_name, role, is_active, avatar, timezone, ui_preferences,
			coverage_enabled, created_at)
		VALUES (@id, @email, @verified, nullif(@password, ''), @name, @role, true, @avatar, @timezone, @ui, @coverage, now())`,
		pg.Args{"id": u.ID, "email": u.Email, "verified": u.EmailVerified, "password": u.PasswordHash, "name": u.FullName, "role": u.Role,
			"avatar": u.Avatar, "timezone": u.Timezone, "ui": u.UI, "coverage": coverage})
	return err
}

// update saves what users can change about themselves, except the password.
func (s store) update(ctx context.Context, u *User) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET full_name = @name, avatar = @avatar, timezone = @timezone, ui_preferences = @ui,
		timeline_display_preferences = @display, updated_at = now() WHERE id = @id`,
		pg.Args{"id": u.ID, "name": u.FullName, "avatar": u.Avatar, "timezone": u.Timezone, "ui": u.UI, "display": u.Display})
	return err
}

func (s store) setPassword(ctx context.Context, id uuid.UUID, hash string) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET password_hash = @hash, updated_at = now() WHERE id = @id`, pg.Args{"id": id, "hash": hash})
	return err
}

func (s store) setAvatar(ctx context.Context, id uuid.UUID, path string) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET avatar = @path, updated_at = now() WHERE id = @id`, pg.Args{"id": id, "path": path})
	return err
}

func (s store) promote(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET role = 'ADMIN', updated_at = now() WHERE id = @id`, pg.Args{"id": id})
	return err
}

func (s store) enableAsUser(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET role = 'USER', is_active = true, emailverified = true WHERE id = @id`, pg.Args{"id": id})
	return err
}

// Locks for the rest of a transaction. The numbers are those of the Java backend.
const (
	firstAdministrator = 0x47454F50554C5345 // who becomes the first administrator
	lastAdministrator  = 0x475041646d696e73 // whether an administrator may be removed
)

func (s store) lock(ctx context.Context, number int64) error {
	_, err := s.db.Exec(ctx, `SELECT pg_advisory_xact_lock(@number)`, pg.Args{"number": number})
	return err
}

// counts returns how many users and how many administrators there are.
func (s store) counts(ctx context.Context) (users, admins int, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE role = 'ADMIN') FROM users`).Scan(&users, &admins)
	return users, admins, err
}

// onlyUser returns the user of an installation with one.
func (s store) onlyUser(ctx context.Context) (id uuid.UUID, err error) {
	err = s.db.QueryRow(ctx, `SELECT id FROM users LIMIT 1`).Scan(&id)
	return id, err
}

// avatar is a picture a user has uploaded.
type avatar struct {
	ContentType string
	SizeBytes   int
	ImageData   []byte
	UpdatedAt   time.Time
}

func (s store) avatar(ctx context.Context, id uuid.UUID) (*avatar, error) {
	return pg.One[avatar](ctx, s.db, `SELECT content_type, size_bytes, image_data, updated_at FROM user_avatars WHERE user_id = @id`, pg.Args{"id": id})
}

func (s store) saveAvatar(ctx context.Context, id uuid.UUID, contentType string, image []byte) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_avatars (user_id, content_type, size_bytes, image_data) VALUES (@id, @type, @size, @image)
		ON CONFLICT (user_id) DO UPDATE SET content_type = excluded.content_type, size_bytes = excluded.size_bytes,
			image_data = excluded.image_data, updated_at = now()`, pg.Args{"id": id, "type": contentType, "size": len(image), "image": image})
	return err
}

func (s store) deleteAvatar(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM user_avatars WHERE user_id = @id`, pg.Args{"id": id})
	return err
}

func (s store) timezone(ctx context.Context, id uuid.UUID) (name string, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(timezone, '') FROM users WHERE id = @id`, pg.Args{"id": id}).Scan(&name)
	return name, err
}

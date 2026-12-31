package timelineconfig

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// In returns a store that sees the changes of a transaction.
func (s *Store) In(tx pg.DB) *Store { return &Store{tx, s.defaults} }

// Defaults apply to users who have changed nothing.
func (s *Store) Defaults() Config { return s.defaults }

// ForUser returns the defaults with what the user has changed.
func (s *Store) ForUser(ctx context.Context, userID uuid.UUID) (Config, error) {
	var changed []byte
	err := s.db.QueryRow(ctx, `
		SELECT (coalesce(jsonb_strip_nulls(timeline_preferences), '{}') || jsonb_strip_nulls(jsonb_build_object(
			'pathSimplificationEnabled', timeline_display_preferences->'pathSimplificationEnabled',
			'pathSimplificationTolerance', timeline_display_preferences->'pathSimplificationTolerance',
			'pathMaxPoints', timeline_display_preferences->'pathMaxPoints',
			'pathAdaptiveSimplification', timeline_display_preferences->'pathAdaptiveSimplification')))::text
		FROM users WHERE id = @user`, pg.Args{"user": userID}).Scan(&changed)
	if err != nil {
		return Config{}, err
	}
	c := s.defaults
	if err := json.Unmarshal(changed, &c); err != nil {
		return Config{}, fmt.Errorf("timeline preferences of user %s: %w", userID, err)
	}
	return c, nil
}

// choseBoats does not count when boats are on by default, as in Java: then the user gets them prepared by choosing them.
func choseBoats(ctx context.Context, tx pg.DB, userID uuid.UUID) (chosen bool, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce((timeline_preferences->>'boatEnabled')::boolean, false) FROM users WHERE id = $1`, userID).Scan(&chosen)
	return chosen, err
}

func save(ctx context.Context, tx pg.DB, userID uuid.UUID, changes map[string]any) error {
	_, err := tx.Exec(ctx, `UPDATE users SET timeline_preferences = coalesce(timeline_preferences, '{}') || @changes, updated_at = now() WHERE id = @user`,
		pg.Args{"user": userID, "changes": changes})
	return err
}

func reset(ctx context.Context, tx pg.DB, userID uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE users SET timeline_preferences = NULL, updated_at = now() WHERE id = @user`, pg.Args{"user": userID})
	return err
}

// Import saves the options of another GeoPulse. What this one does not know is left out. A value of a wrong type is refused, because no timeline could be made with it.
func Import(ctx context.Context, tx pg.DB, userID uuid.UUID, options map[string]any) error {
	known := map[string]any{}
	for name, value := range options {
		if byName[name] != nil && value != nil {
			known[name] = value
		}
	}
	if len(known) == 0 {
		return nil
	}
	text, err := json.Marshal(known)
	if err != nil {
		return err
	}
	var c Config
	if err := lenient.Unmarshal(text, &c); err != nil {
		return fmt.Errorf("preferences of the timeline: %w", err)
	}
	if text, err = json.Marshal(c); err != nil {
		return err
	}
	var typed map[string]any
	if err := json.Unmarshal(text, &typed); err != nil {
		return err
	}
	for name := range known {
		known[name] = typed[name] // a number that was text is a number now
	}
	return save(ctx, tx, userID, known)
}

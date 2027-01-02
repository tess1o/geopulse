package geocode

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

//openapi:schema NormalizationRuleDto
type rule struct {
	ID            int64                 `json:"id"`
	UserID        uuid.UUID             `json:"-"`
	RuleType      normalizationRuleType `json:"ruleType"`
	SourceCountry *string               `json:"sourceCountry"`
	SourceCity    *string               `json:"sourceCity"`
	TargetCountry *string               `json:"targetCountry"`
	TargetCity    *string               `json:"targetCity"`
	CreatedAt     time.Time             `json:"createdAt"`
	UpdatedAt     time.Time             `json:"updatedAt"`
}

const ruleColumns = `id, user_id, rule_type, source_country, source_city, target_country, target_city, created_at, updated_at`

func (s store) rules(ctx context.Context, userID uuid.UUID) ([]rule, error) {
	return pg.List[rule](ctx, s.db, `SELECT `+ruleColumns+` FROM user_location_normalization_rules WHERE user_id = @user ORDER BY id`, pg.Args{"user": userID})
}

func (s store) rule(ctx context.Context, id int64) (*rule, error) {
	return pg.One[rule](ctx, s.db, `SELECT `+ruleColumns+` FROM user_location_normalization_rules WHERE id = @id`, pg.Args{"id": id})
}

func (s store) writeRule(ctx context.Context, userID uuid.UUID, id int64, r rule) (*rule, error) {
	args := pg.Args{"user": userID, "id": id, "type": r.RuleType, "sourceCountry": r.SourceCountry, "sourceCity": r.SourceCity,
		"targetCountry": r.TargetCountry, "targetCity": r.TargetCity, "countryKey": optional(ruleKey(text(r.SourceCountry))), "cityKey": optional(ruleKey(text(r.SourceCity)))}
	if id == 0 {
		return pg.One[rule](ctx, s.db, `
			INSERT INTO user_location_normalization_rules (user_id, rule_type, source_country, source_city, target_country, target_city, source_country_norm, source_city_norm)
			VALUES (@user, @type, @sourceCountry, @sourceCity, @targetCountry, @targetCity, @countryKey, @cityKey)
			RETURNING `+ruleColumns, args)
	}
	return pg.One[rule](ctx, s.db, `
		UPDATE user_location_normalization_rules SET rule_type = @type, source_country = @sourceCountry, source_city = @sourceCity,
			target_country = @targetCountry, target_city = @targetCity, source_country_norm = @countryKey, source_city_norm = @cityKey, updated_at = now()
		WHERE id = @id AND user_id = @user RETURNING `+ruleColumns, args)
}

func (s store) deleteRule(ctx context.Context, userID uuid.UUID, id int64) (bool, error) {
	n, err := s.db.Exec(ctx, `DELETE FROM user_location_normalization_rules WHERE id = $1 AND user_id = $2`, id, userID)
	return n.RowsAffected() != 0, err
}

func conflictingRule(err error) bool {
	e, ok := errors.AsType[*pgconn.PgError](err)
	return ok && e.Code == "23505" && (e.ConstraintName == "ux_user_location_norm_rules_city" || e.ConstraintName == "ux_user_location_norm_rules_country")
}

func (s store) hasRules(ctx context.Context, userID uuid.UUID) (bool, error) {
	var has bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_location_normalization_rules WHERE user_id = $1)`, userID).Scan(&has)
	return has, err
}

func (s store) forResolution(ctx context.Context, userID uuid.UUID, id int64) (*result, error) {
	return pg.One[result](ctx, s.db, `SELECT `+resultColumns+` FROM reverse_geocoding_location g WHERE g.id = @id
		AND (g.user_id IS NULL OR g.user_id = @user)`, pg.Args{"id": id, "user": userID})
}

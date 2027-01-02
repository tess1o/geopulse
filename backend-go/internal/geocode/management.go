package geocode

import (
	"context"
	"errors"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

type Timeline interface {
	LockGeocodingEdit(ctx context.Context, tx pg.DB, userID uuid.UUID) error
	ChangeGeocodingReference(ctx context.Context, tx pg.DB, userID uuid.UUID, oldID, newID int64, name string) error
}

func invalidRequest(detail string) *problem.Error {
	return problem.BadRequest("INVALID_GEOCODING_REQUEST", detail)
}

func (g *Geocoder) get(ctx context.Context, userID uuid.UUID, id int64) (*result, error) {
	return visible(ctx, store{g.db}, userID, id)
}

func visible(ctx context.Context, s store, userID uuid.UUID, id int64) (*result, error) {
	row, err := s.visible(ctx, userID, id)
	if err == nil && row == nil {
		err = problem.NotFound("GEOCODING_RESULT_NOT_FOUND", "Geocoding result not found")
	}
	return row, err
}

func (g *Geocoder) change(ctx context.Context, userID uuid.UUID, id int64, edit func(store, *result) (*Address, error)) (out *result, err error) {
	area, err := g.MaxBoxArea(ctx)
	if err != nil {
		return nil, err
	}
	err = pg.InTx(ctx, g.db, func(tx pg.DB) error {
		if err := g.timeline.LockGeocodingEdit(ctx, tx, userID); err != nil {
			return err
		}
		s := store{tx}
		row, err := visible(ctx, s, userID, id)
		if err != nil {
			return err
		}
		a, err := edit(s, row)
		if err != nil {
			return err
		}
		if a == nil {
			out = row
			return nil
		}
		out, err = s.editable(ctx, userID, id, a, area)
		if err != nil {
			return err
		}
		if out == nil {
			return problem.NotFound("GEOCODING_RESULT_NOT_FOUND", "Geocoding result not found")
		}
		return g.timeline.ChangeGeocodingReference(ctx, tx, userID, id, out.ID, out.DisplayName)
	})
	return out, err
}

func (g *Geocoder) bulkUpdate(ctx context.Context, userID uuid.UUID, q bulkUpdate) (*bulkUpdateResult, error) {
	out := &bulkUpdateResult{TotalRequested: len(q.IDs), Failures: map[int64]string{}}
	for _, id := range q.IDs {
		_, err := g.change(ctx, userID, id, func(_ store, row *result) (*Address, error) {
			a := &Address{Name: row.DisplayName, City: row.City, Country: row.Country}
			if q.UpdateCity {
				a.City = optional(strings.TrimSpace(q.City))
			}
			if q.UpdateCountry {
				a.Country = optional(strings.TrimSpace(q.Country))
			}
			return a, nil
		})
		if err == nil {
			out.SuccessCount++
		} else if p, ok := errors.AsType[*problem.Error](err); ok {
			out.Failures[id] = p.Detail
		} else {
			return nil, err
		}
	}
	out.FailedCount = len(out.Failures)
	if out.SuccessCount == 0 {
		return nil, invalidRequest("Failed to update any geocoding results")
	}
	return out, nil
}

//openapi:schema BulkUpdateGeocodingResult
type bulkUpdateResult struct {
	TotalRequested int              `json:"totalRequested"`
	SuccessCount   int              `json:"successCount"`
	FailedCount    int              `json:"failedCount"`
	Failures       map[int64]string `json:"failures"`
}

//openapi:schema GeocodingProviderDTO
type providerInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Type        string `json:"type"`
	Enabled     bool   `json:"enabled"`
	Primary     bool   `json:"isPrimary"`
	Fallback    bool   `json:"isFallback"`
}

func (g *Geocoder) providers(ctx context.Context) ([]providerInfo, error) {
	v, err := g.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	providers, err := g.enabled(ctx, v)
	if err != nil {
		return nil, err
	}
	list := make([]providerInfo, 0, len(providers))
	for _, p := range providers {
		name := p.id()
		list = append(list, providerInfo{
			name, p.name, p.kind, true, strings.EqualFold(name, v.String(primaryKey)), strings.EqualFold(name, v.String(fallbackKey)),
		})
	}
	return list, nil
}

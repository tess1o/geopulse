package geocode

import (
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

type pendingPreview struct {
	id         uuid.UUID
	resultID   int64
	provider   string
	expires    time.Time
	snapshot   string
	candidates []Candidate
}

type candidatePreview struct {
	ID         uuid.UUID      `json:"previewId"`
	Candidates []candidateRow `json:"candidates"`
}

type candidateRow struct {
	ID          int      `json:"id"`
	DisplayName string   `json:"displayName"`
	Category    *string  `json:"category"`
	Description *string  `json:"address"`
	City        *string  `json:"city"`
	Country     *string  `json:"country"`
	Latitude    *float64 `json:"latitude"`
	Longitude   *float64 `json:"longitude"`
	Distance    *float64 `json:"distanceMeters"`
}

func (g *Geocoder) preview(ctx context.Context, userID uuid.UUID, id int64, provider string) (*candidatePreview, error) {
	row, err := g.get(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if err := g.requireProvider(ctx, provider); err != nil {
		return nil, err
	}
	now := time.Now()
	g.previews.Range(func(key, value any) bool {
		if !now.Before(value.(*pendingPreview).expires) {
			g.previews.CompareAndDelete(key, value)
		}
		return true
	})
	pending := &pendingPreview{id: uuid.New(), resultID: id, provider: provider, expires: now.Add(10 * time.Minute), snapshot: row.Snapshot}
	g.previews.Store(userID, pending)
	candidates, err := g.reverse(ctx, provider, Position{row.Latitude, row.Longitude}, true)
	if err != nil {
		g.previews.CompareAndDelete(userID, pending)
		return nil, problem.BadGateway("GEOCODING_PROVIDER_UNAVAILABLE", err.Error())
	}
	candidates = candidates[:min(10, len(candidates))]
	ready := *pending
	ready.candidates = candidates
	if !g.previews.CompareAndSwap(userID, pending, &ready) {
		return invalidPreview[candidatePreview]()
	}
	out := &candidatePreview{ID: ready.id, Candidates: make([]candidateRow, 0, len(candidates))}
	for i, c := range candidates {
		out.Candidates = append(out.Candidates, candidateRow{
			i, c.Name, c.Category, c.Description, c.City, c.Country, c.ResultLatitude, c.ResultLongitude,
			new(geo.Distance(row.Latitude, row.Longitude, *c.ResultLatitude, *c.ResultLongitude)),
		})
	}
	return out, nil
}

func invalidPreview[T any]() (*T, error) {
	return nil, invalidRequest("Candidate preview expired or changed. Reload candidates and select again.")
}

func (g *Geocoder) selectAddress(ctx context.Context, userID uuid.UUID, id int64, selection selection) (*result, error) {
	if _, err := g.get(ctx, userID, id); err != nil {
		return nil, err
	}
	value, ok := g.previews.Load(userID)
	if !ok {
		return invalidPreview[result]()
	}
	preview := value.(*pendingPreview)
	index := *selection.CandidateID
	if preview.id != *selection.PreviewID || preview.resultID != id || !time.Now().Before(preview.expires) || index >= len(preview.candidates) {
		return invalidPreview[result]()
	}
	if err := g.requireProvider(ctx, preview.provider); err != nil {
		return nil, err
	}
	return g.change(ctx, userID, id, func(s store, row *result) (*Address, error) {
		if row.Snapshot != preview.snapshot || !g.previews.CompareAndDelete(userID, preview) {
			return invalidPreview[Address]()
		}
		a := preview.candidates[index].Address
		return s.normalizedAddress(ctx, userID, row, &a)
	})
}

func (g *Geocoder) requireProvider(ctx context.Context, name string) error {
	list, err := g.providers(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(p providerInfo) bool { return strings.EqualFold(p.Name, name) }) {
		return invalidRequest("Unknown or disabled geocoding provider")
	}
	return nil
}

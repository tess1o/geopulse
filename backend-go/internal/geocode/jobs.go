package geocode

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

//openapi:schema ReverseGeocodingReconcileResult
type reconcileResult struct {
	TotalProcessed    int              `json:"totalProcessed"`
	SuccessfulUpdates int              `json:"successfulUpdates"`
	FailedUpdates     int              `json:"failedUpdates"`
	Errors            []reconcileError `json:"errors"`
}

//openapi:schema ReconcileError
type reconcileError struct {
	ID      int64  `json:"geocodingId"`
	Message string `json:"errorMessage"`
}

func (g *Geocoder) reconcileIDs(ctx context.Context, userID uuid.UUID, q reconcileRequest) ([]int64, error) {
	if q.All {
		return store{g.db}.resultIDs(ctx, userID, q.Filter)
	}
	return q.IDs, nil
}

func (g *Geocoder) reconcileOne(ctx context.Context, userID uuid.UUID, id int64, provider string) error {
	row, err := g.get(ctx, userID, id)
	if err != nil {
		return err
	}
	a, err := g.find(ctx, provider, row.Latitude, row.Longitude)
	if err != nil {
		return fmt.Errorf("Reconciliation failed: %w", err)
	}
	_, err = g.change(ctx, userID, id, func(s store, current *result) (*Address, error) {
		return s.normalizedAddress(ctx, userID, current, a)
	})
	return err
}

func errorDetail(err error) string {
	if p, ok := errors.AsType[*problem.Error](err); ok {
		return p.Detail
	}
	if errors.Is(err, context.Canceled) {
		return "Reconciliation canceled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "Reconciliation timed out"
	}
	if f, ok := errors.AsType[failure](err); ok {
		return "Reconciliation failed: " + f.Error()
	}
	return "Reconciliation failed"
}

func (g *Geocoder) reconcileNow(ctx context.Context, userID uuid.UUID, q reconcileRequest) (*reconcileResult, error) {
	ids, err := g.reconcileIDs(ctx, userID, q)
	if err != nil {
		return nil, err
	}
	out := &reconcileResult{TotalProcessed: len(ids), Errors: []reconcileError{}}
	for _, id := range ids {
		if err := g.reconcileOne(ctx, userID, id, q.Provider); err != nil {
			out.FailedUpdates++
			out.Errors = append(out.Errors, reconcileError{id, errorDetail(err)})
		} else {
			out.SuccessfulUpdates++
		}
	}
	return out, nil
}

func activeJob(id uuid.UUID) *problem.Error {
	return problem.Conflict("RECONCILIATION_ALREADY_ACTIVE", "A reconciliation job is already active").With(map[string]any{"jobId": id.String()})
}

func (g *Geocoder) startReconcile(ctx context.Context, userID uuid.UUID, q reconcileRequest) (uuid.UUID, error) {
	ids, err := g.reconcileIDs(ctx, userID, q)
	if err != nil {
		return uuid.Nil(), err
	}
	v, err := g.settings.Get(ctx)
	if err != nil {
		return uuid.Nil(), err
	}
	ms := v.Int("geocoding.reconcile.inter-item-delay-ms")
	if key := strings.ToLower(q.Provider); key == "geoapify" || key == "chibigeo" {
		ms = v.Int("geocoding." + key + ".delay-ms")
	}
	delay := time.Duration(max(0, ms)) * time.Millisecond
	circuitWait := time.Duration(max(0, v.Int("geocoding.reconcile.circuit-open-wait-ms"))) * time.Millisecond
	attempts := max(1, v.Int("geocoding.reconcile.item.max-attempts"))
	job, started := g.jobs.StartBatch(userID, q.Provider, len(ids), nil, func(ctx context.Context, report func(error, map[string]any)) error {
		failed := 0
		var last error
		for i, id := range ids {
			if i > 0 {
				if err := wait(ctx, delay); err != nil {
					return err
				}
			}
			for attempt := 1; attempt <= attempts; attempt++ {
				last = g.reconcileOne(ctx, userID, id, q.Provider)
				if last == nil || ctx.Err() != nil {
					break
				}
				if attempt < attempts && errors.Is(last, errCircuitOpen) {
					if err := wait(ctx, circuitWait); err != nil {
						return err
					}
				}
			}
			report(last, nil)
			if last != nil {
				failed++
			}
		}
		if failed > 0 && failed == len(ids) {
			suffix := "s"
			if failed == 1 {
				suffix = ""
			}
			return fmt.Errorf("Reconciliation failed for all %d item%s using provider %s: %s", failed, suffix, q.Provider, errorDetail(last))
		}
		return nil
	})
	if !started {
		return uuid.Nil(), activeJob(job)
	}
	return job, nil
}

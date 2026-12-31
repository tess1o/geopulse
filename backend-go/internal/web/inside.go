package web

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

type insideKey struct{}

// Ask sends a request of the backend to itself in the name of a user, and returns the JSON of the answer. The path is
// without /api/v1. An answer that is an error comes as a *problem.Error. The caller has checked that the user may ask.
func (router *Router) Ask(ctx context.Context, userID uuid.UUID, method, path string, body []byte) ([]byte, error) {
	r, err := http.NewRequestWithContext(context.WithValue(ctx, insideKey{}, userID), method, "http://inside"+apiRoot+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if len(body) > 0 {
		r.Header.Set("Content-Type", "application/json")
	}
	a := &kept{header: http.Header{}}
	router.ServeHTTP(a, r)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a.status < 400 {
		return a.body.Bytes(), nil
	}
	p := &problem.Error{Status: a.status}
	if err := json.Unmarshal(a.body.Bytes(), &struct {
		Code       *string         `json:"code"`
		Detail     *string         `json:"detail"`
		Field      *string         `json:"field"`
		Parameters *map[string]any `json:"parameters"`
	}{&p.Code, &p.Detail, &p.Field, &p.Parameters}); err != nil {
		return nil, fmt.Errorf("%s %s answered %d: %w", method, path, a.status, err)
	}
	return nil, p
}

func isInside(ctx context.Context) bool { return ctx.Value(insideKey{}) != nil }

// whoAsks trusts Ask, whose mark no request from outside can have.
func (router *Router) whoAsks(r *http.Request) (Identity, error) {
	if userID, ok := r.Context().Value(insideKey{}).(uuid.UUID); ok {
		return Identity{UserID: userID, Role: "USER"}, nil
	}
	return router.authenticate(r)
}

// kept is an answer that stays here.
type kept struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (k *kept) Header() http.Header { return k.header }

func (k *kept) WriteHeader(status int) {
	if k.status == 0 {
		k.status = status
	}
}

func (k *kept) Write(p []byte) (int, error) {
	k.WriteHeader(http.StatusOK)
	return k.body.Write(p)
}

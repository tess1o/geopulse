package immich

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/outbound"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// mask is shown instead of an API key.
const mask = "********"

func isUnchanged(key string) bool { return strings.TrimSpace(key) == "" || key == mask }

func cleanURL(url string) string { return strings.TrimSuffix(strings.TrimSpace(url), "/") }

// Connect saves the server of a user. The key they have stays when they send none.
func (s *Service) Connect(ctx context.Context, userID uuid.UUID, url, key string, enabled bool) error {
	before, err := store{s.db}.preferences(ctx, userID)
	if err != nil {
		return err
	}
	if isUnchanged(key) && before != nil {
		key = before.APIKey
	}
	url = cleanURL(url)
	if err := outbound.Check(ctx, url); err != nil {
		return problem.BadRequest("INVALID_IMMICH_CONFIG", err.Error())
	}
	return store{s.db}.save(ctx, userID, preferences{url, key, enabled, uuid.New()})
}

//openapi:schema ImmichConnectionStatus
type connectionStatus string

const (
	connected    connectionStatus = "CONNECTED"
	userNotFound connectionStatus = "USER_NOT_FOUND"
	keyNeeded    connectionStatus = "API_KEY_REQUIRED"
	wrongKey     connectionStatus = "AUTHENTICATION_FAILED"
	notFound     connectionStatus = "SERVER_NOT_FOUND"
	noAnswer     connectionStatus = "CONNECTION_TIMEOUT"
	otherFailure connectionStatus = "CONNECTION_FAILED"
)

//openapi:schema TestImmichConnectionResponse
type Tested struct {
	Success bool             `json:"success"`
	Status  connectionStatus `json:"status"`
	Photos  *int             `json:"totalAssets,omitzero"` // on the first page
	Details string           `json:"details,omitzero"`
}

// Test tries a server. Without a key it takes the stored one.
func (s *Service) Test(ctx context.Context, userID uuid.UUID, url, key string) (*Tested, error) {
	if isUnchanged(key) {
		p, err := store{s.db}.preferences(ctx, userID)
		if err != nil {
			return nil, err
		}
		if p == nil || strings.TrimSpace(p.APIKey) == "" {
			return &Tested{Status: keyNeeded, Details: "No API key provided and no saved API key found in database"}, nil
		}
		key = p.APIKey
	}
	found, err := s.client.server(cleanURL(url), key).search(ctx, "/api/search/metadata", question{Type: image})
	if err != nil {
		return explain(err), nil
	}
	photos := 0
	if found.Count != nil {
		photos = *found.Count
	}
	return &Tested{Success: true, Status: connected, Photos: &photos}, nil
}

func explain(err error) *Tested {
	code, isStatus := errors.AsType[StatusError](err)
	timeout, isNet := errors.AsType[net.Error](err)
	refused, isRefused := errors.AsType[outbound.RefusedError](err)
	switch {
	case isStatus && (code == 401 || code == 403):
		return &Tested{Status: wrongKey, Details: "Invalid API key or unauthorized access"}
	case isStatus && code == 404:
		return &Tested{Status: notFound, Details: "Could not reach the Immich server at the provided URL"}
	case isStatus:
		return &Tested{Status: otherFailure, Details: fmt.Sprintf("The Immich server responded with HTTP %d", code)}
	case isRefused:
		return &Tested{Status: otherFailure, Details: refused.Error()}
	case isNet && timeout.Timeout(), errors.Is(err, context.DeadlineExceeded), errors.Is(err, syscall.ECONNREFUSED):
		return &Tested{Status: noAnswer, Details: "Unable to connect to the server. Please check the URL and network connection"}
	}
	return &Tested{Status: otherFailure, Details: err.Error()}
}

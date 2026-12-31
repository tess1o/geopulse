// Package assistant answers questions about the data of a user: in a chat with a language model, and for programs that
// bring their own model (MCP). Both use the same tools, which only read. Most of them ask the API of the backend.
package assistant

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"maps"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// API is what the frontend uses as well. The path is without /api/v1.
type API interface {
	Ask(ctx context.Context, userID uuid.UUID, method, path string, body []byte) ([]byte, error)
}

// Users knows in which time zone somebody lives.
type Users interface {
	Zone(ctx context.Context, userID uuid.UUID) (*time.Location, error)
}

type Service struct {
	db       *pg.Pool
	api      API
	users    Users
	settings *settings.Store
	cipher   *secret.Cipher
	models   models
	memory   memory
	version  string
}

func NewService(db *pg.Pool, api API, users Users, values *settings.Store, cipher *secret.Cipher, version string) *Service {
	return &Service{db: db, api: api, users: users, settings: values, cipher: cipher, models: newModels(), version: version}
}

// failure tells the model what is wrong, so that it can try again or explain it to the user.
type failure struct {
	code    string
	message string
	details map[string]any
}

func (f *failure) Error() string { return f.code + ": " + f.message }

func fail(code, message string) *failure { return &failure{code: code, message: message} }

func (f *failure) with(name string, value any) *failure {
	details := maps.Clone(f.details)
	if details == nil {
		details = map[string]any{}
	}
	details[name] = value
	return &failure{f.code, f.message, details}
}

func invalid(argument, message string) *failure {
	return fail("INVALID_ARGUMENT", message).with("argument", argument)
}

// call uses a tool. The error is always a *failure, without the details of a fault of the backend, or that of the context.
func (s *Service) call(ctx context.Context, userID uuid.UUID, name string, arguments jsontext.Value) (jsontext.Value, error) {
	tool, ok := tools[name]
	if !ok {
		return nil, fail("UNKNOWN_TOOL", "There is no tool named "+name)
	}
	q := &question{Service: s, ctx: ctx, userID: userID, raw: arguments}
	if len(arguments) > 0 && json.Unmarshal(arguments, &q.arguments) != nil {
		return nil, fail("INVALID_ARGUMENT", "The arguments must be a JSON object")
	}
	answer, err := tool(q)
	if q.err != nil {
		err = q.err
	}
	if err == nil {
		return json.Marshal(answer)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if f, ok := errors.AsType[*failure](err); ok {
		return nil, f
	}
	if p, ok := errors.AsType[*problem.Error](err); ok && p.Code != "INTERNAL_ERROR" {
		return nil, &failure{p.Code, p.Detail, p.Parameters}
	}
	slog.Error("a tool of the assistant failed", "tool", name, "error", err)
	return nil, fail("TOOL_EXECUTION_ERROR", "GeoPulse could not answer this because of an error. This does not mean that there is no data.")
}

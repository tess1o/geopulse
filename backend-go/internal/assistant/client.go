package assistant

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/outbound"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// models connects to servers that speak the chat completions of OpenAI.
type models struct{ client *http.Client }

func newModels() models {
	client := outbound.NewClient(10 * time.Second) // to connect
	client.Timeout = 10 * time.Minute              // a model on a small machine needs its time
	return models{client}
}

func (m models) at(address, key string, needsKey bool) model {
	if !needsKey {
		key = ""
	}
	return model{m.client, strings.TrimRight(strings.TrimSpace(address), "/"), key}
}

type model struct {
	client  *http.Client
	address string
	key     string // or ""
}

type message struct {
	Role       string     `json:"role"`
	Content    *string    `json:"content,omitzero"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitzero"`
}

func say(role, text string) message { return message{Role: role, Content: &text} }

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type,omitzero"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chatRequest struct {
	Model           *string        `json:"model,omitzero"`
	Messages        []message      `json:"messages"`
	Tools           jsontext.Value `json:"tools"`
	ReasoningEffort *string        `json:"reasoning_effort,omitzero"`
}

type choice struct {
	Message      message `json:"message"`
	FinishReason string  `json:"finish_reason"`
}

type chatResponse struct {
	Choices []choice `json:"choices"`
	Usage   struct {
		Prompt     int64 `json:"prompt_tokens"`
		Completion int64 `json:"completion_tokens"`
	} `json:"usage"`
}

const mostAnswer = 16 << 20

// refusal is an answer of the server that is not a success.
type refusal struct {
	status int
	body   []byte
}

func (r *refusal) Error() string { return fmt.Sprintf("the AI provider answered %d", r.status) }

func (m model) send(ctx context.Context, method, path string, body io.Reader, answer any) error {
	r, err := http.NewRequestWithContext(ctx, method, m.address+path, body)
	if err != nil {
		return err
	}
	r.Header.Set("Accept", "application/json")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if m.key != "" {
		r.Header.Set("Authorization", "Bearer "+m.key)
	}
	response, err := m.client.Do(r)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	text, err := io.ReadAll(io.LimitReader(response.Body, mostAnswer))
	if response.StatusCode/100 != 2 {
		return &refusal{response.StatusCode, text}
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(text, answer)
}

func (m model) names(ctx context.Context) ([]string, error) {
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := m.send(ctx, http.MethodGet, "/models", nil, &list); err != nil {
		slog.Warn("the AI provider does not tell its models", "error", err)
		return nil, problem.BadRequest("AI_CONNECTION_FAILED", "Failed to connect to the AI provider")
	}
	if list.Data == nil {
		return nil, problem.BadRequest("AI_CONNECTION_FAILED", "AI provider returned an empty response")
	}
	names := []string{}
	for _, m := range list.Data {
		names = append(names, m.ID)
	}
	return names, nil
}

func (m model) chat(ctx context.Context, q chatRequest) (*chatResponse, error) {
	body, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	var answer chatResponse
	err = m.send(ctx, http.MethodPost, "/chat/completions", bytes.NewReader(body), &answer)
	if err == nil || ctx.Err() != nil {
		return &answer, err
	}
	r, ok := errors.AsType[*refusal](err)
	if !ok {
		slog.Warn("the AI provider cannot be used", "error", err)
		return nil, problem.BadGateway("AI_CONNECTION_FAILED", "Failed to connect to the AI provider")
	}
	return nil, r.explain(q.Model)
}

// explain tells the user what to do. What the server wrote is not logged: it may contain what the user has asked.
func (r *refusal) explain(model *string) error {
	var said struct {
		Error struct {
			Code any `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(r.body, &said) // some servers answer with plain text
	slog.Warn("the AI provider refuses a request", "status", r.status, "code", said.Error.Code)
	switch {
	case bytes.Contains(r.body, []byte("context_length_exceeded")):
		return &problem.Error{Status: http.StatusRequestEntityTooLarge, Code: "AI_CONTEXT_TOO_LARGE", Detail: "The conversation or data results are too large"}
	case r.status == http.StatusTooManyRequests:
		return &problem.Error{Status: http.StatusTooManyRequests, Code: "AI_RATE_LIMITED", Detail: "The AI provider rate limit was exceeded"}
	case r.status == http.StatusUnauthorized, r.status == http.StatusForbidden:
		return &problem.Error{Status: http.StatusUnprocessableEntity, Code: "AI_PROVIDER_AUTHENTICATION_FAILED", Detail: "The AI provider rejected the configured credentials"}
	case r.status >= 500 || r.status < 400:
		return problem.BadGateway("AI_CONNECTION_FAILED", fmt.Sprintf("The AI provider failed with status %d", r.status))
	case blank(model):
		return problem.BadRequest("AI_MODEL_NOT_SELECTED", "No model is set in the AI settings and the AI provider requires one")
	case said.Error.Code == "model_not_found":
		return problem.BadRequest("AI_MODEL_UNAVAILABLE", "The AI provider does not offer model "+*model).With(map[string]any{"model": *model})
	}
	return errRequest("The AI provider rejected the request")
}

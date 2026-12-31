package assistant

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

//go:embed system-message.txt
var systemMessage string

const mostRounds = 10 // of using tools for one question

// SystemMessage is what the administrator has chosen for everybody, or the one of GeoPulse.
func (s *Service) SystemMessage(ctx context.Context) (string, error) {
	values, err := s.settings.Get(ctx)
	if err != nil {
		return "", err
	}
	if text := values.String("ai.default-system-message"); strings.TrimSpace(text) != "" {
		return text, nil
	}
	return systemMessage, nil
}

// Chat answers a question. The model may use tools before it answers. Only the question and the answer are remembered.
func (s *Service) Chat(ctx context.Context, userID uuid.UUID, text string) (string, error) {
	chosen, err := s.withKey(ctx, userID)
	switch {
	case err != nil:
		return "", err
	case !chosen.Enabled:
		return "", problem.Conflict("AI_DISABLED", "AI Assistant is disabled")
	case chosen.NeedsKey && !chosen.HasKey:
		return "", problem.Conflict("AI_API_KEY_REQUIRED", "An AI provider API key is required")
	}
	if err := checkAddress(ctx, *chosen.URL); err != nil {
		return "", err
	}
	instructions := chosen.SystemMessage
	if blank(instructions) {
		usual, err := s.SystemMessage(ctx)
		if err != nil {
			return "", err
		}
		instructions = &usual
	}
	values, err := s.settings.Get(ctx)
	if err != nil {
		return "", err
	}
	key := ""
	if chosen.HasKey {
		key = *chosen.APIKey
	}
	c := conversation{Service: s, userID: userID, model: s.models.at(*chosen.URL, key, chosen.NeedsKey), values: values,
		request: chatRequest{Model: chosen.Model, Tools: chatTools, ReasoningEffort: chosen.ReasoningEffort}}
	question := say("user", text)
	c.request.Messages = slices.Concat([]message{say("system", *instructions)}, s.memory.of(userID), []message{question})
	answer, err := c.answer(ctx)
	if err == nil {
		s.memory.add(userID, values.Int("ai.chat-memory.max-messages"), question, say("assistant", answer))
	}
	return answer, err
}

type conversation struct {
	*Service
	userID  uuid.UUID
	model   model
	values  settings.Values
	request chatRequest
}

func (c *conversation) answer(ctx context.Context) (string, error) {
	for round := range mostRounds {
		response, err := c.model.chat(ctx, c.request)
		if err != nil {
			return "", err
		}
		c.log("AI model answered", "round", round+1, "messages", len(c.request.Messages), "promptTokens", response.Usage.Prompt, "completionTokens", response.Usage.Completion)
		if len(response.Choices) == 0 {
			return "", problem.BadGateway("AI_CONNECTION_FAILED", "AI provider returned an empty response")
		}
		said, reason := response.Choices[0].Message, response.Choices[0].FinishReason
		switch {
		case len(said.ToolCalls) > 0: // some servers give "stop" as the reason
			said.Role = "assistant"
			c.request.Messages = append(c.request.Messages, said)
			for _, use := range said.ToolCalls {
				result, err := c.use(ctx, use)
				if err != nil {
					return "", err
				}
				c.request.Messages = append(c.request.Messages, message{Role: "tool", Content: &result, ToolCallID: use.ID})
			}
		case reason == "length":
			return "Response too long. Please ask a more specific question.", nil
		case !blank(said.Content):
			return *said.Content, nil
		default:
			slog.Warn("the AI model answers with nothing", "reason", reason)
			return "", problem.BadGateway("AI_CONNECTION_FAILED", "AI provider returned an empty response")
		}
	}
	return "Query too complex. Please break it into smaller questions.", nil
}

// use returns what a tool says, or what is wrong. It fails only when nobody waits for the answer any more.
func (c *conversation) use(ctx context.Context, use toolCall) (string, error) {
	result, err := c.call(ctx, c.userID, use.Function.Name, []byte(strings.TrimSpace(use.Function.Arguments)))
	if f, ok := errors.AsType[*failure](err); ok {
		details := map[string]any{}
		for name, value := range f.details {
			details[name] = value
		}
		details["code"], details["message"] = f.code, f.message
		result, err = json.Marshal(map[string]any{"error": details})
	}
	if err != nil {
		return "", err
	}
	c.log("AI model used a tool", "tool", use.Function.Name, "bytes", len(result))
	text, left := cut(string(result), max(c.values.Int("ai.tool-result.max-length"), 1))
	if left > 0 {
		text += fmt.Sprintf("\n\n[TRUNCATED - Result too large. %d characters omitted. Consider using more specific date ranges or filters.]", left)
	}
	return text, nil
}

// log never has what was asked or answered.
func (c *conversation) log(text string, values ...any) {
	if c.values.Bool("ai.logging.enabled") {
		slog.Info(text, append(values, "user", c.userID)...)
	}
}

// memory has the last messages of each user, until the backend ends.
type memory struct {
	mu       sync.Mutex
	messages map[uuid.UUID][]message
}

func (m *memory) of(userID uuid.UUID) []message {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.messages[userID])
}

func (m *memory) add(userID uuid.UUID, most int, added ...message) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.messages == nil {
		m.messages = map[uuid.UUID][]message{}
	}
	all := append(m.messages[userID], added...)
	m.messages[userID] = slices.Clone(all[max(0, len(all)-max(most, 0)):])
}

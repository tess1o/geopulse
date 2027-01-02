package assistant

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("AI Assistant")
	api.User("GET /integrations/ai", "AIResource_getAISettings", h.show)
	api.User("PUT /integrations/ai", "AIResource_saveAISettings", h.save)
	api.User("POST /integrations/ai/connection-tests", "AIResource_testConnection", h.test, web.Internal)
	api.User("GET /ai/system-messages/default", "AIChatResource_getDefaultSystemMessage", h.usualMessage, web.Internal)
	api.User("GET /ai/system-messages/builtin", "AIChatResource_getBuiltinSystemMessage", h.builtinMessage, web.Internal)
	api.User("POST /ai/chat-completions", "AIChatResource_chat", h.chat)
	r.UserAt("POST /mcp", h.mcp, web.ScopeRead)
}

// Get AI assistant settings
//
// Returns the signed-in user's AI settings: whether the assistant is enabled, the OpenAI-compatible API URL, model, custom system message, and whether
// an API key is saved. The API key itself is not returned.
func (h handler) show(r *http.Request, userID uuid.UUID, _ web.None) (*Settings, error) {
	return h.Settings(r.Context(), userID)
}

// Save AI assistant settings
//
// Saves the signed-in user's AI settings. Any OpenAI-compatible API works, including self-hosted servers such as Ollama; set `apiKeyRequired` to `false`
// for servers without authentication.
//
//openapi:answer AI settings saved
func (h handler) save(r *http.Request, userID uuid.UUID, wanted Settings) (web.None, error) {
	return web.None{}, h.Save(r.Context(), userID, wanted)
}

//openapi:schema TestConnectionRequest
type testRequest struct {
	URL      string `json:"openaiApiUrl"`
	APIKey   string `json:"openaiApiKey"`
	NeedsKey bool   `json:"isApiKeyNeeded"`
}

func (q *testRequest) Validate(c *problem.Check) {
	c.NotBlank("openaiApiUrl", q.URL, "must not be blank")
}

// Test an AI provider
//
// Checks an OpenAI-compatible API URL and key and returns the names of the models it offers, without saving anything.
func (h handler) test(r *http.Request, userID uuid.UUID, q testRequest) ([]string, error) {
	return h.Models(r.Context(), userID, q.URL, q.APIKey, q.NeedsKey)
}

//openapi:schema DefaultSystemMessageResponse
type messageResponse struct {
	Message string `json:"message"`
}

// Get the default system message
//
// Returns the system message used when the user has no custom one: the administrator's server-wide default, or the built-in message when none is set.
func (h handler) usualMessage(r *http.Request, _ uuid.UUID, _ web.None) (messageResponse, error) {
	text, err := h.SystemMessage(r.Context())
	return messageResponse{text}, err
}

// Get the built-in system message
//
// Returns the system message that ships with GeoPulse, for example to restore it after editing.
func (h handler) builtinMessage(_ *http.Request, _ uuid.UUID, _ web.None) (messageResponse, error) {
	return messageResponse{systemMessage}, nil
}

//openapi:schema ChatRequest
type questionRequest struct {
	Message string `json:"message" example:"How many kilometers did I walk last week?"`
}

func (q *questionRequest) Validate(c *problem.Check) {
	c.NotBlank("message", q.Message, "must not be blank")
}

type chatInput struct{ Body questionRequest }

func (q *chatInput) Read(p *web.Parameters) {
	p.BodyWith(&q.Body, func(w http.ResponseWriter, r *http.Request) error {
		if err := web.ReadJSON(w, r, &q.Body); err != nil {
			return err
		}
		web.WithoutDeadlines(w)
		return nil
	})
}

//openapi:schema ChatResponse
type chatAnswer struct {
	Response string `json:"response"`
}

// Ask the AI assistant
//
// Sends a question to the AI assistant and returns its answer. The assistant uses the signed-in user's AI settings and can look up their timeline data,
// and data of friends who share it, to answer. The AI assistant must be enabled.
func (h handler) chat(r *http.Request, userID uuid.UUID, q chatInput) (chatAnswer, error) {
	// Chat may take minutes on a small machine or when the model uses several tools.
	answer, err := h.Chat(web.WithoutTimeout(r), userID, q.Body.Message)
	return chatAnswer{answer}, err
}

// mcp takes only JSON, which other sites cannot send in the name of a user who is signed in with a browser.
func (h handler) mcp(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	const mostBody = 1 << 20
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/json" {
		return &problem.Error{Status: http.StatusUnsupportedMediaType, Code: "UNSUPPORTED_MEDIA_TYPE", Detail: "The content-type header value must be application/json"}
	}
	text, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mostBody))
	if _, tooLong := errors.AsType[*http.MaxBytesError](err); tooLong {
		return &problem.Error{Status: http.StatusRequestEntityTooLarge, Code: "BAD_REQUEST", Detail: "The message is too long"}
	}
	if err != nil {
		return err
	}
	answer, err := h.Message(r.Context(), userID, text)
	if err != nil {
		return err
	}
	if answer == nil {
		w.WriteHeader(http.StatusAccepted)
		return nil
	}
	return web.WriteJSON(w, answer)
}

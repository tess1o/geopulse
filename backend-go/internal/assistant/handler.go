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
	h := handler{service}
	r.User("GET /integrations/ai", h.show)
	r.User("PUT /integrations/ai", h.save)
	r.User("POST /integrations/ai/connection-tests", h.test)
	r.User("GET /ai/system-messages/default", h.usualMessage)
	r.User("GET /ai/system-messages/builtin", h.builtinMessage)
	r.User("POST /ai/chat-completions", h.chat)
	r.UserAt("POST /mcp", h.mcp, web.ScopeRead)
}

func (h handler) show(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	found, err := h.Settings(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, found)
}

func (h handler) save(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var wanted Settings
	if err := web.ReadJSON(w, r, &wanted); err != nil {
		return err
	}
	if err := h.Save(r.Context(), userID, wanted); err != nil {
		return err
	}
	return web.NoContent(w)
}

type testRequest struct {
	URL      string `json:"openaiApiUrl"`
	APIKey   string `json:"openaiApiKey"`
	NeedsKey bool   `json:"isApiKeyNeeded"`
}

func (q *testRequest) Validate(c *problem.Check) {
	c.NotBlank("openaiApiUrl", q.URL, "must not be blank")
}

func (h handler) test(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q testRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	models, err := h.Models(r.Context(), userID, q.URL, q.APIKey, q.NeedsKey)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, models)
}

type messageResponse struct {
	Message string `json:"message"`
}

func (h handler) usualMessage(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	text, err := h.SystemMessage(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, messageResponse{text})
}

func (h handler) builtinMessage(w http.ResponseWriter, _ *http.Request, _ uuid.UUID) error {
	return web.WriteJSON(w, messageResponse{systemMessage})
}

type questionRequest struct {
	Message string `json:"message"`
}

func (q *questionRequest) Validate(c *problem.Check) {
	c.NotBlank("message", q.Message, "must not be blank")
}

// chat may take minutes: a model on a small machine is slow, and may use several tools.
func (h handler) chat(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q questionRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	web.WithoutDeadlines(w)
	answer, err := h.Chat(web.WithoutTimeout(r), userID, q.Message)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		Response string `json:"response"`
	}{answer})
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

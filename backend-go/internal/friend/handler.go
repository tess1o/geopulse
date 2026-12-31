package friend

import (
	"context"
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /friends", list(h.Friends))
	r.User("GET /friends/permissions", list(store{h.db}.changedPermissions))
	r.User("GET /friends/trails", h.trails)
	r.User("GET /friends/candidates", h.candidates)
	r.User("DELETE /friends/{id}", h.remove)
	r.User("GET /friends/{id}/location", h.location)
	r.User("GET /friends/{id}/permissions", h.permissions)
	r.User("PUT /friends/{id}/permissions", h.shareTimeline)
	r.User("PUT /friends/{id}/permissions/live", h.shareLocation)

	r.User("GET /friend-invitations/received", list(store{h.db}.received))
	r.User("GET /friend-invitations/sent", list(store{h.db}.sent))
	r.User("POST /friend-invitations", h.invite)
	r.User("POST /friend-invitations/{id}/accept", h.answer(accepted))
	r.User("POST /friend-invitations/{id}/reject", h.answer(rejected))
	r.User("DELETE /friend-invitations/{id}", h.answer(cancelled))
}

func list[T any](find func(context.Context, uuid.UUID) ([]T, error)) web.UserHandler {
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		found, err := find(r.Context(), userID)
		if err != nil {
			return err
		}
		return web.WriteJSON(w, found)
	}
}

func friendID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return id, problem.BadRequest("INVALID_FRIEND_ID", "Friend ID must be a UUID")
	}
	return id, nil
}

func (h handler) remove(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	friend, err := friendID(r)
	if err != nil {
		return err
	}
	if err := h.Remove(r.Context(), userID, friend); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) location(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	friend, err := friendID(r)
	if err != nil {
		return err
	}
	point, err := h.Location(r.Context(), userID, friend)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, point)
}

type trail struct {
	FriendID uuid.UUID `json:"friendId"`
	Points   []Point   `json:"points"`
}

func (h handler) trails(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	const most = 24 * 60
	minutes := 60
	if wanted, err := web.Integer(r, "minutes"); err != nil {
		return err
	} else if wanted != nil {
		if *wanted < 1 || *wanted > most {
			return problem.BadRequest("INVALID_FRIEND_TRAIL_RANGE", "minutes must be between 1 and 1440").With(map[string]any{"min": 1, "max": most})
		}
		minutes = int(*wanted)
	}
	points, err := store{h.db}.trails(r.Context(), userID, minutes)
	if err != nil {
		return err
	}
	trails := []trail{}
	for i, p := range points {
		if i == 0 || p.UserID != points[i-1].UserID {
			trails = append(trails, trail{FriendID: p.UserID})
		}
		last := &trails[len(trails)-1]
		last.Points = append(last.Points, p)
	}
	return web.WriteJSON(w, trails)
}

func (h handler) candidates(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	text := r.URL.Query().Get("q")
	if text == "" {
		return problem.BadRequest("VALIDATION_FAILED", "Enter a part of the name or the address")
	}
	found, err := store{h.db}.candidates(r.Context(), userID, text)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, found)
}

func (h handler) permissions(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	friend, err := friendID(r)
	if err != nil {
		return err
	}
	p, err := h.Permissions(r.Context(), userID, friend)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, p)
}

func (h handler) shareTimeline(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body timelineRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return h.share(w, r, userID, body.ShareTimeline, nil)
}

func (h handler) shareLocation(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body locationRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return h.share(w, r, userID, nil, body.ShareLiveLocation)
}

func (h handler) share(w http.ResponseWriter, r *http.Request, userID uuid.UUID, timeline, location *bool) error {
	friend, err := friendID(r)
	if err != nil {
		return err
	}
	p, err := h.Share(r.Context(), userID, friend, timeline, location)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, p)
}

func (h handler) invite(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body inviteRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	invitation, err := h.Invite(r.Context(), userID, body.ReceiverEmail)
	if err != nil {
		return err
	}
	return web.WriteCreated(w, invitation)
}

func (h handler) answer(status string) web.UserHandler {
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		id, err := web.PathID(r, "id")
		if err != nil {
			return err
		}
		invitation, err := h.Answer(r.Context(), userID, id, status)
		if err != nil {
			return err
		}
		return web.WriteJSON(w, invitation)
	}
}

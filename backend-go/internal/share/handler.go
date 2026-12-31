package share

import (
	"context"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/note"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /share-links", h.list)
	r.User("POST /share-links", h.create)
	r.User("PUT /share-links/{id}", h.update)
	r.User("DELETE /share-links/{id}", h.delete)

	r.Public("GET /public/share-links/{id}", h.visit)
	r.Public("POST /public/share-links/{id}/access-tokens", h.unlock)
	r.Public("GET /public/share-links/{id}/location", withToken(h.Location))
	r.Public("GET /public/share-links/{id}/current-location", withToken(h.CurrentLocation))
	r.Public("GET /public/share-links/{id}/timeline", withPart(h.Timeline))
	r.Public("GET /public/share-links/{id}/path", withPart(h.Path))
	r.Public("GET /public/share-links/{id}/notes", withPart(h.countedNotes))
	r.Public("GET /public/share-links/{id}/photos", h.photos)
	r.Public("GET /public/share-links/{id}/photos/{photo}/thumbnail", h.photo(immich.Thumbnail))
	r.Public("GET /public/share-links/{id}/photos/{photo}/preview", h.photo(immich.Preview))
	r.Public("GET /public/share-links/{id}/photos/{photo}/download", h.photo(immich.Original))
}

func (h handler) list(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	links, err := store{h.db}.all(r.Context(), userID)
	if err != nil {
		return err
	}
	out, now := ownLinks{Links: []ownLink{}, MaxLinks: h.cfg.MaxLinks}, time.Now()
	if h.cfg.BaseURL != "" {
		out.BaseURL = &h.cfg.BaseURL
	}
	for i := range links {
		l := ownLink{links[i].common(now), links[i].AlbumID}
		if l.IsActive {
			out.Active++
		}
		out.Links = append(out.Links, l)
	}
	return web.WriteJSON(w, out)
}

func (h handler) create(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body createRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	if !body.typeExists() {
		return errInvalid
	}
	l := &Link{Type: live, ShowCurrentLocation: true, RenderMode: "RASTER"}
	body.apply(l)
	if err := h.Create(r.Context(), userID, l, body.Password); err != nil {
		return err
	}
	return web.WriteCreated(w, createdLink{l.ID, l.Name, utc(l.ExpiresAt), l.Password != nil, l.ShowHistory, l.HistoryHours, utc(l.CreatedAt), true})
}

func (h handler) update(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var body updateRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	if !body.typeExists() {
		return errInvalid
	}
	l, err := h.Update(r.Context(), userID, id, body.Password, body.apply)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, ownLink{l.common(time.Now()), l.AlbumID})
}

func (h handler) delete(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Delete(r.Context(), userID, id); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) visit(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	l, appearance, err := h.Visit(r.Context(), id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, visitedLink{l.common(time.Now()), l.SharedBy, appearance})
}

func (h handler) unlock(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var body struct {
		Password *string `json:"password"`
	}
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	token, lasts, err := h.Unlock(r.Context(), id, body.Password)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, accessToken{token, int64(lasts / time.Second)})
}

// access reads which link is meant and the token for it.
func access(r *http.Request) (id uuid.UUID, token string, err error) {
	if id, err = web.PathUUID(r, "id"); err != nil {
		return id, "", err
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return id, "", problem.Unauthorized("SHARED_LINK_TOKEN_REQUIRED", "Authorization token required")
	}
	return id, token, nil
}

func withToken[T any](answer func(context.Context, uuid.UUID, string) (T, error)) web.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, token, err := access(r)
		if err != nil {
			return err
		}
		v, err := answer(r.Context(), id, token)
		if err != nil {
			return err
		}
		return web.WriteJSON(w, v)
	}
}

func withPart[T any](answer func(context.Context, uuid.UUID, string, Part) (T, error)) web.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		var p Part
		for _, end := range []struct {
			name, field string
			value       **time.Time
		}{{"from", "startTime", &p.From}, {"to", "endTime", &p.To}} {
			if r.URL.Query().Get(end.name) == "" {
				continue
			}
			var t time.Time
			if web.Instant(r, end.name, &t) != nil {
				return problem.BadRequest("INVALID_SHARED_TIME_RANGE", "Invalid "+end.field+" format. Expected ISO-8601").With(map[string]any{"field": end.field})
			}
			*end.value = &t
		}
		if p.From != nil && p.To != nil && p.From.After(*p.To) {
			return problem.BadRequest("INVALID_SHARED_TIME_RANGE", "startTime must be before endTime")
		}
		return withToken(func(ctx context.Context, id uuid.UUID, token string) (T, error) { return answer(ctx, id, token, p) })(w, r)
	}
}

func (h handler) countedNotes(ctx context.Context, id uuid.UUID, token string, p Part) (note.Found, error) {
	notes, err := h.Notes(ctx, id, token, p)
	return note.Counted(notes), err
}

func (h handler) photos(w http.ResponseWriter, r *http.Request) error {
	var limit int
	if err := web.Int(r, "limit", &limit); err != nil {
		return err
	}
	return withPart(func(ctx context.Context, id uuid.UUID, token string, p Part) (any, error) {
		photos, err := h.Photos(ctx, id, token, p)
		return photos.Limited(limit), err
	})(w, r)
}

func (h handler) photo(v immich.Variant) web.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, token, err := access(r)
		if err != nil {
			return err
		}
		photoID := r.PathValue("photo")
		file, err := h.Photo(web.WithoutTimeout(r), id, token, photoID, v)
		if err != nil {
			return err
		}
		return immich.WritePhoto(w, photoID, v, file)
	}
}

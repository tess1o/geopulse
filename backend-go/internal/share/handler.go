package share

import (
	"cmp"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/gps"
	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/note"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/timeline"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	api := r.API("Share Links")
	viewer := r.API("Shared Link Viewer")
	api.User("GET /share-links", "SharedLinkResource_getSharedLinks", h.list)
	api.User("POST /share-links", "SharedLinkResource_createShareLink", h.create, web.Created)
	api.User("PUT /share-links/{id}", "SharedLinkResource_updateShareLink", h.update)
	api.User("DELETE /share-links/{id}", "SharedLinkResource_deleteShareLink", h.delete)
	viewer.Public("GET /public/share-links/{linkId}", "PublicSharedLinkResource_getSharedLocationInfo", h.visit)
	viewer.Public("POST /public/share-links/{linkId}/access-tokens", "PublicSharedLinkResource_verifyPassword", h.unlock)
	viewer.Public("GET /public/share-links/{linkId}/location", "PublicSharedLinkResource_getSharedLocation", h.location, web.Accepts(web.ShareLinkToken))
	viewer.Public("GET /public/share-links/{linkId}/current-location", "PublicSharedLinkResource_getSharedCurrentLocation", h.currentLocation, web.Accepts(web.ShareLinkToken))
	viewer.Public("GET /public/share-links/{linkId}/timeline", "PublicSharedLinkResource_getSharedTimeline", h.timeline, web.Accepts(web.ShareLinkToken))
	viewer.Public("GET /public/share-links/{linkId}/path", "PublicSharedLinkResource_getSharedPath", h.path, web.Accepts(web.ShareLinkToken))
	viewer.Public("GET /public/share-links/{linkId}/notes", "PublicSharedLinkResource_getSharedNotes", h.notes, web.Accepts(web.ShareLinkToken))
	viewer.Public("GET /public/share-links/{linkId}/photos", "PublicSharedLinkResource_getSharedPhotos", h.photos, web.Accepts(web.ShareLinkToken))
	viewer.Public("GET /public/share-links/{linkId}/photos/{photoId}/thumbnail", "PublicSharedLinkResource_getSharedPhotoThumbnail", h.thumbnail, web.Accepts(web.ShareLinkToken), web.Sends("image/jpeg"))
	viewer.Public("GET /public/share-links/{linkId}/photos/{photoId}/preview", "PublicSharedLinkResource_getSharedPhotoPreview", h.preview, web.Accepts(web.ShareLinkToken), web.Sends("image/jpeg"))
	viewer.Public("GET /public/share-links/{linkId}/photos/{photoId}/download", "PublicSharedLinkResource_downloadSharedPhoto", h.download, web.Accepts(web.ShareLinkToken), web.Sends("image/jpeg"))
}

// List share links
//
// Returns the share links of the signed-in user with their type, settings, expiration, and view count, plus the per-user link limit.
func (h handler) list(r *http.Request, userID uuid.UUID, _ web.None) (ownLinks, error) {
	links, err := store{h.db}.all(r.Context(), userID)
	if err != nil {
		return ownLinks{}, err
	}
	out, now := ownLinks{Links: []ownLink{}, MaxLinks: h.cfg.MaxLinks}, time.Now()
	if h.cfg.BaseURL != "" {
		out.BaseURL = &h.cfg.BaseURL
	}
	for i := range links {
		l := links[i].owned(now)
		if l.IsActive {
			out.Active++
		}
		out.Links = append(out.Links, l)
	}
	return out, nil
}

// Create a share link
//
// Creates a public link. `shareType` is `LIVE_LOCATION` (your current location, optionally with the last `historyHours` of movement) or `TIMELINE` (the
// timeline between `startDate` and `endDate`, optionally with notes and Immich photos). Links can expire and can require a password. The number of links
// per user is limited.
//
//openapi:answer Share link created
func (h handler) create(r *http.Request, userID uuid.UUID, body createRequest) (createdLink, error) {
	if !body.typeExists() {
		return createdLink{}, errInvalid
	}
	l := &Link{Type: live, ShowCurrentLocation: true, RenderMode: "RASTER"}
	body.apply(l)
	if err := h.Create(r.Context(), userID, l, body.Password); err != nil {
		return createdLink{}, err
	}
	return createdLink{l.ID, l.Name, utc(l.ExpiresAt), l.Password != nil, l.ShowHistory, l.HistoryHours, utc(l.CreatedAt), true}, nil
}

// Update a share link
//
// Changes the name, expiration, password, or display options of a share link.
func (h handler) update(r *http.Request, userID uuid.UUID, body linkUpdate) (ownLink, error) {
	if !body.Body.typeExists() {
		return ownLink{}, errInvalid
	}
	l, err := h.Update(r.Context(), userID, body.ID, body.Body.Password, body.Body.apply)
	if err != nil {
		return ownLink{}, err
	}
	return l.owned(time.Now()), nil
}

// Delete a share link
//
// Deletes a share link. The link stops working immediately.
func (h handler) delete(r *http.Request, userID uuid.UUID, q ownLinkID) (web.None, error) {
	if err := h.Delete(r.Context(), userID, q.ID); err != nil {
		return web.None{}, err
	}
	return web.None{}, nil
}

// Get share link info
//
// Returns what a share link shows: its type, name, owner, shared period, display options, and whether a password is required. Does not need an access
// token.
func (h handler) visit(r *http.Request, q linkID) (visitedLink, error) {
	l, mapAppearance, err := h.Visit(r.Context(), q.ID)
	if err != nil {
		return visitedLink{}, err
	}
	now := time.Now()
	details := l.details(now)
	return visitedLink{details, l.SharedBy, l.content(), l.display(now), mapAppearance, details.IsActive}, nil
}

// Get an access token
//
// Returns a short-lived access token for a share link, to send as `Authorization: Bearer <token>` on the other viewer endpoints. For password-protected
// links, send the password; otherwise the password can be empty.
func (h handler) unlock(r *http.Request, body unlockInput) (accessToken, error) {
	token, lasts, err := h.Unlock(r.Context(), body.ID, body.Body.Password)
	if err != nil {
		return accessToken{}, err
	}
	return accessToken{token, int64(lasts / time.Second)}, nil
}

type ownLinkID struct{ ID uuid.UUID }

func (q *ownLinkID) Read(p *web.Parameters) { p.Path("id", &q.ID, "Share link ID.") }

type linkID struct{ ID uuid.UUID }

func (q *linkID) Read(p *web.Parameters) {
	p.Path("linkId", &q.ID, "Share link ID from the shared URL.")
}

type linkUpdate struct {
	ownLinkID
	Body updateRequest
}

func (q *linkUpdate) Read(p *web.Parameters) {
	q.ownLinkID.Read(p)
	p.Body(&q.Body)
}

//openapi:schema VerifyPasswordRequest
type verifyPassword struct {
	Password *string `json:"password" example:"share-password"`
}

type unlockInput struct {
	linkID
	Body verifyPassword
}

func (q *unlockInput) Read(p *web.Parameters) {
	q.linkID.Read(p)
	p.Body(&q.Body)
}

func accessTokenFrom(r *http.Request) (string, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return "", problem.Unauthorized("SHARED_LINK_TOKEN_REQUIRED", "Authorization token required")
	}
	return token, nil
}

// Get the shared live location
//
// Returns the current location of the link owner and, if the link includes history, their recent movement. Live-location links only. Requires the access
// token from `POST /api/v1/public/share-links/{linkId}/access-tokens`.
func (h handler) location(r *http.Request, q linkID) (*Locations, error) {
	token, err := accessTokenFrom(r)
	if err != nil {
		return nil, err
	}
	return h.Location(r.Context(), q.ID, token)
}

// Get the owner's current location
//
// Returns the owner's latest location, when the timeline link is set to show the current location. Timeline links only. Requires the access token from
// `POST /api/v1/public/share-links/{linkId}/access-tokens`.
func (h handler) currentLocation(r *http.Request, q linkID) (*Current, error) {
	token, err := accessTokenFrom(r)
	if err != nil {
		return nil, err
	}
	return h.CurrentLocation(r.Context(), q.ID, token)
}

type partQuery struct {
	linkID
	From, To string
	part     Part
}

func (q *partQuery) Read(p *web.Parameters) {
	p.QueryWith("from", &q.From, func(text string) error {
		return readShareTime(text, "startTime", &q.part.From)
	}, "Start of the range, as an ISO-8601 instant. Defaults to the start of the shared period; the result is always limited to the shared period.")
	p.QueryWith("to", &q.To, func(text string) error {
		if err := readShareTime(text, "endTime", &q.part.To); err != nil {
			return err
		}
		if q.part.From != nil && q.part.From.After(*q.part.To) {
			return problem.BadRequest("INVALID_SHARED_TIME_RANGE", "startTime must be before endTime")
		}
		return nil
	}, "End of the range, as an ISO-8601 instant. Defaults to the end of the shared period.")
	q.linkID.Read(p)
}

func readShareTime(text, field string, out **time.Time) error {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return problem.BadRequest("INVALID_SHARED_TIME_RANGE", "Invalid "+field+" format. Expected ISO-8601").With(map[string]any{"field": field})
	}
	*out = &t
	return nil
}

// Get the shared timeline
//
// Returns the stays, trips, and data gaps of the shared period. Timeline links only. Requires the access token from `POST
// /api/v1/public/share-links/{linkId}/access-tokens`.
func (h handler) timeline(r *http.Request, q partQuery) (*timeline.Timeline, error) {
	token, err := accessTokenFrom(r)
	if err != nil {
		return nil, err
	}
	return h.Timeline(r.Context(), q.ID, token, q.part)
}

// Get the shared GPS path
//
// Returns the owner's GPS path in the shared period for drawing on a map. Timeline links only. Requires the access token from `POST
// /api/v1/public/share-links/{linkId}/access-tokens`.
func (h handler) path(r *http.Request, q partQuery) (*gps.Path, error) {
	token, err := accessTokenFrom(r)
	if err != nil {
		return nil, err
	}
	return h.Path(r.Context(), q.ID, token, q.part)
}

// Get shared notes
//
// Returns the owner's notes in the shared period, when the link includes notes. Timeline links only. Requires the access token from `POST
// /api/v1/public/share-links/{linkId}/access-tokens`.
func (h handler) notes(r *http.Request, q partQuery) (note.Found, error) {
	token, err := accessTokenFrom(r)
	if err != nil {
		return note.Found{}, err
	}
	notes, err := h.Notes(r.Context(), q.ID, token, q.part)
	return note.Counted(notes), err
}

type photosQuery struct {
	partQuery
	Limit *int
}

func (q *photosQuery) Read(p *web.Parameters) {
	p.Query("limit", &q.Limit, "Maximum number of photos.")
	q.partQuery.Read(p)
}

// List shared photos
//
// Returns the owner's Immich photos taken in the shared period (or from the selected album), when the link includes photos. Timeline links only.
// Requires the access token from `POST /api/v1/public/share-links/{linkId}/access-tokens`.
func (h handler) photos(r *http.Request, q photosQuery) (immich.Found, error) {
	token, err := accessTokenFrom(r)
	if err != nil {
		return immich.Found{}, err
	}
	photos, err := h.Photos(r.Context(), q.ID, token, q.part)
	return photos.Limited(*cmp.Or(q.Limit, new(0))), err
}

type sharedPhotoID struct {
	linkID
	Photo string
}

func (q *sharedPhotoID) Read(p *web.Parameters) {
	q.linkID.Read(p)
	p.Path("photoId", &q.Photo, "Immich photo ID, as returned by the photos endpoint.")
}

// Get a shared photo thumbnail
//
// Returns a small JPEG thumbnail of a shared photo. Timeline links only. Requires the access token from `POST
// /api/v1/public/share-links/{linkId}/access-tokens`.
//
//openapi:answer Shared Immich photo thumbnail
func (h handler) thumbnail(r *http.Request, q sharedPhotoID) (web.Raw, error) {
	return h.photo(r, q, immich.Thumbnail)
}

// Get a shared photo preview
//
// Returns a larger JPEG preview of a shared photo. Timeline links only. Requires the access token from `POST
// /api/v1/public/share-links/{linkId}/access-tokens`.
//
//openapi:answer Shared Immich photo preview
func (h handler) preview(r *http.Request, q sharedPhotoID) (web.Raw, error) {
	return h.photo(r, q, immich.Preview)
}

// Download a shared photo
//
// Downloads the original file of a shared photo. Timeline links only. Requires the access token from `POST
// /api/v1/public/share-links/{linkId}/access-tokens`.
//
//openapi:answer Original shared Immich photo
func (h handler) download(r *http.Request, q sharedPhotoID) (web.Raw, error) {
	return h.photo(r, q, immich.Original)
}

func (h handler) photo(r *http.Request, q sharedPhotoID, v immich.Variant) (web.Raw, error) {
	token, err := accessTokenFrom(r)
	if err != nil {
		return nil, err
	}
	file, err := h.Photo(web.WithoutTimeout(r), q.ID, token, q.Photo, v)
	if err != nil {
		return nil, err
	}
	return func(w http.ResponseWriter) error { return immich.WritePhoto(w, q.Photo, v, file) }, nil
}

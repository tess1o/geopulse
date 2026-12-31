// Package share shows a location or a part of a timeline to anybody who has the link, and the password if there is one.
package share

import (
	"context"
	"io"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/gps"
	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/note"
	"github.com/tess1o/geopulse/backend-go/internal/password"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/tiles"
	"github.com/tess1o/geopulse/backend-go/internal/timeline"
)

var (
	errNotFound   = problem.NotFound("SHARED_LINK_NOT_FOUND", "Link not found")
	errExpired    = problem.NotFound("SHARED_LINK_NOT_FOUND", "Link not found or expired")
	errDenied     = problem.Forbidden("SHARED_LINK_ACCESS_DENIED", "Access denied")
	errNoLocation = problem.NotFound("SHARED_LOCATION_NOT_FOUND", "Current location not available")
	errInvalid    = problem.BadRequest("INVALID_SHARE_LINK", "Invalid share link")
	errRange      = problem.BadRequest("INVALID_SHARED_TIME_RANGE", "Invalid shared time range")
)

type Timelines interface {
	Between(ctx context.Context, userID uuid.UUID, from, to time.Time, owner, withZones bool) (*timeline.Timeline, error)
}

type Paths interface {
	WholePath(ctx context.Context, userID uuid.UUID, from, to time.Time) (*gps.Path, error)
}

type Notes interface {
	Search(ctx context.Context, userID uuid.UUID, q note.Query) ([]note.Note, error)
}

// Displays knows how a user sees the map.
type Displays interface {
	MapAppearance(ctx context.Context, userID uuid.UUID) (map[string]any, error)
}

type Service struct {
	db        *pg.Pool
	cfg       config.Sharing
	tokens    tokens
	timelines Timelines
	paths     Paths
	notes     Notes
	displays  Displays
	photos    *immich.Service
}

func NewService(db *pg.Pool, cfg config.Sharing, cipher *secret.Cipher, timelines Timelines, paths Paths, notes Notes, displays Displays, photos *immich.Service) *Service {
	return &Service{db, cfg, tokens{cipher}, timelines, paths, notes, displays, photos}
}

// check completes what a user has entered.
func (l *Link) check() error {
	for _, address := range []struct {
		text  *string
		valid func(string) bool
	}{{l.TileURL, tiles.IsRaster}, {l.StyleURL, tiles.IsStyle}} {
		if address.text == nil {
			continue
		}
		if *address.text = strings.TrimSpace(*address.text); *address.text != "" && !address.valid(*address.text) {
			return errInvalid
		}
	}
	if l.Type != timelineShare {
		l.Start, l.End = nil, nil // from when it was one, or given by mistake
		return nil
	}
	if l.Start == nil || l.End == nil {
		return errInvalid
	}
	start, end, err := wholeDay(*l.Start, *l.End)
	if err != nil {
		return errInvalid
	}
	l.Start, l.End = &start, &end
	return nil
}

// wholeDay lets a period with the same start and end last for a day.
func wholeDay(start, end time.Time) (time.Time, time.Time, error) {
	if end.Before(start) {
		return start, end, errRange
	}
	if end.Equal(start) {
		end = end.Add(24*time.Hour - time.Millisecond)
	}
	return start, end, nil
}

func (s *Service) Create(ctx context.Context, userID uuid.UUID, l *Link, text *string) error {
	if err := l.check(); err != nil {
		return err
	}
	if err := protect(ctx, l, text); err != nil {
		return err
	}
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		db := store{tx}
		if err := db.lockOwner(ctx, userID); err != nil { // else two requests at once exceed the limit
			return err
		}
		active, err := db.countActive(ctx, userID, l.Type)
		if err != nil {
			return err
		}
		if active >= s.cfg.MaxLinks {
			return &problem.Error{Status: 429, Code: "SHARED_LINK_LIMIT_EXCEEDED", Detail: "Shared link limit exceeded"}
		}
		return db.insert(ctx, userID, l)
	})
}

// protect sets the password of a link, or removes it when text is nil.
func protect(ctx context.Context, l *Link, text *string) (err error) {
	l.Password = nil
	if text != nil {
		hash, err := password.Hash(ctx, *text)
		if err != nil {
			return err
		}
		l.Password = &hash
	}
	return nil
}

// Update calls change for a link of the user. A nil text removes the password.
func (s *Service) Update(ctx context.Context, userID, id uuid.UUID, text *string, change func(*Link)) (*Link, error) {
	l, err := store{s.db}.owned(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, errNotFound
	}
	change(l)
	if err := l.check(); err != nil {
		return nil, err
	}
	if err := protect(ctx, l, text); err != nil {
		return nil, err
	}
	if ok, err := (store{s.db}).update(ctx, l); err != nil {
		return nil, err
	} else if !ok {
		return nil, errNotFound
	}
	return l, nil
}

func (s *Service) Delete(ctx context.Context, userID, id uuid.UUID) error {
	ok, err := store{s.db}.delete(ctx, userID, id)
	if err == nil && !ok {
		return errNotFound
	}
	return err
}

// Visit is somebody opening the link. The count is the one before.
func (s *Service) Visit(ctx context.Context, id uuid.UUID) (*Link, map[string]any, error) {
	l, err := s.active(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if err := (store{s.db}).countView(ctx, id); err != nil {
		return nil, nil, err
	}
	appearance, err := s.displays.MapAppearance(ctx, l.UserID)
	return l, appearance, err
}

func (s *Service) active(ctx context.Context, id uuid.UUID) (*Link, error) {
	l, err := store{s.db}.active(ctx, id)
	if err == nil && l == nil {
		err = errExpired
	}
	return l, err
}

// Unlock returns a token for what the link shows.
func (s *Service) Unlock(ctx context.Context, id uuid.UUID, text *string) (token string, lasts time.Duration, err error) {
	l, err := s.active(ctx, id)
	if err != nil {
		return "", 0, err
	}
	if l.Password != nil {
		ok := false
		if text != nil {
			if ok, err = password.Matches(ctx, *text, *l.Password); err != nil {
				return "", 0, err
			}
		}
		if !ok {
			return "", 0, problem.Forbidden("SHARED_LINK_PASSWORD_INVALID", "Invalid password")
		}
	}
	lasts = s.cfg.LiveToken
	if l.Type == timelineShare {
		lasts = s.cfg.TimelineToken
	}
	token, err = s.tokens.create(id, time.Now().Add(lasts))
	return token, lasts, err
}

// open returns a link to somebody with a token for it.
func (s *Service) open(ctx context.Context, id uuid.UUID, token string) (*Link, error) {
	if ok, err := s.tokens.valid(token, id, time.Now()); err != nil {
		return nil, err
	} else if !ok {
		return nil, errDenied
	}
	return s.active(ctx, id)
}

// Location is for links to a live location: the latest point, and those of the last hours if the user wants that.
func (s *Service) Location(ctx context.Context, id uuid.UUID, token string) (*Locations, error) {
	l, err := s.open(ctx, id, token)
	if err != nil {
		return nil, err
	}
	if l.Type != live {
		return nil, problem.Forbidden("SHARED_LINK_ACCESS_DENIED", "This endpoint is only for live location shares")
	}
	db, out := store{s.db}, &Locations{History: []Position{}}
	if out.Current, err = db.latest(ctx, l.UserID); err != nil {
		return nil, err
	}
	if l.ShowHistory {
		now := time.Now()
		out.History, err = db.between(ctx, l.UserID, now.Add(-time.Duration(l.HistoryHours)*time.Hour), now)
	} else if out.Current != nil && out.Current.Accuracy == nil {
		out.Current.Accuracy = new(0.0)
	}
	return out, err
}

// CurrentLocation is for links to a timeline, while its period lasts.
func (s *Service) CurrentLocation(ctx context.Context, id uuid.UUID, token string) (*Current, error) {
	l, err := s.openTimeline(ctx, id, token, errInvalid)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if !l.ShowCurrentLocation || now.Before(l.from) || now.After(l.to) {
		return nil, errNoLocation
	}
	current, err := store{s.db}.latest(ctx, l.UserID)
	if err == nil && current == nil {
		err = errNoLocation
	}
	return current, err
}

// shared is a link to a timeline with the period it shows.
type shared struct {
	*Link
	from, to time.Time
}

// openTimeline fails with other for links to a live location.
func (s *Service) openTimeline(ctx context.Context, id uuid.UUID, token string, other error) (*shared, error) {
	l, err := s.open(ctx, id, token)
	if err != nil {
		return nil, err
	}
	if l.Type != timelineShare || l.Start == nil || l.End == nil {
		return nil, other
	}
	from, to, err := wholeDay(*l.Start, *l.End)
	if err != nil {
		return nil, other
	}
	return &shared{l, from, to}, nil
}

// Part is what somebody asks for of a shared period: all of it, or less.
type Part struct{ From, To *time.Time }

func (s *Service) openPart(ctx context.Context, id uuid.UUID, token string, p Part) (*shared, error) {
	l, err := s.openTimeline(ctx, id, token, errRange)
	if err != nil {
		return nil, err
	}
	from, to := l.from, l.to
	if p.From != nil {
		from = *p.From
	}
	if p.To != nil {
		to = *p.To
	}
	if from, to, err = wholeDay(from, to); err != nil {
		return nil, err
	}
	if from.Before(l.from) || to.After(l.to) {
		return nil, errRange
	}
	return &shared{l.Link, from, to}, nil
}

func (s *Service) Timeline(ctx context.Context, id uuid.UUID, token string, p Part) (*timeline.Timeline, error) {
	l, err := s.openPart(ctx, id, token, p)
	if err != nil {
		return nil, err
	}
	return s.timelines.Between(ctx, l.UserID, l.from, l.to, false, false)
}

func (s *Service) Path(ctx context.Context, id uuid.UUID, token string, p Part) (*gps.Path, error) {
	l, err := s.openPart(ctx, id, token, p)
	if err != nil {
		return nil, err
	}
	return s.paths.WholePath(ctx, l.UserID, l.from, l.to)
}

// Notes returns none when the user does not want to share them.
func (s *Service) Notes(ctx context.Context, id uuid.UUID, token string, p Part) ([]note.Note, error) {
	l, err := s.openTimeline(ctx, id, token, errRange)
	if err != nil {
		return nil, err
	}
	if !l.ShowNotes {
		return []note.Note{}, nil
	}
	if l, err = s.openPart(ctx, id, token, p); err != nil {
		return nil, err
	}
	return s.notes.Search(ctx, l.UserID, note.Query{From: l.from, To: l.to})
}

// Photos returns none when the user does not want to share them. A link may be for one album.
func (s *Service) Photos(ctx context.Context, id uuid.UUID, token string, p Part) (immich.Photos, error) {
	none := immich.Photos{List: []immich.Photo{}}
	l, err := s.openTimeline(ctx, id, token, errRange)
	if err != nil || !l.ShowPhotos {
		return none, err
	}
	if l, err = s.openPart(ctx, id, token, p); err != nil {
		return none, err
	}
	found, err := s.photos.Search(ctx, l.UserID, immich.Query{From: l.from, To: l.to, AlbumID: l.AlbumID})
	if err != nil {
		return none, err
	}
	shared := immich.Photos{List: make([]immich.Photo, len(found.List))} // the others are remembered with their own addresses
	for i, photo := range found.List {
		shared.List[i] = photo.At("/api/v1/public/share-links/" + id.String() + "/photos/")
	}
	return shared, nil
}

// Photo returns the file of a photo that is part of a link.
func (s *Service) Photo(ctx context.Context, id uuid.UUID, token, photoID string, v immich.Variant) (io.ReadCloser, error) {
	l, err := s.openTimeline(ctx, id, token, errDenied)
	if err != nil {
		return nil, err
	}
	if !l.ShowPhotos {
		return nil, errDenied
	}
	if l, err = s.openPart(ctx, id, token, Part{}); err != nil {
		return nil, err
	}
	found, err := s.photos.Search(ctx, l.UserID, immich.Query{From: l.from, To: l.to, AlbumID: l.AlbumID})
	if err != nil || !slices.ContainsFunc(found.List, func(p immich.Photo) bool { return p.ID == photoID }) {
		return nil, problem.NotFound("IMMICH_PHOTO_NOT_FOUND", "Immich photo could not be retrieved").With(map[string]any{"photoId": photoID})
	}
	return s.photos.Open(ctx, l.UserID, photoID, v)
}

// Package friend connects users of this server: they invite each other and choose what they share.
package friend

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

type Users interface {
	// IDOf returns nil when nobody has this address.
	IDOf(ctx context.Context, email string) (*uuid.UUID, error)
}

type Places interface {
	// PlaceName returns the name a place has for a user.
	PlaceName(ctx context.Context, userID uuid.UUID, lat, lon float64, at time.Time) (string, error)
}

type Service struct {
	db     *pg.Pool
	users  Users
	places Places
}

func NewService(db *pg.Pool, users Users, places Places) *Service { return &Service{db, users, places} }

//openapi:schema FriendInfoDTO
type Friend struct {
	UserID                        uuid.UUID  `json:"userId"`
	FriendID                      uuid.UUID  `json:"friendId"`
	Avatar                        string     `json:"avatar"`
	LastLongitude                 *float64   `json:"lastLongitude"` // like all of the live location nil when it is not shared
	LastLatitude                  *float64   `json:"lastLatitude"`
	FullName                      string     `json:"fullName"`
	Email                         string     `json:"email"`
	LastSeen                      *time.Time `json:"lastSeen" openapi:"as=string"`
	LastBattery                   *float64   `json:"lastBattery"`
	LastAccuracy                  *float64   `json:"lastAccuracy"`
	LastLocation                  string     `json:"lastLocation" db:"-"`
	LatestActivityType            *string    `json:"latestActivityType"` // STAY or TRIP
	LatestActivityDurationSeconds int64      `json:"latestActivityDurationSeconds" openapi:"format=int32"`
	FriendSharesLiveLocation      bool       `json:"friendSharesLiveLocation"`
	FriendSharesTimeline          bool       `json:"friendSharesTimeline"`
}

func (s *Service) Friends(ctx context.Context, userID uuid.UUID) ([]Friend, error) {
	friends, err := store{s.db}.friends(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range friends {
		f := &friends[i]
		if f.LastLocation = "N/A"; f.LastLatitude == nil {
			continue
		}
		if f.LastLocation, err = s.places.PlaceName(ctx, userID, *f.LastLatitude, *f.LastLongitude, *f.LastSeen); err != nil {
			return nil, err
		}
	}
	return friends, nil
}

func errNotFriends(friendID uuid.UUID) error {
	return problem.NotFound("FRIEND_RELATIONSHIP_NOT_FOUND", "You are not friends").With(map[string]any{"friendId": friendID})
}

// Remove ends a friendship for both, together with what they have shared.
func (s *Service) Remove(ctx context.Context, userID, friendID uuid.UUID) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if found, err := (store{tx}).disconnect(ctx, userID, friendID); err != nil {
			return err
		} else if !found {
			return errNotFriends(friendID)
		}
		return store{tx}.deletePermissions(ctx, userID, friendID)
	})
}

// Location returns the latest point of a friend.
func (s *Service) Location(ctx context.Context, userID, friendID uuid.UUID) (*Point, error) {
	with := map[string]any{"friendId": friendID}
	if shared, err := (store{s.db}).sharesLocation(ctx, friendID, userID); err != nil {
		return nil, err
	} else if !shared {
		return nil, problem.Forbidden("FRIEND_LOCATION_ACCESS_DENIED", "This user does not share their location with you").With(with)
	}
	p, err := store{s.db}.latestPoint(ctx, friendID)
	if err == nil && p == nil {
		err = problem.NotFound("FRIEND_LOCATION_NOT_FOUND", "Friend location not found").With(with)
	}
	return p, err
}

//openapi:schema UserFriendPermissionDTO
type Permissions struct {
	UserID            uuid.UUID `json:"userId"`
	FriendID          uuid.UUID `json:"friendId"`
	ShareTimeline     bool      `json:"shareTimeline"`
	ShareLiveLocation bool      `json:"shareLiveLocation"`
}

func (s *Service) Permissions(ctx context.Context, userID, friendID uuid.UUID) (*Permissions, error) {
	p, err := store{s.db}.permissions(ctx, userID, friendID)
	if err == nil && p == nil {
		err = errNotFriends(friendID)
	}
	return p, err
}

// Share changes what a friend can see. Nil stays as it is.
func (s *Service) Share(ctx context.Context, userID, friendID uuid.UUID, timeline, location *bool) (*Permissions, error) {
	if _, err := s.Permissions(ctx, userID, friendID); err != nil {
		return nil, err
	}
	if err := (store{s.db}).share(ctx, userID, friendID, timeline, location); err != nil {
		return nil, err
	}
	return s.Permissions(ctx, userID, friendID)
}

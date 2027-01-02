package friend

import (
	"net/http"
	"strconv"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Friends")
	api.User("GET /friends", "FriendResource_getFriends", h.friends)
	api.User("GET /friends/permissions", "FriendResource_getAllFriendPermissions", h.allPermissions)
	api.User("GET /friends/trails", "FriendResource_getFriendsLocationTrails", h.trails)
	api.User("GET /friends/candidates", "FriendResource_searchUsersToInvite", h.candidates)
	api.User("DELETE /friends/{friendId}", "FriendResource_removeFriend", h.remove)
	api.User("GET /friends/{friendId}/location", "FriendResource_getFriendLocation", h.location)
	api.User("GET /friends/{friendId}/permissions", "FriendResource_getFriendPermissions", h.permissions)
	api.User("PUT /friends/{friendId}/permissions", "FriendResource_updateFriendPermissions", h.shareTimeline)
	api.User("PUT /friends/{friendId}/permissions/live", "FriendResource_updateLiveLocationPermission", h.shareLocation)

	api.User("GET /friend-invitations/received", "FriendInvitationResource_getReceivedInvitations", h.received)
	api.User("GET /friend-invitations/sent", "FriendInvitationResource_getSentInvitations", h.sent)
	api.User("POST /friend-invitations", "FriendInvitationResource_sendInvitation", h.invite, web.Created)
	api.User("POST /friend-invitations/{invitationId}/accept", "FriendInvitationResource_acceptInvitation", h.accept)
	api.User("POST /friend-invitations/{invitationId}/reject", "FriendInvitationResource_rejectInvitation", h.reject)
	api.User("DELETE /friend-invitations/{invitationId}", "FriendInvitationResource_cancelInvitation", h.cancel)
}

// List friends
//
// Returns the friends of the signed-in user, with their last known location when they share their live location, and which permissions each side has
// granted.
func (h handler) friends(r *http.Request, userID uuid.UUID, _ web.None) ([]Friend, error) {
	return h.Friends(r.Context(), userID)
}

// List what you share with friends
//
// Returns your timeline and live-location sharing settings for every friend.
func (h handler) allPermissions(r *http.Request, userID uuid.UUID, _ web.None) ([]Permissions, error) {
	return store{h.db}.changedPermissions(r.Context(), userID)
}

type friendPath struct{ ID string }

func (q *friendPath) Read(p *web.Parameters) { p.Path("friendId", &q.ID, "User ID of the friend.") }

func (q friendPath) uuid() (uuid.UUID, error) {
	id, err := uuid.Parse(q.ID)
	if err != nil {
		return id, problem.BadRequest("INVALID_FRIEND_ID", "Friend ID must be a UUID")
	}
	return id, nil
}

// Remove a friend
//
// Ends the friendship for both users. Shared permissions are removed.
//
//openapi:answer Friend removed
func (h handler) remove(r *http.Request, userID uuid.UUID, q friendPath) (web.None, error) {
	friend, err := q.uuid()
	if err != nil {
		return web.None{}, err
	}
	return web.None{}, h.Remove(r.Context(), userID, friend)
}

// Get a friend's location
//
// Returns the latest GPS point of a friend. Requires the friend to share their live location with you.
func (h handler) location(r *http.Request, userID uuid.UUID, q friendPath) (*Point, error) {
	friend, err := q.uuid()
	if err != nil {
		return nil, err
	}
	return h.Location(r.Context(), userID, friend)
}

//openapi:schema FriendLocationTrailDTO
type trail struct {
	FriendID uuid.UUID `json:"friendId"`
	Points   []Point   `json:"points"`
}

type trailQuery struct{ Minutes int }

func (q *trailQuery) Read(p *web.Parameters) {
	q.Minutes = 60
	p.QueryWith("minutes", &q.Minutes, q.readMinutes, "Length of the trail in minutes, from 1 to 1440. Defaults to 60.")
}

func (q *trailQuery) readMinutes(text string) error {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return problem.NotFound("NOT_FOUND", "Invalid value for minutes")
	}
	const most = 24 * 60
	if n < 1 || n > most {
		return problem.BadRequest("INVALID_FRIEND_TRAIL_RANGE", "minutes must be between 1 and 1440").With(map[string]any{"min": 1, "max": most})
	}
	q.Minutes = int(n)
	return nil
}

// Get friends' recent trails
//
// Returns the recent GPS points of every friend who shares their live location with you, for drawing their movement on a map.
func (h handler) trails(r *http.Request, userID uuid.UUID, q trailQuery) ([]trail, error) {
	points, err := store{h.db}.trails(r.Context(), userID, q.Minutes)
	if err != nil {
		return nil, err
	}
	trails := []trail{}
	for i, p := range points {
		if i == 0 || p.UserID != points[i-1].UserID {
			trails = append(trails, trail{FriendID: p.UserID})
		}
		last := &trails[len(trails)-1]
		last.Points = append(last.Points, p)
	}
	return trails, nil
}

type candidateQuery struct{ Text string }

func (q *candidateQuery) Read(p *web.Parameters) {
	p.Query("q", &q.Text, "Part of an email address or full name.", "alex")
	p.Required("q")
}

// Find users to invite
//
// Searches users on this server by email or full name, excluding yourself, existing friends, and users with a pending invitation. Returns at most 20
// users.
func (h handler) candidates(r *http.Request, userID uuid.UUID, q candidateQuery) ([]Candidate, error) {
	if q.Text == "" {
		return nil, problem.BadRequest("VALIDATION_FAILED", "Enter a part of the name or the address")
	}
	return store{h.db}.candidates(r.Context(), userID, q.Text)
}

// Get what you share with a friend
//
// Returns whether you share your timeline and your live location with a friend.
func (h handler) permissions(r *http.Request, userID uuid.UUID, q friendPath) (*Permissions, error) {
	friend, err := q.uuid()
	if err != nil {
		return nil, err
	}
	return h.Permissions(r.Context(), userID, friend)
}

type shareTimelineInput struct {
	friendPath
	Body timelineRequest
}

func (q *shareTimelineInput) Read(p *web.Parameters) {
	q.friendPath.Read(p)
	p.Body(&q.Body)
}

// Share your timeline with a friend
//
// Turns sharing of your full timeline with a friend on or off.
func (h handler) shareTimeline(r *http.Request, userID uuid.UUID, q shareTimelineInput) (*Permissions, error) {
	return h.share(r, userID, q.friendPath, q.Body.ShareTimeline, nil)
}

type shareLocationInput struct {
	friendPath
	Body locationRequest
}

func (q *shareLocationInput) Read(p *web.Parameters) {
	q.friendPath.Read(p)
	p.Body(&q.Body)
}

// Share your live location with a friend
//
// Turns sharing of your current location with a friend on or off.
func (h handler) shareLocation(r *http.Request, userID uuid.UUID, q shareLocationInput) (*Permissions, error) {
	return h.share(r, userID, q.friendPath, nil, q.Body.ShareLiveLocation)
}

func (h handler) share(r *http.Request, userID uuid.UUID, q friendPath, timeline, location *bool) (*Permissions, error) {
	friend, err := q.uuid()
	if err != nil {
		return nil, err
	}
	return h.Share(r.Context(), userID, friend, timeline, location)
}

// List received invitations
//
// Returns pending friend invitations sent to the signed-in user.
func (h handler) received(r *http.Request, userID uuid.UUID, _ web.None) ([]Invitation, error) {
	return store{h.db}.received(r.Context(), userID)
}

// List sent invitations
//
// Returns friend invitations the signed-in user has sent.
func (h handler) sent(r *http.Request, userID uuid.UUID, _ web.None) ([]Invitation, error) {
	return store{h.db}.sent(r.Context(), userID)
}

// Send a friend invitation
//
// Invites another user of this GeoPulse server, identified by email, to become friends.
//
//openapi:answer Friend invitation created
func (h handler) invite(r *http.Request, userID uuid.UUID, body inviteRequest) (*Invitation, error) {
	return h.Invite(r.Context(), userID, body.ReceiverEmail)
}

type invitationPath struct{ ID int64 }

func (q *invitationPath) Read(p *web.Parameters) {
	p.Path("invitationId", &q.ID, "Friend invitation ID.")
}

// Accept a friend invitation
//
// Accepts an invitation sent to you, and you and the sender become friends. Choose what you share with the permission endpoints.
func (h handler) accept(r *http.Request, userID uuid.UUID, q invitationPath) (*Invitation, error) {
	return h.Answer(r.Context(), userID, q.ID, accepted)
}

// Reject a friend invitation
//
// Declines an invitation sent to you.
func (h handler) reject(r *http.Request, userID uuid.UUID, q invitationPath) (*Invitation, error) {
	return h.Answer(r.Context(), userID, q.ID, rejected)
}

// Cancel a friend invitation
//
// Withdraws a pending invitation you sent.
func (h handler) cancel(r *http.Request, userID uuid.UUID, q invitationPath) (*Invitation, error) {
	return h.Answer(r.Context(), userID, q.ID, cancelled)
}

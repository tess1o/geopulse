package friend

import "github.com/tess1o/geopulse/backend-go/internal/problem"

//openapi:schema SendFriendInvitationDTO
type inviteRequest struct {
	ReceiverEmail string `json:"receiverEmail" example:"friend@example.com"`
}

func (q *inviteRequest) Validate(c *problem.Check) {
	c.NotBlank("receiverEmail", q.ReceiverEmail, "Receiver email cannot be empty")
	c.Email("receiverEmail", q.ReceiverEmail, "Invalid email format")
}

//openapi:schema UpdateTimelinePermissionRequest
type timelineRequest struct {
	ShareTimeline *bool `json:"shareTimeline" example:"true"`
}

func (q *timelineRequest) Validate(c *problem.Check) {
	c.Given("shareTimeline", q.ShareTimeline != nil, "must not be null")
}

//openapi:schema UpdateLiveLocationPermissionRequest
type locationRequest struct {
	ShareLiveLocation *bool `json:"shareLiveLocation" example:"true"`
}

func (q *locationRequest) Validate(c *problem.Check) {
	c.Given("shareLiveLocation", q.ShareLiveLocation != nil, "must not be null")
}

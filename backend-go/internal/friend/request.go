package friend

import "github.com/tess1o/geopulse/backend-go/internal/problem"

type inviteRequest struct {
	ReceiverEmail string `json:"receiverEmail"`
}

func (q *inviteRequest) Validate(c *problem.Check) {
	c.NotBlank("receiverEmail", q.ReceiverEmail, "Receiver email cannot be empty")
	c.Email("receiverEmail", q.ReceiverEmail, "Invalid email format")
}

type timelineRequest struct {
	ShareTimeline *bool `json:"shareTimeline"`
}

func (q *timelineRequest) Validate(c *problem.Check) {
	c.Given("shareTimeline", q.ShareTimeline != nil, "must not be null")
}

type locationRequest struct {
	ShareLiveLocation *bool `json:"shareLiveLocation"`
}

func (q *locationRequest) Validate(c *problem.Check) {
	c.Given("shareLiveLocation", q.ShareLiveLocation != nil, "must not be null")
}

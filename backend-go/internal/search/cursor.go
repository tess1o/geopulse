package search

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"uuid"
)

// cursor is where a page of a search goes on. The period stays the one of the first page, also after midnight.
type cursor struct {
	Before    date      `json:"beforeDay"`
	From      date      `json:"fromDate"`
	To        date      `json:"toDate"`
	Timezone  string    `json:"timezone"`
	QueryHash string    `json:"queryHash"`
	UserID    uuid.UUID `json:"userId"`
}

const maxCursor = 1024

var errCursor = invalid("cursor", "Invalid cursor")

func (c cursor) at(before *date) (string, error) {
	if before == nil {
		return "", nil
	}
	c.Before = *before
	text, err := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(text), err
}

func hash(q *Query) (string, error) {
	text, err := json.Marshal(q)
	sum := sha256.Sum256(text)
	return base64.RawURLEncoding.EncodeToString(sum[:]), err
}

// parseCursor checks that a cursor is for the same user, query and time zone as now.
func parseCursor(text string, now cursor) (*cursor, error) {
	if len(text) > maxCursor {
		return nil, errCursor
	}
	data, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil {
		return nil, errCursor
	}
	var c cursor
	if json.Unmarshal(data, &c) != nil {
		return nil, errCursor
	}
	switch {
	case c.From == (date{}) || c.To == (date{}) || c.Before == (date{}) || c.To.before(c.From) || !c.From.before(c.Before) || c.To.plus(1).before(c.Before):
		return nil, invalid("cursor", "Invalid cursor range")
	case c.UserID != now.UserID || c.Timezone != now.Timezone || c.QueryHash != now.QueryHash:
		return nil, invalid("cursor", "cursor does not match this query or timezone")
	}
	return &c, nil
}

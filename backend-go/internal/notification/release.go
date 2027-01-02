package notification

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"slices"
	"strings"
	"uuid"
)

// whatsNew lists the highlights of every release. It is a copy of the Java backend's file.
//
//go:embed whats_new.json
var whatsNew []byte

//openapi:schema WhatsNewItem
type Release struct {
	Version    string   `json:"version"`
	Title      string   `json:"title"`
	Highlights []string `json:"highlights"`
	ReleaseURL string   `json:"releaseUrl"`
}

//openapi:schema ReleaseAnnouncementResponse
type Announcement struct {
	Show         bool          `json:"show"`
	Notification *Notification `json:"notification"`
	Release      *Release      `json:"release"`
}

// AnnounceRelease tells a user once what is new in the running version, unless they have turned that off.
func (s *Service) AnnounceRelease(ctx context.Context, userID uuid.UUID) (*Announcement, error) {
	var releases []Release
	if err := json.Unmarshal(whatsNew, &releases); err != nil {
		return nil, err
	}
	i := slices.IndexFunc(releases, func(r Release) bool { return r.Version == s.version })
	if i < 0 {
		return &Announcement{}, nil
	}
	release := &releases[i]
	p, err := s.Preferences(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !p.WhatsNewEnabled {
		return &Announcement{}, nil
	}
	n, err := s.Publish(ctx, Message{UserID: userID, Source: "PRODUCT", Type: "PRODUCT_RELEASE_AVAILABLE", Title: release.Title,
		Text: strings.Join(release.Highlights, " • "), DedupeKey: "product-release:" + userID.String() + ":" + s.version,
		Metadata: map[string]any{"releaseVersion": release.Version, "highlights": release.Highlights, "releaseUrl": release.ReleaseURL, "targetRoute": "/app/notifications"}})
	if err != nil {
		return nil, err
	}
	return &Announcement{Show: !n.Seen, Notification: n, Release: release}, nil
}

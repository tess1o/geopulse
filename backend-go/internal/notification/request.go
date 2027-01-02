package notification

import (
	"net/http"
	"slices"
	"strconv"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//openapi:schema NotificationSource
type source string

const (
	sourceGeofence     source = "GEOFENCE"
	sourceTimeline     source = "TIMELINE"
	sourceImport       source = "IMPORT"
	sourceExport       source = "EXPORT"
	sourceFriendInvite source = "FRIEND_INVITE"
	sourceWeather      source = "WEATHER"
	sourceGpsHealth    source = "GPS_HEALTH"
	sourceBackupHealth source = "BACKUP_HEALTH"
	sourceProduct      source = "PRODUCT"
	sourceRewind       source = "REWIND"
	sourceMemories     source = "MEMORIES"
)

var sources = []source{
	sourceGeofence, sourceTimeline, sourceImport,
	sourceExport, sourceFriendInvite, sourceWeather,
	sourceGpsHealth, sourceBackupHealth, sourceProduct,
	sourceRewind, sourceMemories,
}

//openapi:schema NotificationType
type notificationType string

const (
	notificationTypeGeofenceEnter                notificationType = "GEOFENCE_ENTER"
	notificationTypeGeofenceLeave                notificationType = "GEOFENCE_LEAVE"
	notificationTypeTimelineRegenerationRequired notificationType = "TIMELINE_REGENERATION_REQUIRED"
	notificationTypeImportCompleted              notificationType = "IMPORT_COMPLETED"
	notificationTypeImportFailed                 notificationType = "IMPORT_FAILED"
	notificationTypeExportCompleted              notificationType = "EXPORT_COMPLETED"
	notificationTypeExportFailed                 notificationType = "EXPORT_FAILED"
	notificationTypeFriendInviteReceived         notificationType = "FRIEND_INVITE_RECEIVED"
	notificationTypeFriendInviteAccepted         notificationType = "FRIEND_INVITE_ACCEPTED"
	notificationTypeWeatherQuotaReached          notificationType = "WEATHER_QUOTA_REACHED"
	notificationTypeWeatherQuotaRestored         notificationType = "WEATHER_QUOTA_RESTORED"
	notificationTypeGpsHealthIncidentOpened      notificationType = "GPS_HEALTH_INCIDENT_OPENED"
	notificationTypeGpsHealthIncidentResolved    notificationType = "GPS_HEALTH_INCIDENT_RESOLVED"
	notificationTypeBackupHealthIncidentOpened   notificationType = "BACKUP_HEALTH_INCIDENT_OPENED"
	notificationTypeBackupHealthIncidentResolved notificationType = "BACKUP_HEALTH_INCIDENT_RESOLVED"
	notificationTypeProductReleaseAvailable      notificationType = "PRODUCT_RELEASE_AVAILABLE"
	notificationTypeRewindReady                  notificationType = "REWIND_READY"
	notificationTypeMemoriesReady                notificationType = "MEMORIES_READY"
)

var types = []notificationType{
	notificationTypeGeofenceEnter, notificationTypeGeofenceLeave, notificationTypeTimelineRegenerationRequired,
	notificationTypeImportCompleted, notificationTypeImportFailed, notificationTypeExportCompleted,
	notificationTypeExportFailed, notificationTypeFriendInviteReceived, notificationTypeFriendInviteAccepted,
	notificationTypeWeatherQuotaReached, notificationTypeWeatherQuotaRestored, notificationTypeGpsHealthIncidentOpened,
	notificationTypeGpsHealthIncidentResolved, notificationTypeBackupHealthIncidentOpened, notificationTypeBackupHealthIncidentResolved,
	notificationTypeProductReleaseAvailable, notificationTypeRewindReady, notificationTypeMemoriesReady,
}

type listQuery struct {
	web.Page
	filter
}

func (q *listQuery) Read(p *web.Parameters) {
	q.Size = 25
	p.QueryWith("page", &q.Number, readNumber(&q.Number), "Page number, starting at 0.")
	p.QueryWith("size", &q.Size, readNumber(&q.Size), "Page size, from 1 to 100. Defaults to 25.")
	p.QueryWith("source", &q.source, readChoice(&q.source, sources), "Only notifications from this source, such as `GEOFENCE`, `IMPORT`, `EXPORT`, `FRIEND_INVITE`, or `GPS_HEALTH`.")
	p.QueryWith("type", &q.kind, readChoice(&q.kind, types), "Only notifications of this type, such as `GEOFENCE_ENTER` or `IMPORT_COMPLETED`.")
	p.Query("seen", &q.seen, "`true` for seen notifications only, `false` for unseen only.")
}

func (q *listQuery) Validate(c *problem.Check) { q.Page.Check(c, 100) }

func invalidParameter() error {
	return problem.NotFound("NOT_FOUND", "A parameter has an invalid value")
}

func readNumber(value *int) func(string) error {
	return func(text string) error {
		n, err := strconv.ParseInt(text, 10, 32)
		if err != nil {
			return invalidParameter()
		}
		*value = int(n)
		return nil
	}
}

func readChoice[T ~string](value **T, choices []T) func(string) error {
	return func(text string) error {
		if !slices.Contains(choices, T(text)) {
			return invalidParameter()
		}
		*value = new(T(text))
		return nil
	}
}

type preferencesInput struct{ Body preferencesRequest }

func (q *preferencesInput) Read(p *web.Parameters) {
	p.BodyWith(&q.Body, func(w http.ResponseWriter, r *http.Request) error {
		inbox := func() *channelRequest { return &channelRequest{InAppEnabled: true} }
		q.Body = preferencesRequest{GpsHealth: inbox(), Rewind: inbox(), Memories: inbox()}
		return web.ReadJSON(w, r, &q.Body)
	})
}

//openapi:schema UpdateNotificationPreferencesRequest
type preferencesRequest struct {
	GpsHealthEnabled  bool            `json:"gpsHealthEnabled" example:"true"`
	GpsSilenceMinutes int             `json:"gpsSilenceMinutes" example:"120"`
	GpsHealth         *channelRequest `json:"gpsHealth"`
	RewindEnabled     bool            `json:"rewindEnabled" example:"true"`
	Rewind            *channelRequest `json:"rewind"`
	MemoriesEnabled   bool            `json:"memoriesEnabled" example:"true"`
	Memories          *channelRequest `json:"memories"`
	WhatsNewEnabled   bool            `json:"whatsNewEnabled" example:"true"`
}

//openapi:schema Channel
type channelRequest struct {
	InAppEnabled     bool          `json:"inAppEnabled" example:"true"`
	AppriseEnabled   bool          `json:"appriseEnabled" example:"false"`
	RoutingMode      *apprise.Mode `json:"routingMode" example:"URLS"`
	Destination      *string       `json:"destination" example:"tgram://bottoken/ChatID"`
	AppriseConfigKey *string       `json:"appriseConfigKey" example:"geopulse"`
	AppriseTag       *string       `json:"appriseTag" example:"family"`
}

func (q *preferencesRequest) preferences() Preferences {
	return Preferences{q.GpsHealthEnabled, q.GpsSilenceMinutes, q.GpsHealth.channel(), q.RewindEnabled, q.Rewind.channel(), q.MemoriesEnabled, q.Memories.channel(),
		q.WhatsNewEnabled}
}

func (q *channelRequest) channel() Channel {
	if q == nil {
		return inApp()
	}
	c := Channel{q.InAppEnabled, q.AppriseEnabled, apprise.URLs, q.Destination, q.AppriseConfigKey, q.AppriseTag}
	if q.RoutingMode != nil {
		c.RoutingMode = *q.RoutingMode
	}
	return c
}

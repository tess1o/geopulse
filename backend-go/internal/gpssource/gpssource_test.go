package gpssource_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const path = "/gps/sources"

type source struct {
	ID, Type, ConnectionType                       string
	Username, Token, DeviceID                      *string
	HasPayloadEncryptionSecret, Active             bool
	FilterInaccurateData, EnableDuplicateDetection bool
	MaxAllowedAccuracy, MaxAllowedSpeed            *int
	DuplicateDetectionThresholdMinutes             *int
	IngestStatus                                   M
	APITokenID, APITokenName, APITokenSecret       *string
}

func add(u *testkit.User, body M) source { return testkit.JSON[source](u.Post(path, body).Want(201)) }

func list(u *testkit.User) []source { return testkit.JSON[[]source](u.Get(path).Want(200)) }

func find(t *testing.T, u *testkit.User, id string) source {
	t.Helper()
	all := list(u)
	i := slices.IndexFunc(all, func(s source) bool { return s.ID == id })
	if i < 0 {
		t.Fatalf("no source %s in %+v", id, all)
	}
	return all[i]
}

func ownTracks(username string) M {
	return M{"type": "OWNTRACKS", "connectionType": "HTTP", "username": username, "password": "secret"}
}

func TestSources(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	s := add(anna, M{"type": "OWNTRACKS", "username": "phone", "password": "secret", "filterInaccurateData": true, "maxAllowedAccuracy": 50, "payloadEncryptionSecret": "key"})
	if s.Type != "OWNTRACKS" || *s.Username != "phone" || !s.Active || s.ConnectionType != "HTTP" || !s.FilterInaccurateData || *s.MaxAllowedAccuracy != 50 || s.MaxAllowedSpeed != nil ||
		!s.HasPayloadEncryptionSecret || s.IngestStatus != nil {
		t.Errorf("got %+v", s)
	}
	if text := string(anna.Get(path).Body); strings.Contains(text, "secret\"") || strings.Contains(text, "$2a$") || strings.Contains(text, `"key"`) {
		t.Errorf("a secret is shown: %s", text)
	}
	stored := testkit.Value[string](b, `SELECT payload_encryption_secret_encrypted || password_hash FROM gps_source_config`)
	if strings.Contains(stored, "secret") || strings.HasPrefix(stored, "key") {
		t.Errorf("stored as text: %s", stored)
	}

	anna.Patch(path+"/"+s.ID+"/status", M{"status": false}).Want(204)
	if find(t, anna, s.ID).Active {
		t.Error("still active")
	}
	anna.Put(path+"/"+s.ID, M{"username": "tablet", "connectionType": "MQTT", "clearPayloadEncryptionSecret": true}).Want(204)
	if s = find(t, anna, s.ID); *s.Username != "tablet" || s.ConnectionType != "MQTT" || s.HasPayloadEncryptionSecret || s.FilterInaccurateData || s.Active {
		t.Errorf("after the change: %+v", s)
	}
	if hash := testkit.Value[string](b, `SELECT password_hash FROM gps_source_config`); hash == "" {
		t.Error("a change without a password removed it")
	}
	anna.Put(path+"/"+s.ID, M{"username": "tablet", "payloadEncryptionSecret": "new"}).Want(204)
	if !find(t, anna, s.ID).HasPayloadEncryptionSecret {
		t.Error("the key was not stored")
	}

	const unknown = "00000000-0000-0000-0000-000000000000"
	for user, id := range map[*testkit.User]string{ben: s.ID, anna: unknown} {
		user.Delete(path+"/"+id).WantProblem(404, "GPS_SOURCE_NOT_FOUND")
		user.Patch(path+"/"+id+"/status", M{"status": true}).WantProblem(404, "GPS_SOURCE_NOT_FOUND")
		user.Put(path+"/"+id, M{"username": "x"}).WantProblem(404, "GPS_SOURCE_NOT_FOUND")
	}
	if len(list(ben)) != 0 {
		t.Error("somebody else sees the source")
	}
	anna.Delete(path + "/" + s.ID).Want(204)
	if len(list(anna)) != 0 {
		t.Error("not deleted")
	}
}

func TestSourcesThatAreNotAllowed(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	for _, body := range []any{nil, M{"connectionType": "HTTP"}} {
		anna.Post(path, body).WantProblem(400, "VALIDATION_FAILED")
	}
	anna.Patch(path+"/00000000-0000-0000-0000-000000000000/status", nil).WantProblem(400, "VALIDATION_FAILED")
	anna.Post(path, M{"type": "PIGEON"}).WantProblem(400, "BAD_REQUEST")
	too := ownTracks("long")
	too["payloadEncryptionSecret"] = strings.Repeat("é", 17) // 34 bytes
	anna.Post(path, too).WantProblem(400, "INVALID_GPS_SOURCE")

	for _, kind := range []string{"OWNTRACKS", "GPSLOGGER", "COLOTA"} {
		add(anna, M{"type": kind, "username": "phone"})
		anna.Post(path, M{"type": kind, "username": "phone"}).WantProblem(400, "INVALID_GPS_SOURCE")
	}
	add(ben, ownTracks("phone"))
	for _, kind := range []string{"OVERLAND", "HOME_ASSISTANT"} {
		add(anna, M{"type": kind, "token": "t"})
		anna.Post(path, M{"type": kind, "token": "t"}).WantProblem(400, "INVALID_GPS_SOURCE")
	}
	if s := add(anna, M{"type": "OVERLAND", "token": "u", "payloadEncryptionSecret": "key"}); s.HasPayloadEncryptionSecret {
		t.Error("only OwnTracks encrypts")
	}
}

func TestTraccarSourcesDifferByDevice(t *testing.T) {
	t.Parallel()
	anna := testkit.Start(t).User("anna")
	traccar := func(device any) M { return M{"type": "TRACCAR", "token": "shared", "deviceId": device} }
	first := add(anna, traccar("  Phone-A  "))
	if *first.DeviceID != "phone-a" {
		t.Errorf("got %s", *first.DeviceID)
	}
	second := add(anna, traccar("phone-b"))
	if any := add(anna, traccar(" ")); any.DeviceID != nil {
		t.Errorf("got %s", *any.DeviceID)
	}
	for device, detail := range map[any]string{"PHONE-A": "device ID", nil: "wildcard"} {
		if p := anna.Post(path, traccar(device)).WantProblem(400, "INVALID_GPS_SOURCE"); !strings.Contains(p["detail"].(string), detail) {
			t.Errorf("got %v", p["detail"])
		}
	}
	anna.Put(path+"/"+first.ID, M{"deviceId": "Phone-B"}).WantProblem(400, "INVALID_GPS_SOURCE")
	anna.Put(path+"/"+first.ID, M{"deviceId": "  PHONE-A "}).Want(204)
	if s := find(t, anna, first.ID); *s.DeviceID != "phone-a" || *s.Token != "shared" {
		t.Errorf("got %+v", s)
	}
	anna.Delete(path + "/" + second.ID).Want(204)
	anna.Put(path+"/"+first.ID, M{"deviceId": "Phone-B", "token": "other"}).Want(204)
	if s := find(t, anna, first.ID); *s.DeviceID != "phone-b" || *s.Token != "other" {
		t.Errorf("got %+v", s)
	}
}

func TestDefaultsAndBroker(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_GPS_FILTER_INACCURATE_DATA_ENABLED": "true", "GEOPULSE_GPS_MAX_ALLOWED_SPEED": "99", "GEOPULSE_GPS_DUPLICATE_DETECTION_THRESHOLD_MINUTES": "7",
		"GEOPULSE_MQTT_BROKER_HOST": "mqtt.test.invalid", "GEOPULSE_MQTT_TLS_ENABLED": "true"})
	anna := b.User("anna")
	d := testkit.JSON[source](anna.Get(path + "/defaults").Want(200))
	if !d.FilterInaccurateData || *d.MaxAllowedAccuracy != 100 || *d.MaxAllowedSpeed != 99 || d.EnableDuplicateDetection || *d.DuplicateDetectionThresholdMinutes != 7 {
		t.Errorf("got %+v", d)
	}
	broker := testkit.JSON[M](anna.Get(path + "/owntracks/mqtt-config").Want(200))
	if broker["mqttEnabled"] != false || broker["brokerHost"] != "mqtt.test.invalid" || broker["brokerPort"] != 1883.0 || broker["tlsEnabled"] != true {
		t.Errorf("got %v", broker)
	}
}

type fields struct {
	SourceType string
	Customized bool
	Mapping    []struct {
		Key, Label, Type                           string
		Unit                                       *string
		Enabled, ShowInGpsData, ShowInCurrentPopup bool
		TrueValues                                 []string
	}
}

func TestFieldsOfTelemetry(t *testing.T) {
	t.Parallel()
	anna := testkit.Start(t).User("anna")
	get := func(kind string) fields { return testkit.JSON[fields](anna.Get(path + "/telemetry/" + kind).Want(200)) }
	usual := get("owntracks")
	if usual.SourceType != "OWNTRACKS" || usual.Customized || len(usual.Mapping) != 13 || usual.Mapping[0].Key != "ignition" || usual.Mapping[12].Enabled {
		t.Errorf("got %+v", usual)
	}
	if o := get("OVERLAND"); o.Customized || o.Mapping == nil || len(o.Mapping) != 0 {
		t.Errorf("got %+v", o)
	}
	saved := testkit.JSON[fields](anna.Put(path+"/telemetry/OWNTRACKS", []any{
		M{"key": "z", "label": " ", "type": "PERCENTAGE", "unit": " ", "order": 1},
		M{"key": " "}, nil,
		M{"key": "ignition", "label": "Engine", "type": "boolean", "showInGpsData": false, "order": 1, "trueValues": []string{" ON ", "on", ""}},
		M{"key": "a"},
	}).Want(200))
	var keys []string
	for _, f := range saved.Mapping {
		keys = append(keys, f.Key)
	}
	if !slices.Equal(keys, []string{"ignition", "z", "a"}) || !saved.Customized {
		t.Fatalf("got %+v", saved)
	}
	if f := saved.Mapping[0]; f.Label != "Engine" || f.ShowInGpsData || !f.Enabled || !f.ShowInCurrentPopup || !slices.Equal(f.TrueValues, []string{"on"}) {
		t.Errorf("got %+v", f)
	}
	if f := saved.Mapping[1]; f.Label != "z" || f.Type != "string" || f.Unit != nil {
		t.Errorf("got %+v", f)
	}
	if after := get("OWNTRACKS"); len(after.Mapping) != 3 || !after.Customized {
		t.Errorf("not stored: %+v", after)
	}
	anna.Delete(path + "/telemetry/OWNTRACKS").Want(204)
	if after := get("OWNTRACKS"); after.Customized || len(after.Mapping) != 13 {
		t.Errorf("after the reset: %+v", after)
	}
	anna.Put(path+"/telemetry/OWNTRACKS", nil).WantProblem(400, "VALIDATION_FAILED")
	anna.Get(path+"/telemetry/PIGEON").WantProblem(400, "INVALID_TELEMETRY_MAPPING")
	anna.Put(path+"/telemetry/PIGEON", []M{{"key": "a"}}).WantProblem(400, "INVALID_TELEMETRY_MAPPING")
	anna.Delete(path+"/telemetry/PIGEON").WantProblem(400, "INVALID_TELEMETRY_MAPPING")
}

func TestHomeAssistantWithAnAPIToken(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	made := add(anna, M{"type": "HOME_ASSISTANT", "newApiToken": M{}, "token": "ignored"})
	if made.Token != nil || made.APITokenSecret == nil || *made.APITokenName != "Home Assistant" {
		t.Fatalf("got %+v", made)
	}
	if s := find(t, anna, made.ID); s.APITokenSecret != nil || *s.APITokenID != *made.APITokenID {
		t.Errorf("the secret is shown again: %+v", s)
	}
	program := b.Bearer(*made.APITokenSecret)
	if s := testkit.JSON[M](program.Get(path + "/current").Want(200)); s["id"] != made.ID || s["active"] != true || s["type"] != "HOME_ASSISTANT" {
		t.Errorf("got %v", s)
	}
	anna.Get(path+"/current").WantProblem(404, "GPS_SOURCE_NOT_FOUND")
	add(anna, M{"type": "OVERLAND", "token": "private"})
	if text := string(program.Get(path).Want(200).Body); strings.Contains(text, "private") {
		t.Errorf("a limited token learns the token of another source: %s", text)
	}
	program.Post(path, M{"type": "HOME_ASSISTANT", "newApiToken": M{}}).WantProblem(403, "API_TOKEN_SCOPE_REQUIRED")

	id := *made.APITokenID
	for _, body := range []M{{"type": "HOME_ASSISTANT", "apiTokenId": id}, {"type": "OVERLAND", "apiTokenId": id}, {"type": "HOME_ASSISTANT", "apiTokenId": id, "newApiToken": M{}},
		{"type": "HOME_ASSISTANT", "apiTokenId": "00000000-0000-0000-0000-000000000000"}, {"type": "HOME_ASSISTANT", "newApiToken": M{"expiresAt": "2020-01-01T00:00:00Z"}}} {
		anna.Post(path, body).WantProblem(400, "INVALID_GPS_SOURCE")
	}
	b.User("ben").Post(path, M{"type": "HOME_ASSISTANT", "apiTokenId": id}).WantProblem(400, "INVALID_GPS_SOURCE")
	anna.WithAPIToken("read,write").Delete(path+"/"+made.ID+"?revokeApiToken=true").WantProblem(403, "API_TOKEN_SCOPE_REQUIRED")

	anna.Delete(path + "/" + made.ID).Want(204)
	program.Get(path+"/current").WantProblem(404, "GPS_SOURCE_NOT_FOUND")
	again := add(anna, M{"type": "HOME_ASSISTANT", "apiTokenId": id})
	anna.Delete(path + "/" + again.ID + "?revokeApiToken=true").Want(204)
	program.Get(path + "/current").Want(401)
	anna.Post(path, M{"type": "HOME_ASSISTANT", "apiTokenId": id}).WantProblem(400, "INVALID_GPS_SOURCE")
}

// A source may be added without a username. It must not get in the way of others, and is not the same as another one without.
func TestSourcesWithoutAUsernameStandBesideOthers(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	for _, kind := range []string{"OWNTRACKS", "GPSLOGGER", "COLOTA"} {
		for _, username := range []any{nil, nil, "phone"} {
			add(anna, M{"type": kind, "username": username, "password": "secret"})
		}
		anna.Post(path, M{"type": kind, "username": "phone", "password": "secret"}).Want(400)
	}
}

package ingest_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestPointsOverMQTT(t *testing.T) {
	broker := testkit.StartBroker(t)
	f := start(t, broker.Env())
	f.source("OWNTRACKS", M{"connectionType": "MQTT", "username": "anna"})
	f.source("OWNTRACKS", M{"username": "ben"}) // sends over HTTP
	listen := func() (stop func()) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { f.Points.ListenToBroker(ctx); close(done) }()
		return func() { cancel(); <-done }
	}
	message := func(minute int) string {
		return fmt.Sprintf(`{"_type":"location","lat":50.4501,"lon":30.5234,"tst":%d,"acc":5}`, 1780000000+60*minute)
	}
	stop := listen()
	broker.Publish("owntracks/anna/phone", message(1)) // the connection may still be coming up, so this one may be lost
	minute := 1
	f.Eventually("a message arrives", func() bool {
		if len(f.points()) > 0 {
			return true
		}
		minute++
		broker.Publish("owntracks/anna/phone", message(minute))
		return false
	})
	if p := f.points()[0]; p.Device != "phone" || p.Source != "OWNTRACKS" || p.Lat != 50.4501 || p.Lon != 30.5234 {
		t.Errorf("got %+v", p)
	}
	f.Exec(`DELETE FROM gps_points`)

	for topic, text := range map[string]string{"owntracks/anna/phone": `{"_type":"transition","tst":1}`, "owntracks/ben/phone": message(100), "owntracks/nobody/phone": message(101),
		"owntracks/anna": message(102), "owntracks/anna/phone/event": message(103), "other/anna/phone": message(104)} {
		broker.Publish(topic, text)
	}
	broker.Publish("owntracks/anna/phone", "not json")
	broker.Publish("owntracks/anna/tablet", message(105))
	f.Eventually("the message after those that are no use arrives", func() bool {
		p := f.points()
		return len(p) > 0 && p[len(p)-1].Device == "tablet"
	})
	for _, p := range f.points() {
		if minute := (p.Time.Unix() - 1780000000) / 60; minute >= 100 && minute != 105 {
			t.Errorf("this should not have been stored: %+v", p)
		}
	}

	stop() // the broker keeps what is sent meanwhile
	broker.Publish("owntracks/anna/later", message(106))
	defer listen()()
	f.Eventually("the message that was kept arrives", func() bool {
		p := f.points()
		return p[len(p)-1].Device == "later"
	})
}

package ingest

import (
	"context"
	"log/slog"

	"github.com/tess1o/geopulse/backend-go/internal/mqtt"
)

// ListenToBroker takes the messages that phones with OwnTracks send to the MQTT broker, until ctx ends.
func (s *Service) ListenToBroker(ctx context.Context) {
	if !s.cfg.MQTT.Enabled {
		return
	}
	err := mqtt.Listen(ctx, s.cfg.MQTT, "geopulse-owntracks", "owntracks/+/+", func(topic string, message []byte) {
		if s.ready != nil && s.ready(ctx) != nil {
			select {} // The database was replaced meanwhile. Without an answer the broker sends the message again to the next backend.
		}
		if err := s.fromBroker(ctx, topic, message); err != nil {
			slog.Error("cannot process a message from the MQTT broker", "error", err)
		}
	})
	if err != nil {
		slog.Error("no points arrive over MQTT", "error", err)
	}
}

// WaitFor lets messages of the broker wait until ready returns.
func (s *Service) WaitFor(ready func(context.Context) error) { s.ready = ready }

func (s *Service) fromBroker(ctx context.Context, topic string, message []byte) error {
	username, device, ok := deviceOf(topic)
	if !ok {
		return nil
	}
	src, err := store{s.db}.byTopic(ctx, username)
	if err != nil {
		return err
	}
	if src == nil || src.Type != "OWNTRACKS" {
		slog.Warn("a message over MQTT is from nobody known")
		return nil
	}
	return s.ownTracks(ctx, src, message, device)
}

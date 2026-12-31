package ingest

import (
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"strings"
	"time"

	"golang.org/x/crypto/nacl/secretbox"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// envelope is what all messages of OwnTracks have. See https://owntracks.org/booklet/tech/json/
type envelope struct {
	Type any `json:"_type"`
	Data any `json:"data"` // of an encrypted message
}

type location struct {
	Lat     *float64       `json:"lat"`
	Lon     *float64       `json:"lon"`
	Tst     *int64         `json:"tst"`
	Acc     *float64       `json:"acc"`
	Batt    *float64       `json:"batt"`
	Vel     *float64       `json:"vel"`
	Alt     *float64       `json:"alt"`
	Topic   string         `json:"topic"`
	Trigger string         `json:"t"`
	POI     string         `json:"poi"`
	Tag     string         `json:"tag"`
	Ext     jsontext.Value `json:"ext"`
}

func malformed(detail string) error { return problem.BadRequest("BAD_REQUEST", detail) }

// parseLocation returns nil for the other messages, about waypoints, the state of the phone and so on.
func parseLocation(message []byte) (*location, error) {
	var e envelope
	if err := lenient.Unmarshal(message, &e); err != nil {
		return nil, malformed("Malformed request body")
	}
	if e.Type != "location" {
		return nil, nil
	}
	l := &location{}
	if err := lenient.Unmarshal(message, l); err != nil {
		return nil, malformed("Malformed request body")
	}
	return l, nil
}

func isEncrypted(message []byte) bool {
	var e envelope
	return lenient.Unmarshal(message, &e) == nil && e.Type == "encrypted"
}

// point is also for GPSLogger, which sends the same messages but other speeds.
func (l *location) point(device string, speed float64) (Point, error) {
	p := Point{Device: device, Accuracy: l.Acc, Battery: l.Batt, Speed: times(l.Vel, speed), Altitude: l.Alt}
	if p.place(l.Lat, l.Lon); p.Invalid || l.Tst == nil || *l.Tst <= 0 {
		return p, malformed("The location is incomplete")
	}
	p.Time = time.Unix(*l.Tst, 0)
	if l.Ext.Kind() == '{' && string(l.Ext) != "{}" {
		p.Telemetry = l.Ext
	}
	return p, nil
}

const unknownDevice = "Unknown Device"

// deviceOf reads the name of the phone from a topic like owntracks/user/phone.
func deviceOf(topic string) (username, device string, ok bool) {
	parts := strings.Split(topic, "/")
	if len(parts) != 3 || parts[0] != "owntracks" {
		return "", "", false
	}
	return parts[1], parts[2], true
}

// ownTracks takes a message of a phone. Without the name of the phone, it may be in the message.
func (s *Service) ownTracks(ctx context.Context, src *Source, message []byte, device string) error {
	if isEncrypted(message) {
		var err error
		if message, err = s.open(src, message); err != nil {
			slog.Warn("cannot decrypt a message of OwnTracks", "source", src.ID, "error", err)
			return nil // it would not get better if the phone sent it again
		}
	}
	l, err := parseLocation(message)
	if err != nil || l == nil {
		return err
	}
	if device == "" {
		device = unknownDevice
		if _, name, ok := deviceOf(l.Topic); ok {
			device = name
		}
	}
	p, err := l.point(device, 1)
	if err != nil {
		return err
	}
	if l.Trigger == "p" && s.cfg.PingIsNow {
		p.Time = time.Now().Truncate(time.Second)
	}
	if name := strings.TrimSpace(l.POI); name != "" {
		if err := s.places.NamePlace(ctx, src.UserID, name, p.Lat, p.Lon); err != nil {
			slog.Warn("cannot store a place of OwnTracks", "source", src.ID, "error", err)
		}
	}
	if err := s.labels.Record(ctx, src.UserID, strings.TrimSpace(l.Tag), p.Time); err != nil {
		slog.Warn("cannot store a tag of OwnTracks", "source", src.ID, "error", err)
	}
	_, err = s.receive(ctx, src, p)
	return err
}

// open decrypts a message: a nonce of 24 bytes and a NaCl secret box, in Base64.
func (s *Service) open(src *Source, message []byte) ([]byte, error) {
	if src.PayloadEncryptionSecretEncrypted == nil || src.PayloadEncryptionSecretKeyID == nil {
		return nil, errors.New("the source has no encryption key")
	}
	secret, err := s.cipher.Decrypt(*src.PayloadEncryptionSecretEncrypted, *src.PayloadEncryptionSecretKeyID)
	if err != nil {
		return nil, err
	}
	var e envelope
	if err := lenient.Unmarshal(message, &e); err != nil {
		return nil, err
	}
	data, _ := e.Data.(string)
	sealed, err := base64.StdEncoding.DecodeString(data)
	var nonce [24]byte
	var key [32]byte
	if err != nil || len(sealed) < len(nonce) || len(secret) > len(key) {
		return nil, errors.New("the message is malformed")
	}
	copy(nonce[:], sealed)
	copy(key[:], secret)
	plain, ok := secretbox.Open(nil, sealed[len(nonce):], &nonce, &key)
	if !ok {
		return nil, errors.New("the key does not fit")
	}
	return plain, nil
}

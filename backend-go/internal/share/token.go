package share

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/secret"
)

// tokens are signed and not stored, so they end only with their time. The Java backend accepts the same ones.
type tokens struct{ cipher *secret.Cipher }

var encoding = base64.RawURLEncoding

func (t tokens) sign(payload string) ([]byte, error) {
	key, err := t.cipher.SigningKey("geopulse:shared-link-access-token:v1")
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	return mac.Sum(nil), nil
}

func (t tokens) create(link uuid.UUID, until time.Time) (string, error) {
	payload := fmt.Sprintf("%s:%d", link, until.Unix())
	signature, err := t.sign(payload)
	return encoding.EncodeToString([]byte(payload)) + "." + encoding.EncodeToString(signature), err
}

func (t tokens) valid(token string, link uuid.UUID, now time.Time) (bool, error) {
	first, second, _ := strings.Cut(token, ".")
	payload, err1 := encoding.DecodeString(first)
	given, err2 := encoding.DecodeString(second)
	if err1 != nil || err2 != nil {
		return false, nil
	}
	signature, err := t.sign(string(payload))
	if err != nil || !hmac.Equal(given, signature) {
		return false, err
	}
	id, until, _ := strings.Cut(string(payload), ":")
	end, err := strconv.ParseInt(until, 10, 64)
	return err == nil && id == link.String() && now.Unix() < end, nil
}

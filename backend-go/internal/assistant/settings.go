package assistant

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/outbound"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
)

const openAI = "https://api.openai.com/v1"

// Settings are what a user has chosen. They are stored as encrypted JSON, in which the key is encrypted once more, as the
// Java backend does.
type Settings struct {
	Enabled         bool    `json:"enabled"`
	APIKey          *string `json:"openaiApiKey,omitzero"` // never sent to the client
	URL             *string `json:"openaiApiUrl,omitzero"`
	Model           *string `json:"openaiModel,omitzero"` // nil for servers with only one
	HasKey          bool    `json:"openaiApiKeyConfigured"`
	NeedsKey        bool    `json:"apiKeyRequired"`
	SystemMessage   *string `json:"customSystemMessage,omitzero"`
	ReasoningEffort *string `json:"reasoningEffort,omitzero"`
}

func blank(text *string) bool { return text == nil || strings.TrimSpace(*text) == "" }

// stored returns the settings of a user with the key still encrypted. Settings that cannot be read, because the encryption
// key of the installation was changed, count as none: the user can enter them again.
func (s *Service) stored(ctx context.Context, st store, userID uuid.UUID) (*Settings, error) {
	sealed, keyID, err := st.settings(ctx, userID)
	if err != nil {
		return nil, err
	}
	address := openAI
	usual := &Settings{URL: &address, NeedsKey: true}
	if sealed == "" {
		return usual, nil
	}
	text, err := s.cipher.Decrypt(sealed, keyID)
	var found Settings
	if err == nil {
		err = json.Unmarshal([]byte(text), &found)
	}
	if err != nil {
		slog.Warn("the assistant settings of a user cannot be read", "user", userID, "error", err)
		return usual, nil
	}
	if blank(found.URL) {
		found.URL = &address
	}
	found.HasKey = !blank(found.APIKey)
	return &found, nil
}

// Settings returns them without the key.
func (s *Service) Settings(ctx context.Context, userID uuid.UUID) (*Settings, error) {
	found, err := s.stored(ctx, store{s.db}, userID)
	if err == nil {
		found.APIKey = nil
	}
	return found, err
}

// withKey returns the settings with the readable key.
func (s *Service) withKey(ctx context.Context, userID uuid.UUID) (*Settings, error) {
	found, err := s.stored(ctx, store{s.db}, userID)
	if err != nil || !found.HasKey {
		return found, err
	}
	key, err := s.cipher.Decrypt(*found.APIKey, secret.KeyID)
	if err != nil {
		slog.Warn("the API key of the assistant cannot be read", "user", userID, "error", err)
		found.HasKey = false
	}
	found.APIKey = &key
	return found, nil
}

// Save keeps the key that is stored when there is no new one.
func (s *Service) Save(ctx context.Context, userID uuid.UUID, wanted Settings) error {
	if !blank(wanted.URL) {
		if err := checkAddress(ctx, *wanted.URL); err != nil {
			return err
		}
	}
	if blank(wanted.ReasoningEffort) {
		wanted.ReasoningEffort = nil
	} else {
		effort := strings.TrimSpace(*wanted.ReasoningEffort)
		wanted.ReasoningEffort = &effort
	}
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		if err := st.lockUser(ctx, userID); err != nil {
			return err
		}
		if blank(wanted.APIKey) {
			old, err := s.stored(ctx, st, userID)
			if err != nil {
				return err
			}
			wanted.APIKey = old.APIKey
		} else {
			key, err := s.cipher.Encrypt(*wanted.APIKey)
			if err != nil {
				return err
			}
			wanted.APIKey = &key
		}
		if wanted.APIKey == nil {
			wanted.APIKey = new(string)
		}
		text, err := json.Marshal(wanted)
		if err != nil {
			return err
		}
		sealed, err := s.cipher.Encrypt(string(text))
		if err != nil {
			return err
		}
		return st.saveSettings(ctx, userID, sealed, secret.KeyID)
	})
}

func checkAddress(ctx context.Context, address string) error {
	err := outbound.Check(ctx, address)
	if refused, ok := errors.AsType[outbound.RefusedError](err); ok {
		return errRequest(refused.Error())
	}
	return err
}

func errRequest(detail string) error { return problem.BadRequest("INVALID_AI_REQUEST", detail) }

// Models asks a server which models it has. Without a key the stored one is used.
func (s *Service) Models(ctx context.Context, userID uuid.UUID, address, key string, needsKey bool) ([]string, error) {
	if needsKey && strings.TrimSpace(key) == "" {
		saved, err := s.withKey(ctx, userID)
		if err != nil {
			return nil, err
		}
		if !saved.HasKey {
			return nil, errRequest("API key is required")
		}
		key = *saved.APIKey
	}
	if err := checkAddress(ctx, address); err != nil {
		return nil, err
	}
	return s.models.at(address, key, needsKey).names(ctx)
}

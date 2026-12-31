// Package secret encrypts what must not be readable in the database, such as API keys.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
)

// KeyID is stored with every secret. There is only one key so far.
const KeyID = "v1"

// Cipher works like the one of the Java backend: AES-GCM with the nonce in front, in Base64. The key is in a file. It is
// read when it is needed, so an installation without secrets needs no key.
type Cipher struct {
	location string
	fixed    []byte // instead of the file
}

func NewCipher(location string) *Cipher {
	return &Cipher{location: strings.TrimPrefix(location, "file:")}
}

// WithKey is for the key of another installation.
func WithKey(key []byte) *Cipher { return &Cipher{fixed: key} }

// Key returns the key for a backup, which must be encrypted.
func (c *Cipher) Key() ([]byte, error) { return c.key() }

// Fingerprint tells keys apart.
func (c *Cipher) Fingerprint() (string, error) {
	key, err := c.key()
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:]), err
}

func (c *Cipher) key() ([]byte, error) {
	if c.fixed != nil {
		return c.fixed, nil
	}
	encoded, err := os.ReadFile(c.location)
	if err != nil {
		return nil, fmt.Errorf("encryption key: %w", err)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil {
		return nil, errors.New("encryption key is not Base64")
	}
	return key, nil
}

// SigningKey is a key of its own for one purpose, made from the encryption key.
func (c *Cipher) SigningKey(purpose string) ([]byte, error) {
	key, err := c.key()
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(purpose))
	return mac.Sum(nil), nil
}

func (c *Cipher) gcm() (cipher.AEAD, error) {
	key, err := c.key()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("encryption key: %w", err)
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (c *Cipher) Encrypt(text string) (string, error) {
	gcm, err := c.gcm()
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nil, nil, []byte(text), nil)), nil
}

func (c *Cipher) Decrypt(sealed, keyID string) (string, error) {
	if keyID != KeyID {
		return "", errors.New("unsupported encryption key ID")
	}
	gcm, err := c.gcm()
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return "", errors.New("stored secret is not Base64")
	}
	text, err := gcm.Open(nil, nil, data, nil)
	if err != nil {
		return "", errors.New("stored secret does not fit to the encryption key")
	}
	return string(text), nil
}

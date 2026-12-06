// Package atrest seals secrets stored in the database under a key derived from
// SESSION_SECRET. It imports only the standard library so that domain and store
// packages may use it.
//
// A sealed value is an envelope:
//
//	enc:v1:<key id, 16 hex>:<base64url, unpadded, of nonce || ciphertext || tag>
//
// The envelope header and the location of the value (for example
// "settings/oidc_client_secret") are bound as associated data, so an edited
// header or a value copied to another row does not open.
package atrest

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Labels are part of the key. Changing one orphans every stored secret, which
// is why the golden-value test pins the derived bytes.
const (
	keyLabel   = "ghd secrets at rest v1"
	keyIDLabel = "ghd secrets key id v1"

	keyLen    = 32 // AES-256
	keyIDLen  = 8  // 16 hex characters
	minSecret = 32

	envPrefix = "enc:"
	envV1     = "enc:v1:"
)

var (
	// ErrSecretTooShort reports a SESSION_SECRET too short to derive a key from.
	ErrSecretTooShort = errors.New("SESSION_SECRET must be at least 32 characters")
	// ErrNotSealed reports a value without the envelope prefix (legacy plaintext).
	ErrNotSealed = errors.New("value is not sealed")
	// ErrOtherKey reports a sealed value made under a different key id.
	ErrOtherKey = errors.New("value was sealed under a different key")
	// ErrUnreadable reports a sealed value that does not authenticate: tampered,
	// moved to another location, malformed, or of an unknown envelope version.
	ErrUnreadable = errors.New("sealed value cannot be read")
)

// Key seals and opens values under one derived key.
type Key struct {
	id   string
	aead cipher.AEAD
}

// DeriveKey derives the at-rest key from SESSION_SECRET.
func DeriveKey(sessionSecret string) (*Key, error) {
	key, id, err := deriveBytes(sessionSecret)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("creating cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("creating gcm: %w", err)
	}
	return &Key{id: hex.EncodeToString(id), aead: aead}, nil
}

// deriveBytes returns the raw AES key and the key id for a secret.
func deriveBytes(sessionSecret string) (key, id []byte, err error) {
	if len(sessionSecret) < minSecret {
		return nil, nil, ErrSecretTooShort
	}
	key, err = hkdf.Key(sha256.New, []byte(sessionSecret), nil, keyLabel, keyLen)
	if err != nil {
		return nil, nil, fmt.Errorf("deriving at-rest key: %w", err)
	}
	id, err = hkdf.Key(sha256.New, []byte(sessionSecret), nil, keyIDLabel, keyIDLen)
	if err != nil {
		return nil, nil, fmt.Errorf("deriving at-rest key id: %w", err)
	}
	return key, id, nil
}

// ID returns the key id published in every envelope this key seals.
func (k *Key) ID() string { return k.id }

// Seal encrypts plaintext for the given location. The empty string stays empty,
// because empty means "unset" throughout the settings and webhook code.
func (k *Key) Seal(location, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	nonce := make([]byte, k.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("reading nonce: %w", err)
	}
	ct := k.aead.Seal(nonce, nonce, []byte(plaintext), k.ad(location))
	return envV1 + k.id + ":" + base64.RawURLEncoding.EncodeToString(ct), nil
}

// Open decrypts a sealed value for the given location.
func (k *Key) Open(location, sealed string) (string, error) {
	if !strings.HasPrefix(sealed, envPrefix) {
		return "", ErrNotSealed
	}
	if !strings.HasPrefix(sealed, envV1) {
		return "", ErrUnreadable
	}
	rest := sealed[len(envV1):]
	idPart, payload, ok := strings.Cut(rest, ":")
	if !ok {
		return "", ErrUnreadable
	}
	if idPart != k.id {
		return "", ErrOtherKey
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return "", ErrUnreadable
	}
	nonceLen := k.aead.NonceSize()
	if len(raw) < nonceLen {
		return "", ErrUnreadable
	}
	pt, err := k.aead.Open(nil, raw[:nonceLen], raw[nonceLen:], k.ad(location))
	if err != nil {
		return "", ErrUnreadable
	}
	return string(pt), nil
}

// ad is the associated data: the envelope header, then the location.
func (k *Key) ad(location string) []byte {
	return []byte(envV1 + k.id + "\x00" + location)
}

// IsSealed reports whether s has the envelope prefix. Anything with the "enc:"
// prefix counts, so a future or damaged envelope fails closed instead of being
// read as plaintext.
func IsSealed(s string) bool {
	return strings.HasPrefix(s, envPrefix)
}

// KeyIDOf returns the key id named by a v1 envelope without opening it.
func KeyIDOf(stored string) (string, bool) {
	if !strings.HasPrefix(stored, envV1) {
		return "", false
	}
	idPart, _, ok := strings.Cut(stored[len(envV1):], ":")
	if !ok || len(idPart) != 2*keyIDLen {
		return "", false
	}
	return idPart, true
}

// Reveal returns the plaintext of stored. Legacy plaintext passes through
// unchanged. A sealed value is opened with k; with a nil key it is unreadable.
func Reveal(k *Key, location, stored string) (string, error) {
	if !IsSealed(stored) {
		return stored, nil
	}
	if k == nil {
		return "", ErrUnreadable
	}
	return k.Open(location, stored)
}

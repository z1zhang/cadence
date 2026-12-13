// Package secret encrypts data-source credentials at rest.
//
// The master key is a base64-encoded 32-byte AES-256 key supplied via
// CADENCE_SECRET_KEY. Ciphertext format:
//
//	v1:<base64 nonce>:<base64 ciphertext+tag>
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

var (
	// ErrNotConfigured means no master key was provided.
	ErrNotConfigured = errors.New("secret key is not configured")
	// ErrInvalidCiphertext means the stored value is not a v1 envelope.
	ErrInvalidCiphertext = errors.New("invalid encrypted secret")
)

// Service encrypts and decrypts data-source secrets.
type Service struct {
	key []byte
}

// New parses the base64 master key. An empty value yields an unconfigured
// service: reading works, but saving a secret fails closed.
func New(keyB64 string) (*Service, error) {
	keyB64 = strings.TrimSpace(keyB64)
	if keyB64 == "" {
		return &Service{}, nil
	}
	key, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil {
		return nil, fmt.Errorf("secret key: invalid base64: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("secret key: must be 32 bytes (AES-256), got %d", len(key))
	}
	return &Service{key: key}, nil
}

// Configured reports whether a master key is available. A nil service
// (invalid key at startup) fails closed rather than panicking.
func (s *Service) Configured() bool {
	return s != nil && len(s.key) == 32
}

// Encrypt seals plaintext with AES-256-GCM.
func (s *Service) Encrypt(plaintext string) (string, error) {
	if !s.Configured() {
		return "", ErrNotConfigured
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create gcm: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, []byte(plaintext), nil)

	return "v1:" + base64.StdEncoding.EncodeToString(nonce) +
		":" + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a v1 envelope. An empty value is an empty secret.
func (s *Service) Decrypt(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if !s.Configured() {
		return "", ErrNotConfigured
	}
	parts := strings.SplitN(ciphertext, ":", 3)
	if len(parts) != 3 || parts[0] != "v1" {
		return "", ErrInvalidCiphertext
	}
	nonce, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrInvalidCiphertext
	}
	sealed, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return "", ErrInvalidCiphertext
	}

	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create gcm: %w", err)
	}
	if len(nonce) != gcm.NonceSize() {
		return "", ErrInvalidCiphertext
	}
	plaintext, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return "", ErrInvalidCiphertext
	}
	return string(plaintext), nil
}

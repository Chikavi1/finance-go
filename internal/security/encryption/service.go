package encryption

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Service encrypts sensitive application values using AES-256-GCM. The key is
// deliberately accepted only from process configuration, never from storage.
type Service struct{ aead cipher.AEAD }

func New(key []byte) (*Service, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("encryption key must be exactly 32 bytes (AES-256), got %d", len(key))
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	a, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	return &Service{aead: a}, nil
}

// NewFromString accepts a 32-byte base64 or hexadecimal key.
func NewFromString(value string) (*Service, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("ENCRYPTION_KEY is required")
	}
	if raw, err := base64.StdEncoding.DecodeString(value); err == nil && len(raw) == 32 {
		return New(raw)
	}
	if raw, err := hex.DecodeString(value); err == nil && len(raw) == 32 {
		return New(raw)
	}
	return nil, errors.New("ENCRYPTION_KEY must be a base64 or hexadecimal encoded 32-byte key")
}

func (s *Service) Encrypt(plaintext string) (string, error) {
	iv := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", err
	}
	sealed := s.aead.Seal(nil, iv, []byte(plaintext), nil)
	out := append(iv, sealed...)
	return base64.RawURLEncoding.EncodeToString(out), nil
}

func (s *Service) Decrypt(encoded string) (string, error) {
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", errors.New("invalid encrypted value")
	}
	if len(data) < s.aead.NonceSize() {
		return "", errors.New("invalid encrypted value")
	}
	plain, err := s.aead.Open(nil, data[:s.aead.NonceSize()], data[s.aead.NonceSize():], nil)
	if err != nil {
		return "", errors.New("invalid encrypted value")
	}
	return string(plain), nil
}

func (s *Service) EncryptFloat(value float64) (string, error) {
	return s.Encrypt(fmt.Sprintf("%.17g", value))
}
func (s *Service) DecryptFloat(value string) (float64, error) {
	plain, err := s.Decrypt(value)
	if err != nil {
		return 0, err
	}
	var result float64
	if _, err := fmt.Sscan(plain, &result); err != nil {
		return 0, errors.New("invalid encrypted number")
	}
	return result, nil
}

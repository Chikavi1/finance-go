package encryption

import (
	"encoding/base64"
	"testing"
)

func TestEncryptDecryptAndUniqueNonce(t *testing.T) {
	s, err := New([]byte("12345678901234567890123456789012"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Encrypt("1234.56 | nota privada")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Encrypt("1234.56 | nota privada")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("ciphertexts must use a unique nonce")
	}
	got, err := s.Decrypt(a)
	if err != nil || got != "1234.56 | nota privada" {
		t.Fatalf("decrypt mismatch: %q %v", got, err)
	}
	data, err := base64.RawURLEncoding.DecodeString(b)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 1
	if _, err := s.Decrypt(base64.RawURLEncoding.EncodeToString(data)); err == nil {
		t.Fatal("tampered ciphertext must fail authentication")
	}
}

func TestFloatRoundTrip(t *testing.T) {
	s, _ := New([]byte("12345678901234567890123456789012"))
	c, err := s.EncryptFloat(100.125)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.DecryptFloat(c)
	if err != nil || v != 100.125 {
		t.Fatalf("round trip failed: %v %v", v, err)
	}
}

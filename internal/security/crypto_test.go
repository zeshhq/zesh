package security

import (
	"bytes"
	"errors"
	"testing"

	"github.com/zeshhq/zesh/internal/config"
)

func testKey() []byte {
	return []byte("0123456789abcdef0123456789abcdef")
}

func TestNewCipher_KeyValidation(t *testing.T) {
	tests := []struct {
		name    string
		key     []byte
		wantErr bool
	}{
		{name: "valid 32-byte key", key: testKey(), wantErr: false},
		{name: "nil key", key: nil, wantErr: true},
		{name: "empty key", key: []byte{}, wantErr: true},
		{name: "16-byte key", key: make([]byte, 16), wantErr: true},
		{name: "24-byte key", key: make([]byte, 24), wantErr: true},
		{name: "31-byte key", key: make([]byte, 31), wantErr: true},
		{name: "33-byte key", key: make([]byte, 33), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewCipher(config.SecurityConfig{EncryptionKey: tc.key})
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidKeySize) {
					t.Fatalf("expected ErrInvalidKeySize, got %v", err)
				}
				if c != nil {
					t.Fatalf("expected nil cipher on error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if c == nil {
				t.Fatalf("expected non-nil cipher")
			}
		})
	}
}

func TestCipher_EncryptDecryptRoundTrip(t *testing.T) {
	c, err := NewCipher(config.SecurityConfig{EncryptionKey: testKey()})
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}

	inputs := [][]byte{
		[]byte(""),
		[]byte("ghp_example_personal_access_token_123456"),
		[]byte("-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA...\n-----END RSA PRIVATE KEY-----"),
		{0x00, 0xff, 0x10, 0x20, 0x7f, 0x80},
	}

	for _, plaintext := range inputs {
		ct, err := c.Encrypt(plaintext)
		if err != nil {
			t.Fatalf("Encrypt failed: %v", err)
		}

		got, err := c.Decrypt(ct)
		if err != nil {
			t.Fatalf("Decrypt failed: %v", err)
		}

		if !bytes.Equal(got, plaintext) {
			t.Fatalf("round-trip mismatch: got %q, want %q", got, plaintext)
		}
	}
}

func TestCipher_UniqueNonces(t *testing.T) {
	c, err := NewCipher(config.SecurityConfig{EncryptionKey: testKey()})
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}

	plaintext := []byte("same-secret-value")
	ct1, err := c.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("first Encrypt failed: %v", err)
	}
	ct2, err := c.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("second Encrypt failed: %v", err)
	}

	if bytes.Equal(ct1, ct2) {
		t.Fatalf("expected unique ciphertexts for identical plaintexts due to random nonces")
	}
}

func TestCipher_TamperDetection(t *testing.T) {
	c, err := NewCipher(config.SecurityConfig{EncryptionKey: testKey()})
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}

	ct, err := c.Encrypt([]byte("sensitive-api-key"))
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	for idx := range ct {
		tampered := append([]byte(nil), ct...)
		tampered[idx] ^= 0x01
		if _, err := c.Decrypt(tampered); err == nil {
			t.Fatalf("expected authentication error when byte %d was tampered", idx)
		}
	}
}

func TestCipher_InvalidCiphertextAndWrongKey(t *testing.T) {
	c1, err := NewCipher(config.SecurityConfig{EncryptionKey: testKey()})
	if err != nil {
		t.Fatalf("NewCipher c1 failed: %v", err)
	}

	otherKey := []byte("fedcba9876543210fedcba9876543210")
	c2, err := NewCipher(config.SecurityConfig{EncryptionKey: otherKey})
	if err != nil {
		t.Fatalf("NewCipher c2 failed: %v", err)
	}

	for _, short := range [][]byte{nil, {}, []byte("short"), make([]byte, 27)} {
		if _, err := c1.Decrypt(short); !errors.Is(err, ErrInvalidCiphertext) {
			t.Fatalf("expected ErrInvalidCiphertext for length %d, got %v", len(short), err)
		}
	}

	ct, err := c1.Encrypt([]byte("org-secret"))
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	if _, err := c2.Decrypt(ct); err == nil {
		t.Fatalf("expected decryption to fail with wrong key")
	}
}

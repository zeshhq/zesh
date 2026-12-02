package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"

	"github.com/zeshhq/zesh/internal/config"
)

const aes256KeySize = 32

var (
	ErrInvalidKeySize    = errors.New("security: encryption key must be exactly 32 bytes for AES-256-GCM")
	ErrInvalidCiphertext = errors.New("security: ciphertext is too short or malformed")
)

// Cipher provides authenticated encryption and decryption using AES-256-GCM.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher constructs an AES-256-GCM Cipher from SecurityConfig.
func NewCipher(cfg config.SecurityConfig) (*Cipher, error) {
	if len(cfg.EncryptionKey) != aes256KeySize {
		return nil, fmt.Errorf("%w: got %d bytes", ErrInvalidKeySize, len(cfg.EncryptionKey))
	}

	block, err := aes.NewCipher(cfg.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("security: create aes cipher: %w", err)
	}

	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("security: create gcm aead: %w", err)
	}

	return &Cipher{aead: aead}, nil
}

// Encrypt encrypts plaintext with a fresh random nonce prepended to the sealed output.
func (c *Cipher) Encrypt(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("security: generate nonce: %w", err)
	}

	return c.aead.Seal(nonce, nonce, plaintext, nil), nil
}

// Decrypt authenticates and decrypts ciphertext produced by Encrypt.
func (c *Cipher) Decrypt(ciphertext []byte) ([]byte, error) {
	nonceSize := c.aead.NonceSize()
	if len(ciphertext) < nonceSize+c.aead.Overhead() {
		return nil, ErrInvalidCiphertext
	}

	nonce, sealed := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := c.aead.Open(nil, nonce, sealed, nil)
	if err != nil {
		return nil, fmt.Errorf("security: decrypt ciphertext: %w", err)
	}

	return plaintext, nil
}

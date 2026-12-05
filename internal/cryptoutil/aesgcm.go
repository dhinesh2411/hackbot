// Package cryptoutil provides AES-256-GCM encryption for secrets at rest.
package cryptoutil

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// AAD binds ciphertexts to their purpose so a blob encrypted for one field
// cannot be replayed into another.
const AAD = "hackbot:llm_profile_api_key:v1"

// Cipher encrypts/decrypts small secrets (LLM provider API keys).
type Cipher struct {
	aead cipher.AEAD
}

// New returns a Cipher. key must be exactly 32 bytes (AES-256).
func New(key []byte) (*Cipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("cryptoutil: key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Cipher{aead: aead}, nil
}

// Encrypt returns nonce||ciphertext. Empty plaintext is allowed and produces a
// non-empty blob (so "present but empty" stays distinguishable from NULL).
func (c *Cipher) Encrypt(plaintext string) ([]byte, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	out := c.aead.Seal(nonce, nonce, []byte(plaintext), []byte(AAD))
	return out, nil
}

// Decrypt reverses Encrypt.
func (c *Cipher) Decrypt(blob []byte) (string, error) {
	ns := c.aead.NonceSize()
	if len(blob) < ns+c.aead.Overhead() {
		return "", errors.New("cryptoutil: ciphertext too short")
	}
	plain, err := c.aead.Open(nil, blob[:ns], blob[ns:], []byte(AAD))
	if err != nil {
		return "", fmt.Errorf("cryptoutil: decrypt: %w", err)
	}
	return string(plain), nil
}

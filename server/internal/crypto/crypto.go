// Package crypto provides AES-256-GCM field-level encryption.
//
// Ciphertext format: v1:<base64url(nonce|ciphertext)> with a fresh 12-byte
// random nonce for every encryption.
package crypto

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

const prefix = "v1:"

var ErrMalformed = errors.New("crypto: malformed ciphertext")

type Cipher struct {
	aead cipher.AEAD
}

// New builds a Cipher from a raw 32-byte key.
func New(key []byte) (*Cipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("MASTER_KEY must be exactly 32 bytes, got %d", len(key))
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

// Encrypt seals plaintext with a random nonce and returns "v1:<base64url>".
func (c *Cipher) Encrypt(plain string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	buf := make([]byte, 0, len(nonce)+len(plain)+c.aead.Overhead())
	buf = append(buf, nonce...)
	buf = c.aead.Seal(buf, nonce, []byte(plain), nil)
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

// Decrypt opens a "v1:" payload produced by Encrypt.
func (c *Cipher) Decrypt(payload string) (string, error) {
	if !strings.HasPrefix(payload, prefix) {
		return "", ErrMalformed
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(payload, prefix))
	if err != nil {
		return "", ErrMalformed
	}
	ns := c.aead.NonceSize()
	if len(raw) < ns+c.aead.Overhead() {
		return "", ErrMalformed
	}
	plain, err := c.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", fmt.Errorf("crypto: decrypt failed (key mismatch or tampered data): %w", err)
	}
	return string(plain), nil
}

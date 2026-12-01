package crypto

import (
	"encoding/base64"
	"strings"
	"testing"
)

func decodeBase64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	return b
}

func testKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	return key
}

func TestRoundTrip(t *testing.T) {
	c, err := New(testKey(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	plain := "P@ssw0rd-密码-🔐"
	ct, err := c.Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	got, err := c.Decrypt(ct)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if got != plain {
		t.Fatalf("round trip mismatch: got %q want %q", got, plain)
	}
}

func TestEncryptRandomNonce(t *testing.T) {
	c, _ := New(testKey(t))
	a, _ := c.Encrypt("same")
	b, _ := c.Encrypt("same")
	if a == b {
		t.Fatal("two encryptions of the same plaintext must differ")
	}
}

func TestCiphertextFormat(t *testing.T) {
	c, _ := New(testKey(t))
	ct, err := c.Encrypt("hello")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ct, "v1:") {
		t.Fatalf("missing v1: prefix: %q", ct)
	}
	body := strings.TrimPrefix(ct, "v1:")
	// 12 nonce + 5 plaintext + 16 GCM tag = 33 bytes -> base64 (no padding) length 44
	if b := decodeBase64(t, body); len(b) != 33 {
		t.Fatalf("expected 33 decoded bytes, got %d", len(b))
	}
	if strings.Contains(ct, "hello") {
		t.Fatal("ciphertext leaks plaintext")
	}
}

func TestDecryptTampered(t *testing.T) {
	c, _ := New(testKey(t))
	ct, _ := c.Encrypt("hello")
	body := []byte(strings.TrimPrefix(ct, "v1:"))
	// flip a bit in the last byte of the base64 payload
	last := body[len(body)-1]
	if last == 'A' {
		body[len(body)-1] = 'B'
	} else {
		body[len(body)-1] = 'A'
	}
	if _, err := c.Decrypt("v1:" + string(body)); err == nil {
		t.Fatal("tampered ciphertext must fail")
	}
	if _, err := c.Decrypt("v1:not-base64!!"); err == nil {
		t.Fatal("invalid base64 must fail")
	}
	if _, err := c.Decrypt("hello"); err == nil {
		t.Fatal("missing prefix must fail")
	}
}

func TestWrongKey(t *testing.T) {
	c1, _ := New(testKey(t))
	ct, _ := c1.Encrypt("hello")

	other := testKey(t)
	other[0] ^= 0xff
	c2, _ := New(other)
	if _, err := c2.Decrypt(ct); err == nil {
		t.Fatal("wrong key must fail")
	}
}

func TestNewRejectsBadKey(t *testing.T) {
	for _, k := range [][]byte{nil, make([]byte, 16), make([]byte, 33)} {
		if _, err := New(k); err == nil {
			t.Fatalf("key of len %d must be rejected", len(k))
		}
	}
}

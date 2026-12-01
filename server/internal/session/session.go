// Package session implements HMAC-SHA256 signed cookie sessions.
//
// Cookie value format: <base64url(payload)>.<base64url(hmac)>
// where payload is "uid|expUnix|jti".
package session

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// CookieName is the session cookie key.
const CookieName = "pi_session"

// DefaultTTL is the session lifetime: 7 days.
const DefaultTTL = 7 * 24 * time.Hour

var ErrInvalid = errors.New("session: invalid cookie")

type Manager struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// NewManager creates a Manager. ttl <= 0 falls back to DefaultTTL.
func NewManager(secret string, ttl time.Duration) (*Manager, error) {
	if len(secret) < 32 {
		return nil, fmt.Errorf("SESSION_SECRET must be at least 32 bytes, got %d", len(secret))
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &Manager{secret: []byte(secret), ttl: ttl, now: time.Now}, nil
}

func (m *Manager) sign(uid string) (string, error) {
	jti := make([]byte, 16)
	if _, err := rand.Read(jti); err != nil {
		return "", err
	}
	exp := m.now().Add(m.ttl).Unix()
	payload := uid + "|" + strconv.FormatInt(exp, 10) + "|" + hex.EncodeToString(jti)
	body := base64.RawURLEncoding.EncodeToString([]byte(payload))
	return body + "." + base64.RawURLEncoding.EncodeToString(m.mac(body)), nil
}

func (m *Manager) mac(body string) []byte {
	h := hmac.New(sha256.New, m.secret)
	h.Write([]byte(body))
	return h.Sum(nil)
}

// Sign issues a session cookie for uid on w.
func (m *Manager) Sign(w http.ResponseWriter, uid string) error {
	if uid == "" {
		return errors.New("session: uid must not be empty")
	}
	value, err := m.sign(uid)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Expires:  m.now().Add(m.ttl),
	})
	return nil
}

// Validate verifies the session cookie on r and returns the uid.
func (m *Manager) Validate(r *http.Request) (string, bool) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return "", false
	}
	body, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return "", false
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(sigBytes, m.mac(body)) {
		return "", false
	}
	payload, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return "", false
	}
	parts := strings.Split(string(payload), "|")
	if len(parts) != 3 {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || m.now().Unix() >= exp {
		return "", false
	}
	return parts[0], true
}

// Clear expires the session cookie on w.
func (m *Manager) Clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

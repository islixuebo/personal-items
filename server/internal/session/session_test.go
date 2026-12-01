package session

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newManager(t *testing.T) *Manager {
	t.Helper()
	m, err := NewManager("test-secret-at-least-32-bytes!!x", time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return m
}

func signRequest(t *testing.T, m *Manager, uid string) *http.Request {
	t.Helper()
	w := httptest.NewRecorder()
	if err := m.Sign(w, uid); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 Set-Cookie, got %d", len(cookies))
	}
	c := cookies[0]
	if c.Name != "pi_session" {
		t.Errorf("cookie name = %q, want pi_session", c.Name)
	}
	if !c.HttpOnly {
		t.Errorf("cookie must be HttpOnly")
	}
	if c.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", c.SameSite)
	}
	if c.Path != "/" {
		t.Errorf("Path = %q, want /", c.Path)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(c)
	return r
}

func TestSignThenValidate(t *testing.T) {
	m := newManager(t)
	r := signRequest(t, m, "user-123")
	uid, ok := m.Validate(r)
	if !ok {
		t.Fatal("Validate rejected a freshly signed cookie")
	}
	if uid != "user-123" {
		t.Fatalf("uid = %q, want user-123", uid)
	}
}

func TestValidateExpired(t *testing.T) {
	m := newManager(t)
	r := signRequest(t, m, "user-123")
	// advance the clock past the TTL
	m.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, ok := m.Validate(r); ok {
		t.Fatal("expired cookie must be rejected")
	}
}

func TestDefaultTTLIsSevenDays(t *testing.T) {
	m, err := NewManager("test-secret-at-least-32-bytes!!x", 0)
	if err != nil {
		t.Fatal(err)
	}
	if m.ttl != 7*24*time.Hour {
		t.Fatalf("default ttl = %v, want 7 days", m.ttl)
	}
	w := httptest.NewRecorder()
	if err := m.Sign(w, "u"); err != nil {
		t.Fatal(err)
	}
	c := w.Result().Cookies()[0]
	if d := time.Until(c.Expires); d < 6*24*time.Hour || d > 7*24*time.Hour {
		t.Fatalf("cookie expiry %v is not ~7 days from now", c.Expires)
	}
}

func TestValidateTampered(t *testing.T) {
	m := newManager(t)
	raw, err := m.sign("user-123")
	if err != nil {
		t.Fatal(err)
	}

	// forged payload with original signature
	parts := strings.Split(raw, ".")
	forged := "evil." + parts[1]
	r2 := httptest.NewRequest("GET", "/", nil)
	r2.AddCookie(&http.Cookie{Name: "pi_session", Value: forged})
	if _, ok := m.Validate(r2); ok {
		t.Fatal("forged payload must be rejected")
	}

	// valid payload with tampered signature
	r3 := httptest.NewRequest("GET", "/", nil)
	r3.AddCookie(&http.Cookie{Name: "pi_session", Value: parts[0] + "." + strings.Repeat("A", len(parts[1]))})
	if _, ok := m.Validate(r3); ok {
		t.Fatal("tampered signature must be rejected")
	}

	// garbage / missing cookie
	r4 := httptest.NewRequest("GET", "/", nil)
	r4.AddCookie(&http.Cookie{Name: "pi_session", Value: "garbage"})
	if _, ok := m.Validate(r4); ok {
		t.Fatal("garbage cookie must be rejected")
	}
	if _, ok := m.Validate(httptest.NewRequest("GET", "/", nil)); ok {
		t.Fatal("missing cookie must be rejected")
	}
}

func TestValidateWrongSecret(t *testing.T) {
	m1 := newManager(t)
	r := signRequest(t, m1, "user-123")
	m2, _ := NewManager("another-secret-that-is-32-bytes!!!!", time.Hour)
	if _, ok := m2.Validate(r); ok {
		t.Fatal("cookie signed with a different secret must be rejected")
	}
}

func TestClear(t *testing.T) {
	m := newManager(t)
	w := httptest.NewRecorder()
	m.Clear(w)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 Set-Cookie, got %d", len(cookies))
	}
	c := cookies[0]
	if c.Name != "pi_session" || c.Value != "" {
		t.Errorf("clear cookie = %+v", c)
	}
	if c.Expires.After(time.Now()) {
		t.Errorf("clear cookie must be expired, got %v", c.Expires)
	}
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
		t.Errorf("clear cookie attributes wrong: %+v", c)
	}
}

func TestNewManagerRejectsShortSecret(t *testing.T) {
	if _, err := NewManager("short", time.Hour); err == nil {
		t.Fatal("short secret must be rejected")
	}
}

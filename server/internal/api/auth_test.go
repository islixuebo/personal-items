package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"personal-items/server/internal/crypto"
	"personal-items/server/internal/session"
	"personal-items/server/internal/store"
)

type authEnv struct {
	t   *testing.T
	h   http.Handler
	st  *store.Fake
	sm  *session.Manager
	cfg AuthConfig
}

func newAuthEnv(t *testing.T, cfg AuthConfig) *authEnv {
	t.Helper()
	cip, err := crypto.New(bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	sm, err := session.NewManager("auth-test-secret-at-least-32-bytes", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Port = "38417"
	st := store.NewFake()
	return &authEnv{t: t, h: New(st, cip, sm, cfg), st: st, sm: sm, cfg: cfg}
}

func (e *authEnv) request(method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	e.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	r := httptest.NewRequest(method, path, rd)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func (e *authEnv) sessionCookie(w *httptest.ResponseRecorder) *http.Cookie {
	e.t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == "pi_session" {
			return c
		}
	}
	e.t.Fatal("no pi_session cookie")
	return nil
}

func TestDevLoginDisabledAndEnabled(t *testing.T) {
	disabled := newAuthEnv(t, AuthConfig{})
	w := disabled.request(http.MethodPost, "/api/auth/dev-login", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("disabled dev-login = %d, want 404", w.Code)
	}

	enabled := newAuthEnv(t, AuthConfig{DevFakeUser: "islixuebo"})
	w = enabled.request(http.MethodPost, "/api/auth/dev-login", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("dev-login = %d, want 200: %s", w.Code, w.Body.String())
	}
	cookie := enabled.sessionCookie(w)
	w = enabled.request(http.MethodGet, "/api/auth/session", nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("session = %d, want 200: %s", w.Code, w.Body.String())
	}
	var info struct {
		Login       string `json:"login"`
		AvatarURL   string `json:"avatarUrl"`
		HasWebAuthn bool   `json:"hasWebAuthn"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.Login != "islixuebo" || info.HasWebAuthn {
		t.Fatalf("session = %+v", info)
	}
}

func TestLogoutClearsSession(t *testing.T) {
	e := newAuthEnv(t, AuthConfig{DevFakeUser: "islixuebo"})
	login := e.request(http.MethodPost, "/api/auth/dev-login", nil)
	cookie := e.sessionCookie(login)
	w := e.request(http.MethodPost, "/api/auth/logout", nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("logout = %d, want 200", w.Code)
	}
	cleared := w.Result().Cookies()[0]
	w = e.request(http.MethodGet, "/api/auth/session", nil, cleared)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("session after logout = %d, want 401", w.Code)
	}
}

func TestGithubStartRequiresConfiguration(t *testing.T) {
	e := newAuthEnv(t, AuthConfig{})
	if w := e.request(http.MethodGet, "/api/auth/github/start", nil); w.Code != http.StatusNotFound {
		t.Fatalf("unconfigured github start = %d, want 404", w.Code)
	}

	configured := newAuthEnv(t, AuthConfig{
		GithubClientID:     "id",
		GithubClientSecret: "secret",
		GithubAllowedLogin: "islixuebo",
	})
	w := configured.request(http.MethodGet, "/api/auth/github/start", nil)
	if w.Code != http.StatusFound {
		t.Fatalf("github start = %d, want 302", w.Code)
	}
	location := w.Header().Get("Location")
	if !strings.HasPrefix(location, "https://github.com/login/oauth/authorize") || !strings.Contains(location, "state=") {
		t.Fatalf("bad redirect: %q", location)
	}
	var state string
	for _, c := range w.Result().Cookies() {
		if c.Name == stateCookie {
			state = c.Value
		}
	}
	if state == "" || !strings.Contains(location, "state="+state) {
		t.Fatalf("state cookie %q does not match redirect %q", state, location)
	}
}

func TestGithubCallbackRejectsBadStateAndMissingCode(t *testing.T) {
	e := newAuthEnv(t, AuthConfig{GithubClientID: "id", GithubClientSecret: "secret"})
	w := e.request(http.MethodGet, "/api/auth/github/callback?state=wrong&code=x", nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad state = %d, want 400: %s", w.Code, w.Body.String())
	}
	w = e.request(http.MethodGet, "/api/auth/github/callback?state=ok", nil,
		&http.Cookie{Name: stateCookie, Value: "ok"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing code = %d, want 400: %s", w.Code, w.Body.String())
	}
}

func TestWebAuthnEndpointsFallbackWhenUnconfigured(t *testing.T) {
	e := newAuthEnv(t, AuthConfig{DevFakeUser: "islixuebo"})
	login := e.request(http.MethodPost, "/api/auth/dev-login", nil)
	cookie := e.sessionCookie(login)
	paths := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/auth/webauthn/register/begin"},
		{http.MethodPost, "/api/auth/webauthn/register/finish"},
		{http.MethodPost, "/api/auth/webauthn/login/begin"},
		{http.MethodPost, "/api/auth/webauthn/login/finish"},
	}
	for _, p := range paths {
		w := e.request(p.method, p.path, nil, cookie)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s %s = %d, want 404 (fallback to GitHub)", p.method, p.path, w.Code)
		}
	}
	// Unbinding is always available even when WebAuthn is not configured.
	if w := e.request(http.MethodDelete, "/api/auth/webauthn/credentials", nil, cookie); w.Code != http.StatusOK {
		t.Fatalf("delete credentials = %d, want 200", w.Code)
	}
}

func TestWebAuthnLoginBeginWithoutCredential(t *testing.T) {
	e := newAuthEnv(t, AuthConfig{
		DevFakeUser:  "islixuebo",
		WebAuthnRPID: "localhost",
		WebAuthnOrigins: []string{
			"http://localhost:38418",
			"http://localhost:38417",
		},
	})
	e.request(http.MethodPost, "/api/auth/dev-login", nil)
	w := e.request(http.MethodPost, "/api/auth/webauthn/login/begin", nil)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "未绑定 Windows Hello") {
		t.Fatalf("login begin without credential = %d: %s", w.Code, w.Body.String())
	}
}

func TestDeleteCredentialsRequiresSession(t *testing.T) {
	e := newAuthEnv(t, AuthConfig{WebAuthnRPID: "localhost", WebAuthnOrigins: []string{"http://localhost:38417"}})
	w := e.request(http.MethodDelete, "/api/auth/webauthn/credentials", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("delete credentials without session = %d, want 401", w.Code)
	}
}

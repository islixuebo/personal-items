package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"personal-items/server/internal/crypto"
	"personal-items/server/internal/session"
	"personal-items/server/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ---- test harness ----

type env struct {
	t   *testing.T
	h   http.Handler
	st  *store.Fake
	cip *crypto.Cipher
	sm  *session.Manager
}

func newEnv(t *testing.T) *env {
	t.Helper()
	cip, err := crypto.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	sm, err := session.NewManager("test-secret-at-least-32-bytes!!x", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewFake()
	return &env{t: t, h: New(st, cip, sm), st: st, cip: cip, sm: sm}
}

// do sends a JSON request. login=false omits the session cookie.
func (e *env) do(login bool, method, path string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var rd *bytes.Reader
	if body == nil {
		rd = bytes.NewReader(nil)
	} else {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	r := httptest.NewRequest(method, path, rd)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if login {
		w := httptest.NewRecorder()
		if err := e.sm.Sign(w, "user-1"); err != nil {
			e.t.Fatal(err)
		}
		r.AddCookie(w.Result().Cookies()[0])
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func (e *env) json(w *httptest.ResponseRecorder) map[string]any {
	e.t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		e.t.Fatalf("response is not a JSON object: %v\nbody: %s", err, w.Body.String())
	}
	return m
}

func (e *env) list(w *httptest.ResponseRecorder) []map[string]any {
	e.t.Helper()
	var m []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		e.t.Fatalf("response is not a JSON array: %v\nbody: %s", err, w.Body.String())
	}
	return m
}

func (e *env) wantStatus(w *httptest.ResponseRecorder, want int) {
	e.t.Helper()
	if w.Code != want {
		e.t.Fatalf("status = %d, want %d\nbody: %s", w.Code, want, w.Body.String())
	}
}

func (e *env) wantError(w *httptest.ResponseRecorder, status int, code string) {
	e.t.Helper()
	e.wantStatus(w, status)
	m := e.json(w)
	em, ok := m["error"].(map[string]any)
	if !ok {
		e.t.Fatalf("error envelope missing: %s", w.Body.String())
	}
	if em["code"] != code {
		e.t.Fatalf("error.code = %v, want %q", em["code"], code)
	}
	if msg, _ := em["message"].(string); msg == "" {
		e.t.Fatalf("error.message must not be empty: %s", w.Body.String())
	}
}

// createSystem creates a system through the API and returns its id.
func (e *env) createSystem(name, env string) string {
	e.t.Helper()
	w := e.do(true, "POST", "/api/systems", map[string]any{"name": name, "env": env})
	e.wantStatus(w, http.StatusCreated)
	return e.json(w)["id"].(string)
}

func (e *env) createAccount(systemID, username, password string) string {
	e.t.Helper()
	w := e.do(true, "POST", "/api/accounts", map[string]any{"systemId": systemID, "username": username, "password": password})
	e.wantStatus(w, http.StatusCreated)
	return e.json(w)["id"].(string)
}

func (e *env) createSecret(name, typ, value string) string {
	e.t.Helper()
	w := e.do(true, "POST", "/api/secrets", map[string]any{"name": name, "type": typ, "value": value})
	e.wantStatus(w, http.StatusCreated)
	return e.json(w)["id"].(string)
}

// ---- auth middleware ----

func TestUnauthenticatedReturns401(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/systems"},
		{"POST", "/api/systems"},
		{"GET", "/api/systems/000000000000000000000000"},
		{"PUT", "/api/systems/000000000000000000000000"},
		{"DELETE", "/api/systems/000000000000000000000000"},
		{"GET", "/api/systems/000000000000000000000000/accounts"},
		{"GET", "/api/accounts"},
		{"POST", "/api/accounts"},
		{"GET", "/api/accounts/000000000000000000000000/reveal"},
		{"GET", "/api/secrets"},
		{"POST", "/api/secrets"},
		{"GET", "/api/secrets/000000000000000000000000/reveal"},
	} {
		w := e.do(false, c.method, c.path, map[string]any{})
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without session = %d, want 401", c.method, c.path, w.Code)
		}
		want := `{"error":{"code":"unauthorized","message":"未登录"}}`
		if strings.TrimSpace(w.Body.String()) != want {
			t.Errorf("%s %s body = %s, want %s", c.method, c.path, w.Body.String(), want)
		}
	}
}

func TestMalformedIDReturns400(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/systems/not-an-id"},
		{"PUT", "/api/systems/not-an-id"},
		{"DELETE", "/api/systems/not-an-id"},
		{"GET", "/api/systems/not-an-id/accounts"},
		{"PUT", "/api/accounts/not-an-id"},
		{"DELETE", "/api/accounts/not-an-id"},
		{"GET", "/api/accounts/not-an-id/reveal"},
		{"PUT", "/api/secrets/not-an-id"},
		{"DELETE", "/api/secrets/not-an-id"},
		{"GET", "/api/secrets/not-an-id/reveal"},
	} {
		w := e.do(true, c.method, c.path, map[string]any{"name": "x", "env": "生产", "username": "u", "type": "PAT"})
		e.wantError(w, http.StatusBadRequest, "invalid_argument")
	}
}

func TestUnknownRouteReturns404(t *testing.T) {
	e := newEnv(t)
	e.wantError(e.do(true, "GET", "/api/nope", nil), http.StatusNotFound, "not_found")
	e.wantError(e.do(true, "GET", "/api/", nil), http.StatusNotFound, "not_found")
	// /api (no slash) is ServeMux's canonical redirect to /api/; both keep the prefix
	w := e.do(true, "GET", "/api", nil)
	if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/api/" {
		t.Fatalf("GET /api = %d %q, want 301 -> /api/", w.Code, w.Header().Get("Location"))
	}
	e.wantError(e.do(true, "POST", "/api/secrets/x/y", nil), http.StatusNotFound, "not_found")
	// outside /api is not ours at all
	e.wantError(e.do(true, "GET", "/systems", nil), http.StatusNotFound, "not_found")
}

// /api/auth/* is reserved for Task 3 and must bypass the session middleware
// (those routes decide 401/404 themselves); nothing else may skip it.
func TestAuthPrefixBypassesMiddleware(t *testing.T) {
	e := newEnv(t)
	w := e.do(false, "GET", "/api/auth/session", nil)
	e.wantStatus(w, http.StatusNotFound) // not implemented yet → fallback 404, NOT 401
	w = e.do(false, "GET", "/api/authorize", nil)
	e.wantStatus(w, http.StatusUnauthorized) // "authorize" is not under /auth/
}

// ServeMux redirects double-slash paths; the Location must keep /api.
func TestDoubleSlashRedirectKeepsPrefix(t *testing.T) {
	e := newEnv(t)
	w := e.do(true, "GET", "/api/systems//accounts", nil)
	if w.Code != http.StatusMovedPermanently {
		t.Fatalf("status = %d, want 301", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/api/systems/accounts" {
		t.Fatalf("Location = %q, want /api/systems/accounts", loc)
	}
}

// ---- systems ----

func TestSystemValidation(t *testing.T) {
	e := newEnv(t)
	long := strings.Repeat("a", 65)
	cases := []struct {
		name string
		body map[string]any
		msg  string
	}{
		{"empty name", map[string]any{"name": "  ", "env": "生产"}, "名称不能为空"},
		{"name too long", map[string]any{"name": long, "env": "生产"}, "名称"},
		{"bad env", map[string]any{"name": "ok", "env": "预发"}, "环境"},
		{"url too long", map[string]any{"name": "ok", "env": "生产", "url": "https://" + strings.Repeat("a", 260)}, "地址"},
		{"category too long", map[string]any{"name": "ok", "env": "生产", "category": strings.Repeat("c", 33)}, "分类"},
		{"remark too long", map[string]any{"name": "ok", "env": "生产", "remark": strings.Repeat("r", 501)}, "备注"},
	}
	for _, c := range cases {
		w := e.do(true, "POST", "/api/systems", c.body)
		e.wantStatus(w, http.StatusBadRequest)
		m := e.json(w)
		if got := m["error"].(map[string]any)["code"]; got != "invalid_argument" {
			t.Errorf("%s: code = %v", c.name, got)
		}
		if msg := m["error"].(map[string]any)["message"].(string); !strings.Contains(msg, c.msg) {
			t.Errorf("%s: message = %q, want contains %q", c.name, msg, c.msg)
		}
	}
	if len(e.st.Systems) != 0 {
		t.Fatalf("invalid input must not be persisted, got %d systems", len(e.st.Systems))
	}
}

func TestSystemCRUD(t *testing.T) {
	e := newEnv(t)

	// create
	w := e.do(true, "POST", "/api/systems", map[string]any{
		"name": "GitLab", "url": "https://gitlab.example.com", "env": "测试", "category": "研发", "remark": "内部",
	})
	e.wantStatus(w, http.StatusCreated)
	m := e.json(w)
	id, _ := m["id"].(string)
	if id == "" {
		t.Fatalf("create must return id: %s", w.Body.String())
	}
	if m["name"] != "GitLab" || m["env"] != "测试" || m["category"] != "研发" || m["remark"] != "内部" {
		t.Fatalf("create response wrong: %s", w.Body.String())
	}
	if m["createdAt"] == nil || m["updatedAt"] == nil {
		t.Fatalf("create response must carry timestamps: %s", w.Body.String())
	}
	createdAt := m["createdAt"]

	// list with accountCount
	w = e.do(true, "GET", "/api/systems", nil)
	e.wantStatus(w, http.StatusOK)
	l := e.list(w)
	if len(l) != 1 {
		t.Fatalf("list len = %d, want 1", len(l))
	}
	if l[0]["id"] != id || l[0]["accountCount"] != float64(0) {
		t.Fatalf("list item wrong: %v", l[0])
	}

	// keyword filter
	w = e.do(true, "GET", "/api/systems?keyword=git", nil)
	if got := len(e.list(w)); got != 1 {
		t.Fatalf("keyword=git should match GitLab, got %d", got)
	}
	w = e.do(true, "GET", "/api/systems?keyword=zzz", nil)
	if got := len(e.list(w)); got != 0 {
		t.Fatalf("keyword=zzz should match nothing, got %d", got)
	}

	// get
	w = e.do(true, "GET", "/api/systems/"+id, nil)
	e.wantStatus(w, http.StatusOK)
	if e.json(w)["name"] != "GitLab" {
		t.Fatalf("get wrong: %s", w.Body.String())
	}

	// update: full replace of editable fields; createdAt must be preserved
	w = e.do(true, "PUT", "/api/systems/"+id, map[string]any{"name": "GitLab 2", "env": "生产", "url": "", "category": "", "remark": "r2"})
	e.wantStatus(w, http.StatusOK)
	if m := e.json(w); m["name"] != "GitLab 2" || m["env"] != "生产" || m["url"] != "" || m["remark"] != "r2" {
		t.Fatalf("update response wrong: %s", w.Body.String())
	} else if m["createdAt"] != createdAt {
		t.Fatalf("update response createdAt = %v, want %v (from create)", m["createdAt"], createdAt)
	}

	// delete with no accounts → 204
	w = e.do(true, "DELETE", "/api/systems/"+id, nil)
	e.wantStatus(w, http.StatusNoContent)
	e.wantError(e.do(true, "GET", "/api/systems/"+id, nil), http.StatusNotFound, "not_found")
}

func TestSystemUpdateValidationAnd404(t *testing.T) {
	e := newEnv(t)
	id := e.createSystem("A", "生产")
	e.wantError(e.do(true, "PUT", "/api/systems/"+id, map[string]any{"name": "", "env": "生产"}), http.StatusBadRequest, "invalid_argument")
	e.wantError(e.do(true, "PUT", "/api/systems/"+id, map[string]any{"name": "A", "env": "x"}), http.StatusBadRequest, "invalid_argument")
	e.wantError(e.do(true, "PUT", "/api/systems/000000000000000000000000", map[string]any{"name": "A", "env": "生产"}), http.StatusNotFound, "not_found")
	e.wantError(e.do(true, "DELETE", "/api/systems/000000000000000000000000", nil), http.StatusNotFound, "not_found")
}

func TestDeleteSystemWithAccountsConflict(t *testing.T) {
	e := newEnv(t)
	id := e.createSystem("A", "生产")
	e.createAccount(id, "alice", "pw")
	e.wantError(e.do(true, "DELETE", "/api/systems/"+id, nil), http.StatusConflict, "conflict")
	if len(e.st.Systems) != 1 || len(e.st.Accounts) != 1 {
		t.Fatalf("409 must not delete anything: systems=%d accounts=%d", len(e.st.Systems), len(e.st.Accounts))
	}
	// cascade=0 is the same as omitting it
	e.wantError(e.do(true, "DELETE", "/api/systems/"+id+"?cascade=0", nil), http.StatusConflict, "conflict")
}

func TestDeleteSystemCascade(t *testing.T) {
	e := newEnv(t)
	id := e.createSystem("A", "生产")
	a1 := e.createAccount(id, "alice", "pw")
	e.createAccount(id, "bob", "pw2")
	// an account under a different system must survive
	other := e.createSystem("B", "生产")
	keep := e.createAccount(other, "carol", "pw3")

	e.wantStatus(e.do(true, "DELETE", "/api/systems/"+id+"?cascade=1", nil), http.StatusNoContent)
	if len(e.st.Systems) != 1 || len(e.st.Accounts) != 1 {
		t.Fatalf("cascade must delete system A and its accounts only: systems=%d accounts=%d", len(e.st.Systems), len(e.st.Accounts))
	}
	if _, ok := e.st.Accounts[mustHex(t, a1)]; ok {
		t.Fatal("account a1 should be deleted")
	}
	if _, ok := e.st.Accounts[mustHex(t, keep)]; !ok {
		t.Fatal("account under system B must survive")
	}
}

func mustHex(t *testing.T, s string) bson.ObjectID {
	t.Helper()
	id, err := bson.ObjectIDFromHex(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSystemBadJSON(t *testing.T) {
	e := newEnv(t)
	r := httptest.NewRequest("POST", "/api/systems", strings.NewReader("{not json"))
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	e.wantError(w, http.StatusUnauthorized, "unauthorized") // middleware runs first
	w = e.do(true, "POST", "/api/systems", map[string]any{"name": 123})
	e.wantError(w, http.StatusBadRequest, "invalid_argument")
}

// ---- accounts ----

func TestAccountValidation(t *testing.T) {
	e := newEnv(t)
	sys := e.createSystem("A", "生产")
	cases := []struct {
		name string
		body map[string]any
		msg  string
	}{
		{"missing systemId", map[string]any{"username": "u", "password": "p"}, "系统"},
		{"unknown systemId", map[string]any{"systemId": "000000000000000000000000", "username": "u", "password": "p"}, "不存在"},
		{"empty username", map[string]any{"systemId": sys, "username": "", "password": "p"}, "用户名"},
		{"username too long", map[string]any{"systemId": sys, "username": strings.Repeat("u", 129), "password": "p"}, "用户名"},
		{"empty password", map[string]any{"systemId": sys, "username": "u", "password": ""}, "密码"},
	}
	for _, c := range cases {
		w := e.do(true, "POST", "/api/accounts", c.body)
		e.wantStatus(w, http.StatusBadRequest)
		msg := e.json(w)["error"].(map[string]any)["message"].(string)
		if !strings.Contains(msg, c.msg) {
			t.Errorf("%s: message = %q, want contains %q", c.name, msg, c.msg)
		}
	}
	if len(e.st.Accounts) != 0 {
		t.Fatalf("invalid input must not be persisted")
	}
}

func TestAccountPasswordEncryptedOnWrite(t *testing.T) {
	e := newEnv(t)
	sys := e.createSystem("A", "生产")
	id := e.createAccount(sys, "alice", "S3cret!")
	oid := mustHex(t, id)

	stored := e.st.Accounts[oid]
	if stored == nil {
		t.Fatal("account not stored")
	}
	if stored.PasswordEnc == "S3cret!" || strings.Contains(stored.PasswordEnc, "S3cret!") {
		t.Fatalf("password stored in plaintext: %q", stored.PasswordEnc)
	}
	if !strings.HasPrefix(stored.PasswordEnc, "v1:") {
		t.Fatalf("passwordEnc = %q, want v1: ciphertext", stored.PasswordEnc)
	}
	got, err := e.cip.Decrypt(stored.PasswordEnc)
	if err != nil || got != "S3cret!" {
		t.Fatalf("Decrypt(passwordEnc) = %q, %v; want S3cret!", got, err)
	}
	// create/update responses must not carry the ciphertext either
	w := e.do(true, "POST", "/api/accounts", map[string]any{"systemId": sys, "username": "bob", "password": "S3cret!"})
	e.wantStatus(w, http.StatusCreated)
	encB := e.st.Accounts[mustHex(t, e.json(w)["id"].(string))].PasswordEnc
	w = e.do(true, "PUT", "/api/accounts/"+id, map[string]any{"systemId": sys, "username": "alice", "password": "S3cret!"})
	e.wantStatus(w, http.StatusOK)
	if body := w.Body.String(); strings.Contains(body, encB) || strings.Contains(body, stored.PasswordEnc) || strings.Contains(body, "S3cret!") {
		t.Fatalf("write response leaked ciphertext/plaintext: %s", body)
	}
	// same plaintext, two writes → different ciphertexts (fresh nonce per call)
	if encB == stored.PasswordEnc {
		t.Fatal("two encryptions of the same password must differ (random nonce)")
	}
}

func TestAccountListMasksPassword(t *testing.T) {
	e := newEnv(t)
	sys := e.createSystem("A", "生产")
	e.createAccount(sys, "alice", "S3cret!")

	w := e.do(true, "GET", "/api/systems/"+sys+"/accounts", nil)
	e.wantStatus(w, http.StatusOK)
	body := w.Body.String()
	l := e.list(w)
	if len(l) != 1 {
		t.Fatalf("list len = %d, want 1", len(l))
	}
	if l[0]["hasValue"] != true {
		t.Fatalf("hasValue must be true: %s", body)
	}
	if l[0]["password"] != mask {
		t.Fatalf("password = %v, want %q", l[0]["password"], mask)
	}
	if strings.Contains(body, "S3cret!") || strings.Contains(body, "v1:") || strings.Contains(body, "passwordEnc") {
		t.Fatalf("list leaked plaintext/ciphertext: %s", body)
	}
	// list must carry the non-secret fields and accountCount on the system list
	if l[0]["username"] != "alice" || l[0]["systemId"] != sys {
		t.Fatalf("list item wrong: %s", body)
	}
	w = e.do(true, "GET", "/api/systems", nil)
	if l := e.list(w); l[0]["accountCount"] != float64(1) {
		t.Fatalf("accountCount = %v, want 1", l[0]["accountCount"])
	}
}

func TestAccountRevealReturnsPlaintext(t *testing.T) {
	e := newEnv(t)
	sys := e.createSystem("A", "生产")
	id := e.createAccount(sys, "alice", "S3cret!")

	w := e.do(true, "GET", "/api/accounts/"+id+"/reveal", nil)
	e.wantStatus(w, http.StatusOK)
	if m := e.json(w); m["password"] != "S3cret!" {
		t.Fatalf("reveal = %s, want password S3cret!", w.Body.String())
	}
	e.wantError(e.do(true, "GET", "/api/accounts/000000000000000000000000/reveal", nil), http.StatusNotFound, "not_found")
}

func TestAccountUpdateKeepsPasswordWhenEmpty(t *testing.T) {
	e := newEnv(t)
	sys := e.createSystem("A", "生产")
	id := e.createAccount(sys, "alice", "S3cret!")
	before := e.st.Accounts[mustHex(t, id)].PasswordEnc

	w := e.do(true, "PUT", "/api/accounts/"+id, map[string]any{"systemId": sys, "username": "alice2", "password": ""})
	e.wantStatus(w, http.StatusOK)
	m := e.json(w)
	if m["username"] != "alice2" || m["hasValue"] != true || m["password"] != mask {
		t.Fatalf("update response wrong: %s", w.Body.String())
	}
	after := e.st.Accounts[mustHex(t, id)].PasswordEnc
	if after != before {
		t.Fatalf("empty password must keep existing ciphertext: %q -> %q", before, after)
	}

	// non-empty password re-encrypts
	w = e.do(true, "PUT", "/api/accounts/"+id, map[string]any{"systemId": sys, "username": "alice2", "password": "NewPass"})
	e.wantStatus(w, http.StatusOK)
	after = e.st.Accounts[mustHex(t, id)].PasswordEnc
	if after == before || after == "NewPass" {
		t.Fatalf("password change must store a new ciphertext: %q", after)
	}
	if got, _ := e.cip.Decrypt(after); got != "NewPass" {
		t.Fatalf("Decrypt = %q, want NewPass", got)
	}
	// reveal reflects the new value
	w = e.do(true, "GET", "/api/accounts/"+id+"/reveal", nil)
	if e.json(w)["password"] != "NewPass" {
		t.Fatalf("reveal after update wrong: %s", w.Body.String())
	}
}

func TestAccountUpdateValidationAnd404(t *testing.T) {
	e := newEnv(t)
	sys := e.createSystem("A", "生产")
	id := e.createAccount(sys, "alice", "pw")
	other := e.createSystem("B", "生产")

	// unknown system in the body → 400 (payload validation), missing account in URL → 404
	e.wantError(e.do(true, "PUT", "/api/accounts/"+id, map[string]any{"systemId": "000000000000000000000000", "username": "a"}), http.StatusBadRequest, "invalid_argument")
	e.wantError(e.do(true, "PUT", "/api/accounts/"+id, map[string]any{"systemId": other, "username": ""}), http.StatusBadRequest, "invalid_argument")
	e.wantError(e.do(true, "PUT", "/api/accounts/000000000000000000000000", map[string]any{"systemId": sys, "username": "a"}), http.StatusNotFound, "not_found")

	// moving to another system works
	e.wantStatus(e.do(true, "PUT", "/api/accounts/"+id, map[string]any{"systemId": other, "username": "a"}), http.StatusOK)
	if e.st.Accounts[mustHex(t, id)].SystemID != mustHex(t, other) {
		t.Fatal("account should move to system B")
	}

	e.wantStatus(e.do(true, "DELETE", "/api/accounts/"+id, nil), http.StatusNoContent)
	if _, ok := e.st.Accounts[mustHex(t, id)]; ok {
		t.Fatal("account should be deleted")
	}
	e.wantError(e.do(true, "DELETE", "/api/accounts/"+id, nil), http.StatusNotFound, "not_found")
}

// ---- secrets ----

func TestSecretValidation(t *testing.T) {
	e := newEnv(t)
	sys := e.createSystem("A", "生产")
	cases := []struct {
		name string
		body map[string]any
		msg  string
	}{
		{"empty name", map[string]any{"name": "", "type": "PAT", "value": "v"}, "名称"},
		{"name too long", map[string]any{"name": strings.Repeat("n", 65), "type": "PAT", "value": "v"}, "名称"},
		{"bad type", map[string]any{"name": "n", "type": "密码", "value": "v"}, "类型"},
		{"empty value", map[string]any{"name": "n", "type": "PAT", "value": ""}, "令牌"},
		{"service too long", map[string]any{"name": "n", "type": "PAT", "value": "v", "service": strings.Repeat("s", 65)}, "服务"},
		{"bad systemId", map[string]any{"name": "n", "type": "PAT", "value": "v", "systemId": "zzz"}, "系统"},
		{"unknown systemId", map[string]any{"name": "n", "type": "PAT", "value": "v", "systemId": "000000000000000000000000"}, "不存在"},
		{"bad expiresAt", map[string]any{"name": "n", "type": "PAT", "value": "v", "expiresAt": "tomorrow"}, "到期"},
	}
	for _, c := range cases {
		w := e.do(true, "POST", "/api/secrets", c.body)
		e.wantStatus(w, http.StatusBadRequest)
		msg := e.json(w)["error"].(map[string]any)["message"].(string)
		if !strings.Contains(msg, c.msg) {
			t.Errorf("%s: message = %q, want contains %q", c.name, msg, c.msg)
		}
	}
	if len(e.st.Secrets) != 0 {
		t.Fatal("invalid input must not be persisted")
	}
	// valid systemId is accepted
	w := e.do(true, "POST", "/api/secrets", map[string]any{"name": "n", "type": "PAT", "value": "v", "systemId": sys})
	e.wantStatus(w, http.StatusCreated)
}

func TestSecretValueEncryptedOnWrite(t *testing.T) {
	e := newEnv(t)
	id := e.createSecret("GH token", "PAT", "ghp_abc123")
	stored := e.st.Secrets[mustHex(t, id)]
	if strings.Contains(stored.ValueEnc, "ghp_abc123") || !strings.HasPrefix(stored.ValueEnc, "v1:") {
		t.Fatalf("valueEnc = %q, want v1: ciphertext without plaintext", stored.ValueEnc)
	}
	if got, _ := e.cip.Decrypt(stored.ValueEnc); got != "ghp_abc123" {
		t.Fatalf("Decrypt = %q", got)
	}
}

func TestSecretListMasksValueAndComputesStatus(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	expired := now.Add(-24 * time.Hour)
	soon := now.Add(10 * 24 * time.Hour)
	later := now.Add(200 * 24 * time.Hour)

	e.createSecret("old", "PAT", "v1plain")
	e.do(true, "POST", "/api/secrets", map[string]any{"name": "soon", "type": "API Key", "value": "v2plain", "expiresAt": soon.Format(time.RFC3339)})
	e.do(true, "POST", "/api/secrets", map[string]any{"name": "later", "type": "其他", "value": "v3plain", "expiresAt": later.Format(time.RFC3339)})
	// fix the first one's expiry directly (expired)
	for _, s := range e.st.Secrets {
		if s.Name == "old" {
			s.ExpiresAt = &expired
		}
	}

	w := e.do(true, "GET", "/api/secrets", nil)
	e.wantStatus(w, http.StatusOK)
	body := w.Body.String()
	for _, leak := range []string{"v1plain", "v2plain", "v3plain", "v1:", "valueEnc"} {
		if strings.Contains(body, leak) {
			t.Fatalf("list leaked %q: %s", leak, body)
		}
	}
	byName := map[string]map[string]any{}
	for _, it := range e.list(w) {
		byName[it["name"].(string)] = it
		if it["hasValue"] != true || it["value"] != mask {
			t.Fatalf("secret list item must mask value: %v", it)
		}
	}
	if byName["old"]["expired"] != true || byName["old"]["expiringSoon"] != false {
		t.Fatalf("old should be expired: %v", byName["old"])
	}
	if byName["soon"]["expired"] != false || byName["soon"]["expiringSoon"] != true {
		t.Fatalf("soon (10d) should be expiringSoon: %v", byName["soon"])
	}
	if byName["later"]["expired"] != false || byName["later"]["expiringSoon"] != false {
		t.Fatalf("later (200d) should be neither: %v", byName["later"])
	}

	// filters
	if got := len(e.list(e.do(true, "GET", "/api/secrets?type=PAT", nil))); got != 1 {
		t.Fatalf("type=PAT should return 1, got %d", got)
	}
	if got := len(e.list(e.do(true, "GET", "/api/secrets?type=API%20Key", nil))); got != 1 {
		t.Fatalf("type=API Key should return 1, got %d", got)
	}
	if got := len(e.list(e.do(true, "GET", "/api/secrets?keyword=o", nil))); got != 2 {
		t.Fatalf("keyword=o should match old+soon, got %d", got)
	}
	if got := len(e.list(e.do(true, "GET", "/api/secrets?expiring=30", nil))); got != 2 {
		t.Fatalf("expiring=30 should return expired+soon (both within 30d), got %d", got)
	}
	if got := len(e.list(e.do(true, "GET", "/api/secrets?expiring=30&type=API%20Key", nil))); got != 1 {
		t.Fatalf("expiring=30&type=API Key should return 1, got %d", got)
	}
	e.wantError(e.do(true, "GET", "/api/secrets?expiring=abc", nil), http.StatusBadRequest, "invalid_argument")
	e.wantError(e.do(true, "GET", "/api/secrets?expiring=-1", nil), http.StatusBadRequest, "invalid_argument")
}

func TestSecretRevealAndEmptyExpiry(t *testing.T) {
	e := newEnv(t)
	id := e.createSecret("GH", "PAT", "ghp_xyz")

	// GET /secrets/{id} is not in the spec: it must answer 404/405 (never data).
	w := e.do(true, "GET", "/api/secrets/"+id, nil)
	if w.Code != http.StatusMethodNotAllowed && w.Code != http.StatusNotFound {
		t.Fatalf("GET /secrets/{id} = %d, want 404/405", w.Code)
	}
	if strings.Contains(w.Body.String(), "ghp_xyz") {
		t.Fatal("non-spec route must not leak the plaintext")
	}
	w = e.do(true, "GET", "/api/secrets/"+id+"/reveal", nil)
	e.wantStatus(w, http.StatusOK)
	if e.json(w)["value"] != "ghp_xyz" {
		t.Fatalf("reveal wrong: %s", w.Body.String())
	}
	// create response: no expiresAt key when absent, no ciphertext
	w = e.do(true, "POST", "/api/secrets", map[string]any{"name": "x", "type": "PAT", "value": "vv"})
	m := e.json(w)
	if _, ok := m["expiresAt"]; ok {
		t.Fatalf("expiresAt must be omitted when unset: %s", w.Body.String())
	}
	if _, ok := m["valueEnc"]; ok {
		t.Fatalf("valueEnc must never be serialized: %s", w.Body.String())
	}
}

func TestSecretUpdateKeepsValueWhenEmpty(t *testing.T) {
	e := newEnv(t)
	sys := e.createSystem("A", "生产")
	id := e.createSecret("GH", "PAT", "ghp_old")
	before := e.st.Secrets[mustHex(t, id)].ValueEnc

	w := e.do(true, "PUT", "/api/secrets/"+id, map[string]any{"name": "GH2", "type": "API Key", "service": "GitHub", "value": "", "remark": "r"})
	e.wantStatus(w, http.StatusOK)
	m := e.json(w)
	if m["name"] != "GH2" || m["type"] != "API Key" || m["service"] != "GitHub" || m["value"] != mask || m["hasValue"] != true {
		t.Fatalf("update response wrong: %s", w.Body.String())
	}
	if after := e.st.Secrets[mustHex(t, id)].ValueEnc; after != before {
		t.Fatalf("empty value must keep ciphertext: %q -> %q", before, after)
	}

	// link to system + set expiry + change value
	w = e.do(true, "PUT", "/api/secrets/"+id, map[string]any{"name": "GH2", "type": "API Key", "value": "ghp_new", "systemId": sys, "expiresAt": "2030-01-02T03:04:05Z"})
	e.wantStatus(w, http.StatusOK)
	st := e.st.Secrets[mustHex(t, id)]
	if st.SystemID != mustHex(t, sys) {
		t.Fatal("systemId not updated")
	}
	if st.ExpiresAt == nil || st.ExpiresAt.UTC().Format(time.RFC3339) != "2030-01-02T03:04:05Z" {
		t.Fatalf("expiresAt = %v", st.ExpiresAt)
	}
	if got, _ := e.cip.Decrypt(st.ValueEnc); got != "ghp_new" {
		t.Fatalf("Decrypt = %q, want ghp_new", got)
	}
	w = e.do(true, "GET", "/api/secrets/"+id+"/reveal", nil)
	if e.json(w)["value"] != "ghp_new" {
		t.Fatalf("reveal after update wrong: %s", w.Body.String())
	}

	// unlink system with empty systemId, clear expiry with empty string
	w = e.do(true, "PUT", "/api/secrets/"+id, map[string]any{"name": "GH2", "type": "API Key", "systemId": "", "expiresAt": ""})
	e.wantStatus(w, http.StatusOK)
	st = e.st.Secrets[mustHex(t, id)]
	if !st.SystemID.IsZero() || st.ExpiresAt != nil {
		t.Fatalf("empty systemId/expiresAt must clear: %v %v", st.SystemID, st.ExpiresAt)
	}

	e.wantError(e.do(true, "PUT", "/api/secrets/"+id, map[string]any{"name": "GH2", "type": "bad"}), http.StatusBadRequest, "invalid_argument")
	e.wantError(e.do(true, "PUT", "/api/secrets/000000000000000000000000", map[string]any{"name": "GH2", "type": "PAT"}), http.StatusNotFound, "not_found")

	e.wantStatus(e.do(true, "DELETE", "/api/secrets/"+id, nil), http.StatusNoContent)
	e.wantError(e.do(true, "DELETE", "/api/secrets/"+id, nil), http.StatusNotFound, "not_found")
}

// ---- store errors → 500 ----

// Spec §9: a ciphertext that cannot be decrypted (key changed / tampered)
// yields 500 with the "密钥不匹配，无法解密" hint, for both reveal endpoints.
func TestRevealDecryptFailureReturns500(t *testing.T) {
	e := newEnv(t)
	sys := e.createSystem("A", "生产")
	aid := e.createAccount(sys, "alice", "pw")
	sid := e.createSecret("GH", "PAT", "ghp_x")
	e.st.Accounts[mustHex(t, aid)].PasswordEnc = "v1:garbage"
	e.st.Secrets[mustHex(t, sid)].ValueEnc = "v1:garbage"

	for _, path := range []string{"/api/accounts/" + aid + "/reveal", "/api/secrets/" + sid + "/reveal"} {
		w := e.do(true, "GET", path, nil)
		e.wantStatus(w, http.StatusInternalServerError)
		msg := e.json(w)["error"].(map[string]any)["message"].(string)
		if msg != msgDecryptFailed {
			t.Errorf("%s: message = %q, want %q", path, msg, msgDecryptFailed)
		}
	}
}

type failingStore struct {
	store.Store
	fail func() error
}

func (f failingStore) ListSystems(context.Context, store.SystemFilter) ([]store.System, error) {
	return nil, f.fail()
}

func TestStoreErrorReturns500(t *testing.T) {
	e := newEnv(t)
	e.h = New(failingStore{Store: e.st, fail: func() error { return fmt.Errorf("boom") }}, e.cip, e.sm)
	e.wantError(e.do(true, "GET", "/api/systems", nil), http.StatusInternalServerError, "internal")
}

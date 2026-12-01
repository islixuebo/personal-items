// Package api wires the HTTP routes, the session middleware and the JSON
// error envelope for the /api prefix.
package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"

	"personal-items/server/internal/crypto"
	"personal-items/server/internal/session"
	"personal-items/server/internal/store"

	"github.com/go-webauthn/webauthn/webauthn"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const prefix = "/api"

// mask is the placeholder returned by every list/update response in place of
// a secret value. Plaintext is only ever returned by /reveal endpoints.
const mask = "••••••"

// error codes
const (
	codeInvalid  = "invalid_argument"
	codeUnauth   = "unauthorized"
	codeNotFound = "not_found"
	codeConflict = "conflict"
	codeInternal = "internal"
)

type api struct {
	store   store.Store
	cipher  *crypto.Cipher
	sm      *session.Manager
	port    string
	authCfg AuthConfig
	wa      *webauthn.WebAuthn
	mu      sync.Mutex
	pending map[string]webauthn.SessionData
}

// New builds the root handler. All routes except /api/auth/* require a valid
// session cookie; otherwise 401 is returned before the handler runs.
// An optional AuthConfig enables GitHub OAuth / WebAuthn; without it those
// endpoints answer 404.
func New(st store.Store, cip *crypto.Cipher, sm *session.Manager, cfg ...AuthConfig) http.Handler {
	a := &api{store: st, cipher: cip, sm: sm, pending: make(map[string]webauthn.SessionData)}
	if len(cfg) > 0 {
		a.authCfg = cfg[0]
	}
	a.port = a.authCfg.Port
	if a.port == "" {
		a.port = "38417"
	}
	if a.authCfg.WebAuthnRPID != "" {
		wa, err := webauthn.New(&webauthn.Config{
			RPID:          a.authCfg.WebAuthnRPID,
			RPDisplayName: "Personal Items",
			RPOrigins:     a.authCfg.WebAuthnOrigins,
		})
		if err != nil {
			log.Printf("webauthn config: %v", err)
		} else {
			a.wa = wa
		}
	}

	// Patterns carry the /api prefix so ServeMux's own redirects keep it.
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+prefix+"/auth/github/start", a.githubStart)
	mux.HandleFunc("GET "+prefix+"/auth/github/callback", a.githubCallback)
	mux.HandleFunc("GET "+prefix+"/auth/session", a.sessionInfo)
	mux.HandleFunc("POST "+prefix+"/auth/logout", a.logout)
	mux.HandleFunc("POST "+prefix+"/auth/dev-login", a.devLogin)
	mux.HandleFunc("POST "+prefix+"/auth/webauthn/register/begin", a.registerBegin)
	mux.HandleFunc("POST "+prefix+"/auth/webauthn/register/finish", a.registerFinish)
	mux.HandleFunc("POST "+prefix+"/auth/webauthn/login/begin", a.loginBegin)
	mux.HandleFunc("POST "+prefix+"/auth/webauthn/login/finish", a.loginFinish)
	mux.HandleFunc("DELETE "+prefix+"/auth/webauthn/credentials", a.deleteCredentials)
	mux.HandleFunc("GET "+prefix+"/systems", a.listSystems)
	mux.HandleFunc("POST "+prefix+"/systems", a.createSystem)
	mux.HandleFunc("GET "+prefix+"/systems/{id}", a.getSystem)
	mux.HandleFunc("PUT "+prefix+"/systems/{id}", a.updateSystem)
	mux.HandleFunc("DELETE "+prefix+"/systems/{id}", a.deleteSystem)
	mux.HandleFunc("GET "+prefix+"/systems/{id}/accounts", a.listAccounts)
	mux.HandleFunc("POST "+prefix+"/accounts", a.createAccount)
	mux.HandleFunc("PUT "+prefix+"/accounts/{id}", a.updateAccount)
	mux.HandleFunc("DELETE "+prefix+"/accounts/{id}", a.deleteAccount)
	mux.HandleFunc("GET "+prefix+"/accounts/{id}/reveal", a.revealAccount)
	mux.HandleFunc("GET "+prefix+"/secrets", a.listSecrets)
	mux.HandleFunc("POST "+prefix+"/secrets", a.createSecret)
	mux.HandleFunc("PUT "+prefix+"/secrets/{id}", a.updateSecret)
	mux.HandleFunc("DELETE "+prefix+"/secrets/{id}", a.deleteSecret)
	mux.HandleFunc("GET "+prefix+"/secrets/{id}/reveal", a.revealSecret)
	// Fallback for any /api path not listed above (answers with JSON 404).
	mux.HandleFunc(prefix+"/", notFound)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, prefix+"/") && r.URL.Path != prefix {
			a.fail(w, http.StatusNotFound, codeNotFound, "接口不存在")
			return
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !strings.HasPrefix(r.URL.Path, prefix+"/auth/") {
			if _, ok := sm.Validate(r); !ok {
				a.fail(w, http.StatusUnauthorized, codeUnauth, "未登录")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": codeNotFound, "message": "接口不存在"}})
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *api) fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

// decode parses the JSON body into v; unknown fields are rejected to surface
// client typos early (e.g. "passsword").
func (a *api) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		a.fail(w, http.StatusBadRequest, codeInvalid, "请求体不是合法 JSON 或字段类型错误")
		return false
	}
	return true
}

// storeErr maps storage errors to HTTP responses; it reports whether it wrote one.
func (a *api) storeErr(w http.ResponseWriter, err error, op string, id bson.ObjectID) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, store.ErrNotFound) {
		a.fail(w, http.StatusNotFound, codeNotFound, "资源不存在")
		return true
	}
	// log only operation and id, never ciphertext or plaintext (spec §11)
	log.Printf("store %s id=%s: %v", op, id.Hex(), err)
	a.fail(w, http.StatusInternalServerError, codeInternal, "服务器内部错误")
	return true
}

func (a *api) objectID(w http.ResponseWriter, r *http.Request) (bson.ObjectID, bool) {
	id, err := bson.ObjectIDFromHex(r.PathValue("id"))
	if err != nil {
		a.fail(w, http.StatusBadRequest, codeInvalid, "id 格式不正确")
		return bson.ObjectID{}, false
	}
	return id, true
}

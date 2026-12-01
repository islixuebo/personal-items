package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"personal-items/server/internal/store"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
)

const (
	stateCookie    = "pi_oauth_state"
	ceremonyCookie = "pi_webauthn"
	stateTTL       = 10 * time.Minute
	ceremonyTTL    = 5 * time.Minute
)

// AuthConfig carries the authentication settings read from the environment.
// A zero value disables GitHub and WebAuthn endpoints (they answer 404).
type AuthConfig struct {
	Port               string
	FrontendURL        string // dev 态回调后跳回的 Vite 地址；为空则跳 "/"
	GithubClientID     string
	GithubClientSecret string
	GithubAllowedLogin string
	DevFakeUser        string
	WebAuthnRPID       string
	WebAuthnOrigins    []string
}

type githubUser struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url"`
}

// webauthnUser adapts a stored User and its credentials to the library's
// User interface. The user handle is the 12-byte ObjectID.
type webauthnUser struct {
	user        *store.User
	credentials []webauthn.Credential
}

func (u *webauthnUser) WebAuthnID() []byte {
	id := u.user.ID
	if id.IsZero() {
		return []byte(u.user.GithubLogin)
	}
	return id[:]
}

func (u *webauthnUser) WebAuthnName() string        { return u.user.GithubLogin }
func (u *webauthnUser) WebAuthnDisplayName() string { return u.user.GithubLogin }
func (u *webauthnUser) WebAuthnCredentials() []webauthn.Credential {
	return u.credentials
}

func newWebauthnUser(u *store.User, creds []store.Credential) *webauthnUser {
	out := &webauthnUser{user: u, credentials: make([]webauthn.Credential, 0, len(creds))}
	for _, c := range creds {
		id, err := base64.RawURLEncoding.DecodeString(c.CredentialID)
		if err != nil || len(id) == 0 {
			continue
		}
		transports := make([]protocol.AuthenticatorTransport, 0, len(c.Transports))
		for _, t := range c.Transports {
			transports = append(transports, protocol.AuthenticatorTransport(t))
		}
		out.credentials = append(out.credentials, webauthn.Credential{
			ID:        id,
			PublicKey: c.PublicKey,
			Transport: transports,
			Flags: webauthn.CredentialFlags{
				UserPresent:    c.Flags.UserPresent,
				UserVerified:   c.Flags.UserVerified,
				BackupEligible: c.Flags.BackupEligible,
				BackupState:    c.Flags.BackupState,
			},
			Authenticator: webauthn.Authenticator{SignCount: c.SignCount},
		})
	}
	return out
}

func randomToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *api) oauthConfig() *oauth2.Config {
	return &oauth2.Config{
		ClientID:     a.authCfg.GithubClientID,
		ClientSecret: a.authCfg.GithubClientSecret,
		RedirectURL:  "http://localhost:" + a.port + "/api/auth/github/callback",
		Scopes:       []string{"read:user"},
		Endpoint:     github.Endpoint,
	}
}

func (a *api) githubStart(w http.ResponseWriter, r *http.Request) {
	if a.authCfg.GithubClientID == "" || a.authCfg.GithubClientSecret == "" {
		a.fail(w, http.StatusNotFound, codeNotFound, "GitHub 登录未配置")
		return
	}
	state, err := randomToken()
	if err != nil {
		a.fail(w, http.StatusInternalServerError, codeInternal, "服务器内部错误")
		return
	}
	setCookie(w, stateCookie, state, int(stateTTL.Seconds()))
	http.Redirect(w, r, a.oauthConfig().AuthCodeURL(state), http.StatusFound)
}

func (a *api) githubCallback(w http.ResponseWriter, r *http.Request) {
	if a.authCfg.GithubClientID == "" || a.authCfg.GithubClientSecret == "" {
		a.fail(w, http.StatusNotFound, codeNotFound, "GitHub 登录未配置")
		return
	}
	cookie, err := r.Cookie(stateCookie)
	if err != nil || cookie.Value == "" || r.URL.Query().Get("state") != cookie.Value {
		a.fail(w, http.StatusBadRequest, codeInvalid, "登录状态校验失败，请重新发起登录")
		return
	}
	setCookie(w, stateCookie, "", -1)

	code := r.URL.Query().Get("code")
	if code == "" {
		a.fail(w, http.StatusBadRequest, codeInvalid, "缺少授权码")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	token, err := a.oauthConfig().Exchange(ctx, code)
	if err != nil {
		a.fail(w, http.StatusBadGateway, codeInternal, "GitHub 授权失败")
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/user", nil)
	if err != nil {
		a.fail(w, http.StatusInternalServerError, codeInternal, "服务器内部错误")
		return
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.fail(w, http.StatusBadGateway, codeInternal, "读取 GitHub 用户信息失败")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		a.fail(w, http.StatusBadGateway, codeInternal, "读取 GitHub 用户信息失败")
		return
	}
	var gu githubUser
	if err := json.NewDecoder(resp.Body).Decode(&gu); err != nil {
		a.fail(w, http.StatusBadGateway, codeInternal, "GitHub 用户信息格式错误")
		return
	}
	if gu.ID == 0 || gu.Login == "" {
		a.fail(w, http.StatusBadGateway, codeInternal, "GitHub 用户信息不完整")
		return
	}
	if a.authCfg.GithubAllowedLogin == "" || gu.Login != a.authCfg.GithubAllowedLogin {
		a.fail(w, http.StatusForbidden, "forbidden", "账号不在白名单内")
		return
	}
	u := &store.User{GithubID: gu.ID, GithubLogin: gu.Login, AvatarURL: gu.AvatarURL}
	if err := a.store.UpsertUser(ctx, u); err != nil {
		a.storeErr(w, err, "upsert user", bson.ObjectID{})
		return
	}
	if err := a.sm.Sign(w, u.ID.Hex()); err != nil {
		a.fail(w, http.StatusInternalServerError, codeInternal, "写入会话失败")
		return
	}
	target := a.authCfg.FrontendURL
	if target == "" {
		target = "/"
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (a *api) sessionInfo(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.sm.Validate(r)
	if !ok {
		a.fail(w, http.StatusUnauthorized, codeUnauth, "未登录")
		return
	}
	id, err := bson.ObjectIDFromHex(uid)
	if err != nil {
		a.fail(w, http.StatusUnauthorized, codeUnauth, "未登录")
		return
	}
	u, err := a.store.GetUser(r.Context(), id)
	if err != nil {
		a.storeErr(w, err, "get user", id)
		return
	}
	creds, err := a.store.ListCredentials(r.Context(), id)
	if err != nil {
		a.storeErr(w, err, "list credentials", id)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"login":       u.GithubLogin,
		"avatarUrl":   u.AvatarURL,
		"hasWebAuthn": len(creds) > 0,
	})
}

func (a *api) logout(w http.ResponseWriter, _ *http.Request) {
	a.sm.Clear(w)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *api) devLogin(w http.ResponseWriter, r *http.Request) {
	if a.authCfg.DevFakeUser == "" {
		a.fail(w, http.StatusNotFound, codeNotFound, "接口不存在")
		return
	}
	u := &store.User{GithubID: -1, GithubLogin: a.authCfg.DevFakeUser}
	if err := a.store.UpsertUser(r.Context(), u); err != nil {
		a.storeErr(w, err, "upsert dev user", bson.ObjectID{})
		return
	}
	if err := a.sm.Sign(w, u.ID.Hex()); err != nil {
		a.fail(w, http.StatusInternalServerError, codeInternal, "写入会话失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "login": u.GithubLogin})
}

// currentUser resolves the signed-in user; registration requires a session.
func (a *api) currentUser(w http.ResponseWriter, r *http.Request) (*store.User, bson.ObjectID, bool) {
	uid, ok := a.sm.Validate(r)
	if !ok {
		a.fail(w, http.StatusUnauthorized, codeUnauth, "未登录")
		return nil, bson.ObjectID{}, false
	}
	id, err := bson.ObjectIDFromHex(uid)
	if err != nil {
		a.fail(w, http.StatusUnauthorized, codeUnauth, "未登录")
		return nil, bson.ObjectID{}, false
	}
	u, err := a.store.GetUser(r.Context(), id)
	if err != nil {
		a.storeErr(w, err, "get user", id)
		return nil, bson.ObjectID{}, false
	}
	return u, id, true
}

func (a *api) registerBegin(w http.ResponseWriter, r *http.Request) {
	if a.wa == nil {
		a.fail(w, http.StatusNotFound, codeNotFound, "WebAuthn 未配置")
		return
	}
	u, id, ok := a.currentUser(w, r)
	if !ok {
		return
	}
	creds, err := a.store.ListCredentials(r.Context(), id)
	if err != nil {
		a.storeErr(w, err, "list credentials", id)
		return
	}
	options, session, err := a.wa.BeginRegistration(newWebauthnUser(u, creds))
	if err != nil {
		a.fail(w, http.StatusInternalServerError, codeInternal, "生成注册选项失败")
		return
	}
	token, err := randomToken()
	if err != nil {
		a.fail(w, http.StatusInternalServerError, codeInternal, "服务器内部错误")
		return
	}
	a.putCeremony(token, *session)
	setCookie(w, ceremonyCookie, token, int(ceremonyTTL.Seconds()))
	writeJSON(w, http.StatusOK, options)
}

func (a *api) registerFinish(w http.ResponseWriter, r *http.Request) {
	if a.wa == nil {
		a.fail(w, http.StatusNotFound, codeNotFound, "WebAuthn 未配置")
		return
	}
	u, id, ok := a.currentUser(w, r)
	if !ok {
		return
	}
	session, ok := a.takeCeremony(w, r)
	if !ok {
		return
	}
	creds, err := a.store.ListCredentials(r.Context(), id)
	if err != nil {
		a.storeErr(w, err, "list credentials", id)
		return
	}
	cred, err := a.wa.FinishRegistration(newWebauthnUser(u, creds), session, r)
	if err != nil {
		a.fail(w, http.StatusBadRequest, codeInvalid, "Windows Hello 验证失败")
		return
	}
	transports := make([]string, 0, len(cred.Transport))
	for _, t := range cred.Transport {
		transports = append(transports, string(t))
	}
	c := &store.Credential{
		UserID:       id,
		CredentialID: base64.RawURLEncoding.EncodeToString(cred.ID),
		PublicKey:    cred.PublicKey,
		SignCount:    cred.Authenticator.SignCount,
		Transports:   transports,
		Flags: store.CredentialFlags{
			UserPresent:    cred.Flags.UserPresent,
			UserVerified:   cred.Flags.UserVerified,
			BackupEligible: cred.Flags.BackupEligible,
			BackupState:    cred.Flags.BackupState,
		},
		CreatedAt: time.Now().UTC(),
	}
	if err := a.store.SaveCredential(r.Context(), c); err != nil {
		a.storeErr(w, err, "save credential", id)
		return
	}
	setCookie(w, ceremonyCookie, "", -1)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// loginBegin accepts an optional "login" query parameter. When absent, the
// single stored user is used (this app is single-user).
func (a *api) loginBegin(w http.ResponseWriter, r *http.Request) {
	if a.wa == nil {
		a.fail(w, http.StatusNotFound, codeNotFound, "WebAuthn 未配置")
		return
	}
	users, err := a.store.ListUsers(r.Context())
	if err != nil {
		a.storeErr(w, err, "list users", bson.ObjectID{})
		return
	}
	login := r.URL.Query().Get("login")
	var u *store.User
	for i := range users {
		if login != "" && users[i].GithubLogin == login {
			u = &users[i]
			break
		}
	}
	if u == nil && login == "" && len(users) == 1 {
		u = &users[0]
	}
	if u == nil {
		a.fail(w, http.StatusBadRequest, codeInvalid, "请先指定要解锁的账号")
		return
	}
	creds, err := a.store.ListCredentials(r.Context(), u.ID)
	if err != nil {
		a.storeErr(w, err, "list credentials", u.ID)
		return
	}
	if len(creds) == 0 {
		a.fail(w, http.StatusBadRequest, codeInvalid, "该账号未绑定 Windows Hello")
		return
	}
	wu := newWebauthnUser(u, creds)
	allowed := make([]protocol.CredentialDescriptor, 0, len(wu.credentials))
	for _, c := range wu.credentials {
		allowed = append(allowed, c.Descriptor())
	}
	options, session, err := a.wa.BeginLogin(wu, webauthn.WithAllowedCredentials(allowed))
	if err != nil {
		a.fail(w, http.StatusInternalServerError, codeInternal, "生成解锁选项失败")
		return
	}
	token, err := randomToken()
	if err != nil {
		a.fail(w, http.StatusInternalServerError, codeInternal, "服务器内部错误")
		return
	}
	a.putCeremony(token, *session)
	setCookie(w, ceremonyCookie, token, int(ceremonyTTL.Seconds()))
	writeJSON(w, http.StatusOK, options)
}

func (a *api) loginFinish(w http.ResponseWriter, r *http.Request) {
	if a.wa == nil {
		a.fail(w, http.StatusNotFound, codeNotFound, "WebAuthn 未配置")
		return
	}
	session, ok := a.takeCeremony(w, r)
	if !ok {
		return
	}
	if len(session.UserID) != len(bson.ObjectID{}) {
		a.fail(w, http.StatusBadRequest, codeInvalid, "解锁会话无效")
		return
	}
	var id bson.ObjectID
	copy(id[:], session.UserID)
	u, err := a.store.GetUser(r.Context(), id)
	if err != nil {
		a.storeErr(w, err, "get user", id)
		return
	}
	creds, err := a.store.ListCredentials(r.Context(), id)
	if err != nil {
		a.storeErr(w, err, "list credentials", id)
		return
	}
	cred, err := a.wa.FinishLogin(newWebauthnUser(u, creds), session, r)
	if err != nil {
		a.fail(w, http.StatusBadRequest, codeInvalid, "Windows Hello 验证失败")
		return
	}
	for i := range creds {
		cid, err := base64.RawURLEncoding.DecodeString(creds[i].CredentialID)
		if err == nil && string(cid) == string(cred.ID) {
			creds[i].SignCount = cred.Authenticator.SignCount
			creds[i].LastUsedAt = time.Now().UTC()
			if err := a.store.SaveCredential(r.Context(), &creds[i]); err != nil {
				a.storeErr(w, err, "save credential", id)
				return
			}
			break
		}
	}
	if err := a.sm.Sign(w, id.Hex()); err != nil {
		a.fail(w, http.StatusInternalServerError, codeInternal, "写入会话失败")
		return
	}
	setCookie(w, ceremonyCookie, "", -1)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *api) deleteCredentials(w http.ResponseWriter, r *http.Request) {
	_, id, ok := a.currentUser(w, r)
	if !ok {
		return
	}
	n, err := a.store.DeleteCredentials(r.Context(), id)
	if err != nil {
		a.storeErr(w, err, "delete credentials", id)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}

func (a *api) putCeremony(token string, session webauthn.SessionData) {
	session.Expires = time.Now().Add(ceremonyTTL)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pending[token] = session
}

func (a *api) takeCeremony(w http.ResponseWriter, r *http.Request) (webauthn.SessionData, bool) {
	cookie, err := r.Cookie(ceremonyCookie)
	if err != nil || cookie.Value == "" {
		a.fail(w, http.StatusBadRequest, codeInvalid, "解锁会话已过期，请重试")
		return webauthn.SessionData{}, false
	}
	a.mu.Lock()
	session, ok := a.pending[cookie.Value]
	delete(a.pending, cookie.Value)
	a.mu.Unlock()
	if !ok || time.Now().After(session.Expires) {
		a.fail(w, http.StatusBadRequest, codeInvalid, "解锁会话已过期，请重试")
		return webauthn.SessionData{}, false
	}
	return session, true
}

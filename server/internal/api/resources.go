package api

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"personal-items/server/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ---- validation ----

var systemEnvs = map[string]bool{"生产": true, "测试": true, "开发": true, "其他": true}
var secretTypes = map[string]bool{"PAT": true, "API Key": true, "其他": true}

type fieldError struct{ msg string }

func (e fieldError) Error() string { return e.msg }

func require(field, v string) error {
	if strings.TrimSpace(v) == "" {
		return fieldError{field + "不能为空"}
	}
	return nil
}

func maxLength(field, v string, n int) error {
	if utf8.RuneCountInString(v) > n {
		return fieldError{field + "长度不能超过 " + strconv.Itoa(n) + " 个字符"}
	}
	return nil
}

func oneOf(field, v string, allowed map[string]bool) error {
	if !allowed[v] {
		return fieldError{field + "取值不合法"}
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

func (a *api) invalid(w http.ResponseWriter, err error) {
	a.fail(w, http.StatusBadRequest, codeInvalid, err.Error())
}

// ---- systems ----

type systemInput struct {
	Name     *string `json:"name"`
	URL      *string `json:"url"`
	Env      *string `json:"env"`
	Category *string `json:"category"`
	Remark   *string `json:"remark"`
}

func (in *systemInput) validate() error {
	if in.Name == nil {
		return fieldError{"名称不能为空"}
	}
	*in.Name = strings.TrimSpace(*in.Name)
	if err := require("名称", *in.Name); err != nil {
		return err
	}
	if err := maxLength("名称", *in.Name, 64); err != nil {
		return err
	}
	if in.URL == nil {
		in.URL = ptr("")
	}
	*in.URL = strings.TrimSpace(*in.URL)
	if err := maxLength("地址", *in.URL, 255); err != nil {
		return err
	}
	if in.Env == nil {
		return fieldError{"环境不能为空"}
	}
	if err := oneOf("环境", *in.Env, systemEnvs); err != nil {
		return err
	}
	if in.Category == nil {
		in.Category = ptr("")
	}
	*in.Category = strings.TrimSpace(*in.Category)
	if err := maxLength("分类", *in.Category, 32); err != nil {
		return err
	}
	if in.Remark == nil {
		in.Remark = ptr("")
	}
	return maxLength("备注", *in.Remark, 500)
}

func (in *systemInput) toSystem(id bson.ObjectID) *store.System {
	return &store.System{ID: id, Name: *in.Name, URL: *in.URL, Env: *in.Env, Category: *in.Category, Remark: *in.Remark}
}

type systemView struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	URL          string    `json:"url"`
	Env          string    `json:"env"`
	Category     string    `json:"category"`
	Remark       string    `json:"remark"`
	AccountCount int64     `json:"accountCount"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func newSystemView(s *store.System, n int64) systemView {
	return systemView{
		ID: s.ID.Hex(), Name: s.Name, URL: s.URL, Env: s.Env, Category: s.Category,
		Remark: s.Remark, AccountCount: n, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

func (a *api) listSystems(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.ListSystems(r.Context(), store.SystemFilter{Keyword: r.URL.Query().Get("keyword")})
	if a.storeErr(w, err, "list_systems", bson.ObjectID{}) {
		return
	}
	out := make([]systemView, 0, len(items))
	for i := range items {
		n, err := a.store.CountAccounts(r.Context(), items[i].ID)
		if a.storeErr(w, err, "count_accounts", items[i].ID) {
			return
		}
		out = append(out, newSystemView(&items[i], n))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) createSystem(w http.ResponseWriter, r *http.Request) {
	var in systemInput
	if !a.decode(w, r, &in) {
		return
	}
	if err := in.validate(); err != nil {
		a.invalid(w, err)
		return
	}
	s := in.toSystem(bson.ObjectID{})
	if err := a.store.CreateSystem(r.Context(), s); a.storeErr(w, err, "create_system", s.ID) {
		return
	}
	writeJSON(w, http.StatusCreated, newSystemView(s, 0))
}

func (a *api) getSystem(w http.ResponseWriter, r *http.Request) {
	id, ok := a.objectID(w, r)
	if !ok {
		return
	}
	s, err := a.store.GetSystem(r.Context(), id)
	if a.storeErr(w, err, "get_system", id) {
		return
	}
	n, err := a.store.CountAccounts(r.Context(), id)
	if a.storeErr(w, err, "count_accounts", id) {
		return
	}
	writeJSON(w, http.StatusOK, newSystemView(s, n))
}

func (a *api) updateSystem(w http.ResponseWriter, r *http.Request) {
	id, ok := a.objectID(w, r)
	if !ok {
		return
	}
	cur, err := a.store.GetSystem(r.Context(), id)
	if a.storeErr(w, err, "get_system", id) {
		return
	}
	var in systemInput
	if !a.decode(w, r, &in) {
		return
	}
	if err := in.validate(); err != nil {
		a.invalid(w, err)
		return
	}
	s := in.toSystem(id)
	s.CreatedAt = cur.CreatedAt
	if err := a.store.UpdateSystem(r.Context(), s); a.storeErr(w, err, "update_system", id) {
		return
	}
	n, err := a.store.CountAccounts(r.Context(), id)
	if a.storeErr(w, err, "count_accounts", id) {
		return
	}
	writeJSON(w, http.StatusOK, newSystemView(s, n))
}

func (a *api) deleteSystem(w http.ResponseWriter, r *http.Request) {
	id, ok := a.objectID(w, r)
	if !ok {
		return
	}
	if _, err := a.store.GetSystem(r.Context(), id); a.storeErr(w, err, "delete_system", id) {
		return
	}
	n, err := a.store.CountAccounts(r.Context(), id)
	if a.storeErr(w, err, "count_accounts", id) {
		return
	}
	cascade := r.URL.Query().Get("cascade") == "1"
	if n > 0 && !cascade {
		a.fail(w, http.StatusConflict, codeConflict, "该系统下还有账号，请先删除账号或选择连带删除")
		return
	}
	if err := a.store.DeleteSystem(r.Context(), id, cascade); a.storeErr(w, err, "delete_system", id) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- accounts ----

type accountInput struct {
	SystemID *string `json:"systemId"`
	Username *string `json:"username"`
	Password *string `json:"password"`
	Remark   *string `json:"remark"`
	Favorite *bool   `json:"favorite"`
}

func (in *accountInput) remark() string {
	if in.Remark == nil {
		return ""
	}
	return *in.Remark
}

// parseSystemID validates an ObjectID hex string. Empty is allowed unless required.
func parseSystemID(raw string, required bool) (bson.ObjectID, error) {
	if strings.TrimSpace(raw) == "" {
		if required {
			return bson.ObjectID{}, fieldError{"所属系统不能为空"}
		}
		return bson.ObjectID{}, nil
	}
	id, err := bson.ObjectIDFromHex(raw)
	if err != nil {
		return bson.ObjectID{}, fieldError{"所属系统 id 格式不正确"}
	}
	return id, nil
}

// validate returns the normalised fields; password is validated but kept as-is.
// hasSys reports whether a system link was supplied (accounts always require one).
func (in *accountInput) validate() (sysID bson.ObjectID, hasSys bool, username, password string, err error) {
	if in.SystemID == nil {
		return sysID, false, "", "", fieldError{"所属系统不能为空"}
	}
	if sysID, err = parseSystemID(*in.SystemID, true); err != nil {
		return sysID, false, "", "", err
	}
	hasSys = true
	if in.Username == nil {
		return sysID, true, "", "", fieldError{"用户名不能为空"}
	}
	username = strings.TrimSpace(*in.Username)
	if err = require("用户名", username); err != nil {
		return sysID, true, "", "", err
	}
	if err = maxLength("用户名", username, 128); err != nil {
		return sysID, true, "", "", err
	}
	password = ""
	if in.Password != nil {
		password = *in.Password
	}
	if err = maxLength("备注", in.remark(), 500); err != nil {
		return sysID, true, "", "", err
	}
	return sysID, true, username, password, nil
}

// existingSystem verifies a system referenced in the request body exists.
// hasSys=false means no link was supplied. A missing reference is a 400
// (field-level validation of the payload), not a 404 (which is reserved
// for resources addressed by the URL).
func (a *api) existingSystem(w http.ResponseWriter, r *http.Request, id bson.ObjectID, hasSys bool) bool {
	if !hasSys {
		return true
	}
	if _, err := a.store.GetSystem(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			a.fail(w, http.StatusBadRequest, codeInvalid, "所属系统不存在")
			return false
		}
		a.storeErr(w, err, "get_system", id)
		return false
	}
	return true
}

type accountView struct {
	ID        string    `json:"id"`
	SystemID  string    `json:"systemId"`
	Username  string    `json:"username"`
	Password  string    `json:"password"`
	HasValue  bool      `json:"hasValue"`
	Remark    string    `json:"remark"`
	Favorite  bool      `json:"favorite"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// newAccountView never exposes PasswordEnc; it is replaced by the mask.
func newAccountView(ac *store.Account) accountView {
	return accountView{
		ID: ac.ID.Hex(), SystemID: ac.SystemID.Hex(), Username: ac.Username,
		Password: mask, HasValue: ac.PasswordEnc != "",
		Remark: ac.Remark, Favorite: ac.Favorite, CreatedAt: ac.CreatedAt, UpdatedAt: ac.UpdatedAt,
	}
}

func (a *api) listAccounts(w http.ResponseWriter, r *http.Request) {
	id, ok := a.objectID(w, r)
	if !ok {
		return
	}
	if _, err := a.store.GetSystem(r.Context(), id); a.storeErr(w, err, "get_system", id) {
		return
	}
	items, err := a.store.ListAccounts(r.Context(), id)
	if a.storeErr(w, err, "list_accounts", id) {
		return
	}
	out := make([]accountView, 0, len(items))
	for i := range items {
		out = append(out, newAccountView(&items[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) createAccount(w http.ResponseWriter, r *http.Request) {
	var in accountInput
	if !a.decode(w, r, &in) {
		return
	}
	sysID, hasSys, username, password, err := in.validate()
	if err != nil {
		a.invalid(w, err)
		return
	}
	if password == "" {
		a.fail(w, http.StatusBadRequest, codeInvalid, "密码不能为空")
		return
	}
	enc, err := a.cipher.Encrypt(password)
	if err != nil {
		a.cryptoErr(w, "encrypt account password", bson.ObjectID{}, err, "服务器内部错误")
		return
	}
	if !a.existingSystem(w, r, sysID, hasSys) {
		return
	}
	ac := &store.Account{
		SystemID: sysID, Username: username, PasswordEnc: enc,
		Remark: in.remark(), Favorite: in.Favorite != nil && *in.Favorite,
	}
	if err := a.store.CreateAccount(r.Context(), ac); a.storeErr(w, err, "create_account", ac.ID) {
		return
	}
	writeJSON(w, http.StatusCreated, newAccountView(ac))
}

// cryptoErr logs operation and id only, never the plaintext involved, then
// answers 500 with msg.
func (a *api) cryptoErr(w http.ResponseWriter, op string, id bson.ObjectID, err error, msg string) {
	log.Printf("crypto %s id=%s failed", op, id.Hex())
	a.fail(w, http.StatusInternalServerError, codeInternal, msg)
}

// msgDecryptFailed is the user-facing hint required by spec §9 when the
// ciphertext cannot be decrypted (MASTER_KEY changed or data tampered).
const msgDecryptFailed = "密钥不匹配，无法解密"

func (a *api) updateAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := a.objectID(w, r)
	if !ok {
		return
	}
	cur, err := a.store.GetAccount(r.Context(), id)
	if a.storeErr(w, err, "get_account", id) {
		return
	}
	var in accountInput
	if !a.decode(w, r, &in) {
		return
	}
	sysID, hasSys, username, password, err := in.validate()
	if err != nil {
		a.invalid(w, err)
		return
	}
	// Empty password means "keep the existing ciphertext".
	if password != "" {
		enc, err := a.cipher.Encrypt(password)
		if err != nil {
			a.cryptoErr(w, "encrypt account password", id, err, "服务器内部错误")
			return
		}
		cur.PasswordEnc = enc
	}
	if !a.existingSystem(w, r, sysID, hasSys) {
		return
	}
	cur.SystemID, cur.Username, cur.Remark = sysID, username, in.remark()
	cur.Favorite = in.Favorite != nil && *in.Favorite
	if err := a.store.UpdateAccount(r.Context(), cur); a.storeErr(w, err, "update_account", id) {
		return
	}
	writeJSON(w, http.StatusOK, newAccountView(cur))
}

func (a *api) deleteAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := a.objectID(w, r)
	if !ok {
		return
	}
	if err := a.store.DeleteAccount(r.Context(), id); a.storeErr(w, err, "delete_account", id) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) revealAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := a.objectID(w, r)
	if !ok {
		return
	}
	ac, err := a.store.GetAccount(r.Context(), id)
	if a.storeErr(w, err, "get_account", id) {
		return
	}
	plain, err := a.cipher.Decrypt(ac.PasswordEnc)
	if err != nil {
		a.cryptoErr(w, "decrypt account password", id, err, msgDecryptFailed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": ac.ID.Hex(), "password": plain})
}

// ---- secrets ----

type secretInput struct {
	Name      *string `json:"name"`
	Type      *string `json:"type"`
	Service   *string `json:"service"`
	SystemID  *string `json:"systemId"`
	Value     *string `json:"value"`
	ExpiresAt *string `json:"expiresAt"`
	Remark    *string `json:"remark"`
}

func (in *secretInput) remark() string {
	if in.Remark == nil {
		return ""
	}
	return *in.Remark
}

// validate returns normalised fields. expiresAt is nil when absent/empty;
// hasSys reports whether a system link was supplied (optional for secrets).
func (in *secretInput) validate() (sysID bson.ObjectID, hasSys bool, expiresAt *time.Time, value string, err error) {
	if in.Name == nil {
		return sysID, false, nil, "", fieldError{"名称不能为空"}
	}
	*in.Name = strings.TrimSpace(*in.Name)
	if err = require("名称", *in.Name); err != nil {
		return sysID, false, nil, "", err
	}
	if err = maxLength("名称", *in.Name, 64); err != nil {
		return sysID, false, nil, "", err
	}
	if in.Type == nil {
		return sysID, false, nil, "", fieldError{"类型不能为空"}
	}
	if err = oneOf("类型", *in.Type, secretTypes); err != nil {
		return sysID, false, nil, "", err
	}
	if in.Service == nil {
		in.Service = ptr("")
	}
	*in.Service = strings.TrimSpace(*in.Service)
	if err = maxLength("服务", *in.Service, 64); err != nil {
		return sysID, false, nil, "", err
	}
	rawSys := ""
	if in.SystemID != nil {
		rawSys = *in.SystemID
	}
	hasSys = strings.TrimSpace(rawSys) != ""
	if sysID, err = parseSystemID(rawSys, false); err != nil {
		return sysID, false, nil, "", err
	}
	if in.Value != nil {
		value = *in.Value
	}
	rawExp := ""
	if in.ExpiresAt != nil {
		rawExp = strings.TrimSpace(*in.ExpiresAt)
	}
	if rawExp != "" {
		t, perr := time.Parse(time.RFC3339, rawExp)
		if perr != nil {
			return sysID, hasSys, nil, "", fieldError{"到期时间格式不正确，需为 RFC3339"}
		}
		expiresAt = &t
	}
	if err = maxLength("备注", in.remark(), 500); err != nil {
		return sysID, hasSys, nil, "", err
	}
	return sysID, hasSys, expiresAt, value, nil
}

type secretView struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Type         string     `json:"type"`
	Service      string     `json:"service"`
	SystemID     string     `json:"systemId,omitempty"`
	Value        string     `json:"value"`
	HasValue     bool       `json:"hasValue"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	Remark       string     `json:"remark"`
	Expired      bool       `json:"expired"`
	ExpiringSoon bool       `json:"expiringSoon"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// expiringSoonWindow is the "expiring" horizon: 30 days.
const expiringSoonWindow = 30 * 24 * time.Hour

func newSecretView(s *store.Secret, now time.Time) secretView {
	v := secretView{
		ID: s.ID.Hex(), Name: s.Name, Type: s.Type, Service: s.Service,
		Value: mask, HasValue: s.ValueEnc != "",
		ExpiresAt: s.ExpiresAt, Remark: s.Remark, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
	if !s.SystemID.IsZero() {
		v.SystemID = s.SystemID.Hex()
	}
	if s.ExpiresAt != nil {
		v.Expired = s.ExpiresAt.Before(now)
		v.ExpiringSoon = !v.Expired && s.ExpiresAt.Before(now.Add(expiringSoonWindow))
	}
	return v
}

func (a *api) listSecrets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	expiring := 0
	if raw := q.Get("expiring"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			a.fail(w, http.StatusBadRequest, codeInvalid, "expiring 需为非负整数天数")
			return
		}
		expiring = n
	}
	items, err := a.store.ListSecrets(r.Context(), store.SecretFilter{
		Keyword: q.Get("keyword"), Type: q.Get("type"), Expiring: expiring,
	})
	if a.storeErr(w, err, "list_secrets", bson.ObjectID{}) {
		return
	}
	now := time.Now()
	out := make([]secretView, 0, len(items))
	for i := range items {
		out = append(out, newSecretView(&items[i], now))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) createSecret(w http.ResponseWriter, r *http.Request) {
	var in secretInput
	if !a.decode(w, r, &in) {
		return
	}
	sysID, hasSys, expiresAt, value, err := in.validate()
	if err != nil {
		a.invalid(w, err)
		return
	}
	if value == "" {
		a.fail(w, http.StatusBadRequest, codeInvalid, "令牌不能为空")
		return
	}
	enc, err := a.cipher.Encrypt(value)
	if err != nil {
		a.cryptoErr(w, "encrypt secret value", bson.ObjectID{}, err, "服务器内部错误")
		return
	}
	if !a.existingSystem(w, r, sysID, hasSys) {
		return
	}
	s := &store.Secret{
		Name: *in.Name, Type: *in.Type, Service: *in.Service, SystemID: sysID,
		ValueEnc: enc, ExpiresAt: expiresAt, Remark: in.remark(),
	}
	if err := a.store.CreateSecret(r.Context(), s); a.storeErr(w, err, "create_secret", s.ID) {
		return
	}
	writeJSON(w, http.StatusCreated, newSecretView(s, time.Now()))
}

func (a *api) updateSecret(w http.ResponseWriter, r *http.Request) {
	id, ok := a.objectID(w, r)
	if !ok {
		return
	}
	cur, err := a.store.GetSecret(r.Context(), id)
	if a.storeErr(w, err, "get_secret", id) {
		return
	}
	var in secretInput
	if !a.decode(w, r, &in) {
		return
	}
	sysID, hasSys, expiresAt, value, err := in.validate()
	if err != nil {
		a.invalid(w, err)
		return
	}
	// Empty value means "keep the existing ciphertext".
	if value != "" {
		enc, err := a.cipher.Encrypt(value)
		if err != nil {
			a.cryptoErr(w, "encrypt secret value", id, err, "服务器内部错误")
			return
		}
		cur.ValueEnc = enc
	}
	if !a.existingSystem(w, r, sysID, hasSys) {
		return
	}
	cur.Name, cur.Type, cur.Service = *in.Name, *in.Type, *in.Service
	cur.SystemID, cur.ExpiresAt, cur.Remark = sysID, expiresAt, in.remark()
	if err := a.store.UpdateSecret(r.Context(), cur); a.storeErr(w, err, "update_secret", id) {
		return
	}
	writeJSON(w, http.StatusOK, newSecretView(cur, time.Now()))
}

func (a *api) deleteSecret(w http.ResponseWriter, r *http.Request) {
	id, ok := a.objectID(w, r)
	if !ok {
		return
	}
	if err := a.store.DeleteSecret(r.Context(), id); a.storeErr(w, err, "delete_secret", id) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) revealSecret(w http.ResponseWriter, r *http.Request) {
	id, ok := a.objectID(w, r)
	if !ok {
		return
	}
	s, err := a.store.GetSecret(r.Context(), id)
	if a.storeErr(w, err, "get_secret", id) {
		return
	}
	plain, err := a.cipher.Decrypt(s.ValueEnc)
	if err != nil {
		a.cryptoErr(w, "decrypt secret value", id, err, msgDecryptFailed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": s.ID.Hex(), "value": plain})
}

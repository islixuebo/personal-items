package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Fake is an in-memory Store for handler tests. It mirrors the semantics the
// handlers rely on: ErrNotFound, system existence checks and list filters.
type Fake struct {
	Systems     map[bson.ObjectID]*System
	Accounts    map[bson.ObjectID]*Account
	Secrets     map[bson.ObjectID]*Secret
	Users       map[bson.ObjectID]*User
	Credentials map[bson.ObjectID]*Credential

	// DeleteAccountsErr injects a failure to verify cascade ordering.
	DeleteAccountsErr error
}

// NewFake returns an empty Fake.
func NewFake() *Fake {
	return &Fake{
		Systems:     map[bson.ObjectID]*System{},
		Accounts:    map[bson.ObjectID]*Account{},
		Secrets:     map[bson.ObjectID]*Secret{},
		Users:       map[bson.ObjectID]*User{},
		Credentials: map[bson.ObjectID]*Credential{},
	}
}

func now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

func (f *Fake) ListSystems(_ context.Context, flt SystemFilter) ([]System, error) {
	out := []System{}
	for _, s := range f.Systems {
		if flt.Keyword != "" && !strings.Contains(strings.ToLower(s.Name), strings.ToLower(flt.Keyword)) {
			continue
		}
		out = append(out, *s)
	}
	return out, nil
}

func (f *Fake) CreateSystem(_ context.Context, s *System) error {
	if s.ID.IsZero() {
		s.ID = bson.NewObjectID()
	}
	s.CreatedAt, s.UpdatedAt = now(), now()
	cp := *s
	f.Systems[s.ID] = &cp
	return nil
}

func (f *Fake) UpdateSystem(_ context.Context, s *System) error {
	cur, ok := f.Systems[s.ID]
	if !ok {
		return ErrNotFound
	}
	cp := *s
	cp.CreatedAt, cp.UpdatedAt = cur.CreatedAt, now()
	f.Systems[s.ID] = &cp
	return nil
}

func (f *Fake) DeleteSystem(_ context.Context, id bson.ObjectID, cascade bool) error {
	if _, ok := f.Systems[id]; !ok {
		return ErrNotFound
	}
	if cascade {
		if err := f.DeleteAccountsBySystem(context.Background(), id); err != nil {
			return err
		}
	}
	delete(f.Systems, id)
	return nil
}

func (f *Fake) DeleteAccountsBySystem(_ context.Context, systemID bson.ObjectID) error {
	if f.DeleteAccountsErr != nil {
		return f.DeleteAccountsErr
	}
	for aid, a := range f.Accounts {
		if a.SystemID == systemID {
			delete(f.Accounts, aid)
		}
	}
	return nil
}

func (f *Fake) GetSystem(_ context.Context, id bson.ObjectID) (*System, error) {
	s, ok := f.Systems[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *s
	return &cp, nil
}

func (f *Fake) CountAccounts(_ context.Context, systemID bson.ObjectID) (int64, error) {
	var n int64
	for _, a := range f.Accounts {
		if a.SystemID == systemID {
			n++
		}
	}
	return n, nil
}

func (f *Fake) ListAccounts(_ context.Context, systemID bson.ObjectID) ([]Account, error) {
	out := []Account{}
	for _, a := range f.Accounts {
		if a.SystemID == systemID {
			out = append(out, *a)
		}
	}
	return out, nil
}

func (f *Fake) CreateAccount(_ context.Context, a *Account) error {
	if a.ID.IsZero() {
		a.ID = bson.NewObjectID()
	}
	a.CreatedAt, a.UpdatedAt = now(), now()
	cp := *a
	f.Accounts[a.ID] = &cp
	return nil
}

func (f *Fake) UpdateAccount(_ context.Context, a *Account) error {
	cur, ok := f.Accounts[a.ID]
	if !ok {
		return ErrNotFound
	}
	cp := *a
	cp.CreatedAt, cp.UpdatedAt = cur.CreatedAt, now()
	f.Accounts[a.ID] = &cp
	return nil
}

func (f *Fake) DeleteAccount(_ context.Context, id bson.ObjectID) error {
	if _, ok := f.Accounts[id]; !ok {
		return ErrNotFound
	}
	delete(f.Accounts, id)
	return nil
}

func (f *Fake) GetAccount(_ context.Context, id bson.ObjectID) (*Account, error) {
	a, ok := f.Accounts[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *a
	return &cp, nil
}

func (f *Fake) ListSecrets(_ context.Context, flt SecretFilter) ([]Secret, error) {
	ref := flt.Now
	if ref.IsZero() {
		ref = time.Now()
	}
	out := []Secret{}
	for _, s := range f.Secrets {
		if flt.Keyword != "" && !strings.Contains(strings.ToLower(s.Name), strings.ToLower(flt.Keyword)) {
			continue
		}
		if flt.Type != "" && s.Type != flt.Type {
			continue
		}
		if flt.Expiring > 0 && (s.ExpiresAt == nil || s.ExpiresAt.After(ref.Add(time.Duration(flt.Expiring)*24*time.Hour))) {
			continue
		}
		out = append(out, *s)
	}
	return out, nil
}

func (f *Fake) CreateSecret(_ context.Context, s *Secret) error {
	if s.ID.IsZero() {
		s.ID = bson.NewObjectID()
	}
	s.CreatedAt, s.UpdatedAt = now(), now()
	cp := *s
	f.Secrets[s.ID] = &cp
	return nil
}

func (f *Fake) UpdateSecret(_ context.Context, s *Secret) error {
	cur, ok := f.Secrets[s.ID]
	if !ok {
		return ErrNotFound
	}
	cp := *s
	cp.CreatedAt, cp.UpdatedAt = cur.CreatedAt, now()
	f.Secrets[s.ID] = &cp
	return nil
}

func (f *Fake) DeleteSecret(_ context.Context, id bson.ObjectID) error {
	if _, ok := f.Secrets[id]; !ok {
		return ErrNotFound
	}
	delete(f.Secrets, id)
	return nil
}

func (f *Fake) GetSecret(_ context.Context, id bson.ObjectID) (*Secret, error) {
	s, ok := f.Secrets[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *s
	return &cp, nil
}

// ---- users & webauthn credentials ----

func (f *Fake) UpsertUser(_ context.Context, u *User) error {
	for _, cur := range f.Users {
		if cur.GithubID == u.GithubID {
			cur.GithubLogin, cur.AvatarURL, cur.UpdatedAt = u.GithubLogin, u.AvatarURL, now()
			u.ID, u.CreatedAt, u.UpdatedAt = cur.ID, cur.CreatedAt, cur.UpdatedAt
			return nil
		}
	}
	u.ID = bson.NewObjectID()
	u.CreatedAt, u.UpdatedAt = now(), now()
	cp := *u
	f.Users[u.ID] = &cp
	return nil
}

func (f *Fake) GetUser(_ context.Context, id bson.ObjectID) (*User, error) {
	u, ok := f.Users[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (f *Fake) ListUsers(_ context.Context) ([]User, error) {
	out := []User{}
	for _, u := range f.Users {
		out = append(out, *u)
	}
	// deterministic order (Mongo sorts by createdAt)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (f *Fake) SaveCredential(_ context.Context, c *Credential) error {
	var cur *Credential
	if !c.ID.IsZero() {
		cur = f.Credentials[c.ID]
	} else {
		for _, k := range f.Credentials {
			if k.CredentialID == c.CredentialID {
				cur = k
				break
			}
		}
	}
	if cur == nil {
		c.ID = bson.NewObjectID()
		c.CreatedAt = now()
	}
	c.LastUsedAt = now()
	cp := *c
	f.Credentials[c.ID] = &cp
	return nil
}

func (f *Fake) ListCredentials(_ context.Context, userID bson.ObjectID) ([]Credential, error) {
	out := []Credential{}
	for _, c := range f.Credentials {
		if c.UserID == userID {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (f *Fake) DeleteCredentials(_ context.Context, userID bson.ObjectID) (int64, error) {
	var n int64
	for id, c := range f.Credentials {
		if c.UserID == userID {
			delete(f.Credentials, id)
			n++
		}
	}
	return n, nil
}

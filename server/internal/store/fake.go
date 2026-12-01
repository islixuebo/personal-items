package store

import (
	"context"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Fake is an in-memory Store for handler tests. It mirrors the semantics the
// handlers rely on: ErrNotFound, system existence checks and list filters.
type Fake struct {
	Systems  map[bson.ObjectID]*System
	Accounts map[bson.ObjectID]*Account
	Secrets  map[bson.ObjectID]*Secret
}

// NewFake returns an empty Fake.
func NewFake() *Fake {
	return &Fake{
		Systems:  map[bson.ObjectID]*System{},
		Accounts: map[bson.ObjectID]*Account{},
		Secrets:  map[bson.ObjectID]*Secret{},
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
	delete(f.Systems, id)
	if cascade {
		return f.DeleteAccountsBySystem(context.Background(), id)
	}
	return nil
}

func (f *Fake) DeleteAccountsBySystem(_ context.Context, systemID bson.ObjectID) error {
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

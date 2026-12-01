// Package store defines the persistence contract for systems, accounts and
// secrets together with the in-memory fake used by handler tests.
package store

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ErrNotFound is returned when a document does not exist.
var ErrNotFound = errors.New("store: not found")

// System is a login target the user records (name, URL, environment...).
type System struct {
	ID        bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Name      string        `bson:"name" json:"name"`
	URL       string        `bson:"url" json:"url"`
	Env       string        `bson:"env" json:"env"`
	Category  string        `bson:"category" json:"category"`
	Remark    string        `bson:"remark" json:"remark"`
	CreatedAt time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt time.Time     `bson:"updatedAt" json:"updatedAt"`
}

// Account belongs to exactly one System; PasswordEnc holds ciphertext.
type Account struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	SystemID    bson.ObjectID `bson:"systemId" json:"systemId"`
	Username    string        `bson:"username" json:"username"`
	PasswordEnc string        `bson:"passwordEnc" json:"-"`
	Remark      string        `bson:"remark" json:"remark"`
	Favorite    bool          `bson:"favorite" json:"favorite"`
	CreatedAt   time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt   time.Time     `bson:"updatedAt" json:"updatedAt"`
}

// Secret is a PAT / API key, optionally linked to a System.
type Secret struct {
	ID        bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Name      string        `bson:"name" json:"name"`
	Type      string        `bson:"type" json:"type"`
	Service   string        `bson:"service" json:"service"`
	SystemID  bson.ObjectID `bson:"systemId,omitempty" json:"systemId,omitempty"`
	ValueEnc  string        `bson:"valueEnc" json:"-"`
	ExpiresAt *time.Time    `bson:"expiresAt,omitempty" json:"expiresAt,omitempty"`
	Remark    string        `bson:"remark" json:"remark"`
	CreatedAt time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt time.Time     `bson:"updatedAt" json:"updatedAt"`
}

// SystemFilter narrows ListSystems. Empty keyword matches everything.
type SystemFilter struct {
	Keyword string
}

// SecretFilter narrows ListSecrets. Expiring > 0 keeps secrets that expire
// within that many days. Zero fields are ignored.
type SecretFilter struct {
	Keyword  string
	Type     string
	Expiring int
	Now      time.Time // reference for Expiring; zero means time.Now()
}

// Store is the persistence contract consumed by HTTP handlers.
type Store interface {
	ListSystems(ctx context.Context, f SystemFilter) ([]System, error)
	CreateSystem(ctx context.Context, s *System) error
	UpdateSystem(ctx context.Context, s *System) error
	// DeleteSystem removes the system. With cascade it also removes all of
	// its accounts; without cascade the caller must have checked for accounts.
	DeleteSystem(ctx context.Context, id bson.ObjectID, cascade bool) error
	GetSystem(ctx context.Context, id bson.ObjectID) (*System, error)
	CountAccounts(ctx context.Context, systemID bson.ObjectID) (int64, error)
	DeleteAccountsBySystem(ctx context.Context, systemID bson.ObjectID) error

	ListAccounts(ctx context.Context, systemID bson.ObjectID) ([]Account, error)
	CreateAccount(ctx context.Context, a *Account) error
	UpdateAccount(ctx context.Context, a *Account) error
	DeleteAccount(ctx context.Context, id bson.ObjectID) error
	GetAccount(ctx context.Context, id bson.ObjectID) (*Account, error)

	ListSecrets(ctx context.Context, f SecretFilter) ([]Secret, error)
	CreateSecret(ctx context.Context, s *Secret) error
	UpdateSecret(ctx context.Context, s *Secret) error
	DeleteSecret(ctx context.Context, id bson.ObjectID) error
	GetSecret(ctx context.Context, id bson.ObjectID) (*Secret, error)
}

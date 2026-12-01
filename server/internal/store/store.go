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

// User is the GitHub-authenticated account. The app is single-user, but rows
// are keyed by githubId so a re-login refreshes login/avatar instead of
// inserting a duplicate.
type User struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	GithubID    int64         `bson:"githubId" json:"githubId"`
	GithubLogin string        `bson:"githubLogin" json:"login"`
	AvatarURL   string        `bson:"avatarUrl" json:"avatarUrl"`
	CreatedAt   time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt   time.Time     `bson:"updatedAt" json:"updatedAt"`
}

// CredentialFlags are the WebAuthn authenticator flags captured at
// registration. BackupEligible must persist because the library rejects a
// later assertion whose BE flag differs from the stored one.
type CredentialFlags struct {
	UserPresent    bool `bson:"userPresent" json:"-"`
	UserVerified   bool `bson:"userVerified" json:"-"`
	BackupEligible bool `bson:"backupEligible" json:"-"`
	BackupState    bool `bson:"backupState" json:"-"`
}

// Credential is a WebAuthn public key credential (Windows Hello) bound to a user.
type Credential struct {
	ID           bson.ObjectID   `bson:"_id,omitempty" json:"id"`
	UserID       bson.ObjectID   `bson:"userId" json:"userId"`
	CredentialID string          `bson:"credentialId" json:"credentialId"` // base64url of the raw credential id
	PublicKey    []byte          `bson:"publicKey" json:"-"`               // COSE public key
	SignCount    uint32          `bson:"signCount" json:"-"`
	Transports   []string        `bson:"transports" json:"transports"`
	Flags        CredentialFlags `bson:"flags" json:"-"`
	CreatedAt    time.Time       `bson:"createdAt" json:"createdAt"`
	LastUsedAt   time.Time       `bson:"lastUsedAt" json:"lastUsedAt"`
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

	// UpsertUser inserts u keyed by githubId or refreshes login/avatar of the
	// existing row; u.ID (and timestamps) are filled in from the stored row.
	UpsertUser(ctx context.Context, u *User) error
	GetUser(ctx context.Context, id bson.ObjectID) (*User, error)
	ListUsers(ctx context.Context) ([]User, error)

	// SaveCredential inserts c (new _id) or, when c.CredentialID already exists,
	// updates that row in place (signCount, transports, lastUsedAt).
	SaveCredential(ctx context.Context, c *Credential) error
	ListCredentials(ctx context.Context, userID bson.ObjectID) ([]Credential, error)
	// DeleteCredentials removes every credential of the user and returns how many.
	DeleteCredentials(ctx context.Context, userID bson.ObjectID) (int64, error)
}

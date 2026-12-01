package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	collSystems     = "systems"
	collAccounts    = "accounts"
	collSecrets     = "secrets"
	collUsers       = "users"
	collCredentials = "webauthn_credentials"
)

// Mongo is the MongoDB-backed Store.
type Mongo struct {
	db *mongo.Database
}

// NewMongo connects to uri and selects db. It pings once so a bad URI fails
// fast at startup. Call EnsureIndexes afterwards.
func NewMongo(ctx context.Context, uri, db string) (*Mongo, error) {
	cli, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		return nil, err
	}
	if err := cli.Ping(ctx, nil); err != nil {
		return nil, err
	}
	return &Mongo{db: cli.Database(db)}, nil
}

// EnsureIndexes creates the startup indexes (idempotent):
// users.githubId unique, accounts.systemId, secrets.type, secrets.expiresAt,
// webauthn_credentials.credentialId unique, webauthn_credentials.userId.
func (m *Mongo) EnsureIndexes(ctx context.Context) error {
	type spec struct {
		coll string
		keys bson.D
		opts *options.IndexOptionsBuilder
	}
	for _, s := range []spec{
		{collUsers, bson.D{{Key: "githubId", Value: 1}}, options.Index().SetUnique(true)},
		{collAccounts, bson.D{{Key: "systemId", Value: 1}}, nil},
		{collSecrets, bson.D{{Key: "type", Value: 1}}, nil},
		{collSecrets, bson.D{{Key: "expiresAt", Value: 1}}, nil},
		{collCredentials, bson.D{{Key: "credentialId", Value: 1}}, options.Index().SetUnique(true)},
		{collCredentials, bson.D{{Key: "userId", Value: 1}}, nil},
	} {
		if _, err := m.db.Collection(s.coll).Indexes().CreateOne(ctx, mongo.IndexModel{Keys: s.keys, Options: s.opts}); err != nil {
			return err
		}
	}
	return nil
}

func nowUTC() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

// regexpQuote escapes regex metacharacters so user keywords match literally.
func regexpQuote(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`\.+*?()|[]{}^$`, r) {
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// containsRegex is a case-insensitive "contains" matcher, or nil for "".
func containsRegex(kw string) bson.M {
	if kw == "" {
		return nil
	}
	return bson.M{"$regex": regexpQuote(kw), "$options": "i"}
}

func (m *Mongo) systems() *mongo.Collection     { return m.db.Collection(collSystems) }
func (m *Mongo) accounts() *mongo.Collection    { return m.db.Collection(collAccounts) }
func (m *Mongo) secrets() *mongo.Collection     { return m.db.Collection(collSecrets) }
func (m *Mongo) users() *mongo.Collection       { return m.db.Collection(collUsers) }
func (m *Mongo) credentials() *mongo.Collection { return m.db.Collection(collCredentials) }

// ---- systems ----

func (m *Mongo) ListSystems(ctx context.Context, f SystemFilter) ([]System, error) {
	filter := bson.M{}
	if re := containsRegex(f.Keyword); re != nil {
		filter["name"] = re
	}
	cur, err := m.systems().Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []System{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (m *Mongo) CreateSystem(ctx context.Context, s *System) error {
	s.ID = bson.NewObjectID()
	s.CreatedAt, s.UpdatedAt = nowUTC(), nowUTC()
	_, err := m.systems().InsertOne(ctx, s)
	return err
}

func (m *Mongo) UpdateSystem(ctx context.Context, s *System) error {
	s.UpdatedAt = nowUTC()
	res, err := m.systems().UpdateOne(ctx, bson.M{"_id": s.ID}, bson.M{"$set": bson.M{
		"name": s.Name, "url": s.URL, "env": s.Env, "category": s.Category, "remark": s.Remark, "updatedAt": s.UpdatedAt,
	}})
	if err != nil {
		return err
	}
	return matched(res.MatchedCount)
}

func (m *Mongo) DeleteSystem(ctx context.Context, id bson.ObjectID, cascade bool) error {
	if _, err := m.GetSystem(ctx, id); err != nil {
		return err
	}
	if cascade {
		// Delete children first: if this fails the system stays intact and the
		// client can retry. Deleting the parent first would orphan accounts.
		if err := m.DeleteAccountsBySystem(ctx, id); err != nil {
			return err
		}
	}
	res, err := m.systems().DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	return matched(res.DeletedCount)
}

func (m *Mongo) GetSystem(ctx context.Context, id bson.ObjectID) (*System, error) {
	var s System
	if err := m.systems().FindOne(ctx, bson.M{"_id": id}).Decode(&s); err != nil {
		return nil, mapErr(err)
	}
	return &s, nil
}

func (m *Mongo) CountAccounts(ctx context.Context, systemID bson.ObjectID) (int64, error) {
	return m.accounts().CountDocuments(ctx, bson.M{"systemId": systemID})
}

func (m *Mongo) DeleteAccountsBySystem(ctx context.Context, systemID bson.ObjectID) error {
	_, err := m.accounts().DeleteMany(ctx, bson.M{"systemId": systemID})
	return err
}

// ---- accounts ----

func (m *Mongo) ListAccounts(ctx context.Context, systemID bson.ObjectID) ([]Account, error) {
	cur, err := m.accounts().Find(ctx, bson.M{"systemId": systemID},
		options.Find().SetSort(bson.D{{Key: "favorite", Value: -1}, {Key: "username", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []Account{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (m *Mongo) CreateAccount(ctx context.Context, a *Account) error {
	a.ID = bson.NewObjectID()
	a.CreatedAt, a.UpdatedAt = nowUTC(), nowUTC()
	_, err := m.accounts().InsertOne(ctx, a)
	return err
}

func (m *Mongo) UpdateAccount(ctx context.Context, a *Account) error {
	a.UpdatedAt = nowUTC()
	res, err := m.accounts().UpdateOne(ctx, bson.M{"_id": a.ID}, bson.M{"$set": bson.M{
		"systemId": a.SystemID, "username": a.Username, "passwordEnc": a.PasswordEnc,
		"remark": a.Remark, "favorite": a.Favorite, "updatedAt": a.UpdatedAt,
	}})
	if err != nil {
		return err
	}
	return matched(res.MatchedCount)
}

func (m *Mongo) DeleteAccount(ctx context.Context, id bson.ObjectID) error {
	res, err := m.accounts().DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	return matched(res.DeletedCount)
}

func (m *Mongo) GetAccount(ctx context.Context, id bson.ObjectID) (*Account, error) {
	var a Account
	if err := m.accounts().FindOne(ctx, bson.M{"_id": id}).Decode(&a); err != nil {
		return nil, mapErr(err)
	}
	return &a, nil
}

// ---- secrets ----

func (m *Mongo) ListSecrets(ctx context.Context, f SecretFilter) ([]Secret, error) {
	filter := bson.M{}
	if re := containsRegex(f.Keyword); re != nil {
		filter["name"] = re
	}
	if f.Type != "" {
		filter["type"] = f.Type
	}
	if f.Expiring > 0 {
		ref := f.Now
		if ref.IsZero() {
			ref = time.Now()
		}
		filter["expiresAt"] = bson.M{"$ne": nil, "$lte": ref.Add(time.Duration(f.Expiring) * 24 * time.Hour)}
	}
	cur, err := m.secrets().Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []Secret{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (m *Mongo) CreateSecret(ctx context.Context, s *Secret) error {
	s.ID = bson.NewObjectID()
	s.CreatedAt, s.UpdatedAt = nowUTC(), nowUTC()
	_, err := m.secrets().InsertOne(ctx, s)
	return err
}

func (m *Mongo) UpdateSecret(ctx context.Context, s *Secret) error {
	s.UpdatedAt = nowUTC()
	set := bson.M{
		"name": s.Name, "type": s.Type, "service": s.Service, "valueEnc": s.ValueEnc,
		"remark": s.Remark, "updatedAt": s.UpdatedAt,
	}
	unset := bson.M{}
	// Optional fields: store absence rather than a zero ObjectID / null.
	if s.SystemID.IsZero() {
		unset["systemId"] = ""
	} else {
		set["systemId"] = s.SystemID
	}
	if s.ExpiresAt == nil {
		unset["expiresAt"] = ""
	} else {
		set["expiresAt"] = s.ExpiresAt
	}
	update := bson.M{"$set": set}
	if len(unset) > 0 {
		update["$unset"] = unset
	}
	res, err := m.secrets().UpdateOne(ctx, bson.M{"_id": s.ID}, update)
	if err != nil {
		return err
	}
	return matched(res.MatchedCount)
}

func (m *Mongo) DeleteSecret(ctx context.Context, id bson.ObjectID) error {
	res, err := m.secrets().DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	return matched(res.DeletedCount)
}

func (m *Mongo) GetSecret(ctx context.Context, id bson.ObjectID) (*Secret, error) {
	var s Secret
	if err := m.secrets().FindOne(ctx, bson.M{"_id": id}).Decode(&s); err != nil {
		return nil, mapErr(err)
	}
	return &s, nil
}

// ---- users & webauthn credentials ----

func (m *Mongo) UpsertUser(ctx context.Context, u *User) error {
	now := nowUTC()
	res := m.users().FindOneAndUpdate(ctx, bson.M{"githubId": u.GithubID},
		bson.M{
			"$set":         bson.M{"githubLogin": u.GithubLogin, "avatarUrl": u.AvatarURL, "updatedAt": now},
			"$setOnInsert": bson.M{"createdAt": now},
		},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After),
	)
	var out User
	if err := res.Decode(&out); err != nil {
		return err
	}
	u.ID, u.CreatedAt, u.UpdatedAt = out.ID, out.CreatedAt, out.UpdatedAt
	return nil
}

func (m *Mongo) GetUser(ctx context.Context, id bson.ObjectID) (*User, error) {
	var u User
	if err := m.users().FindOne(ctx, bson.M{"_id": id}).Decode(&u); err != nil {
		return nil, mapErr(err)
	}
	return &u, nil
}

func (m *Mongo) ListUsers(ctx context.Context) ([]User, error) {
	cur, err := m.users().Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []User{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (m *Mongo) SaveCredential(ctx context.Context, c *Credential) error {
	now := nowUTC()
	filter := bson.M{"credentialId": c.CredentialID}
	upsert := true
	if !c.ID.IsZero() {
		filter = bson.M{"_id": c.ID}
		upsert = false
	}
	res := m.credentials().FindOneAndUpdate(ctx, filter,
		bson.M{
			"$set": bson.M{
				"userId": c.UserID, "publicKey": c.PublicKey, "signCount": c.SignCount,
				"transports": c.Transports, "flags": c.Flags, "lastUsedAt": now,
			},
			"$setOnInsert": bson.M{"createdAt": now},
		},
		options.FindOneAndUpdate().SetUpsert(upsert).SetReturnDocument(options.After),
	)
	var out Credential
	if err := res.Decode(&out); err != nil {
		return mapErr(err)
	}
	c.ID, c.CreatedAt, c.LastUsedAt = out.ID, out.CreatedAt, out.LastUsedAt
	return nil
}

func (m *Mongo) ListCredentials(ctx context.Context, userID bson.ObjectID) ([]Credential, error) {
	cur, err := m.credentials().Find(ctx, bson.M{"userId": userID}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []Credential{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (m *Mongo) DeleteCredentials(ctx context.Context, userID bson.ObjectID) (int64, error) {
	res, err := m.credentials().DeleteMany(ctx, bson.M{"userId": userID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

// ---- helpers ----

func mapErr(err error) error {
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ErrNotFound
	}
	return err
}

func matched(n int64) error {
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

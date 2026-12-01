package store

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// TestMongoStore exercises the Mongo implementation against a local server.
// It is skipped when MONGO_TEST_URI is unset or unreachable, so `go test ./...`
// stays green without a database.
func TestMongoStore(t *testing.T) {
	uri := os.Getenv("MONGO_TEST_URI")
	if uri == "" {
		uri = "mongodb://127.0.0.1:27017"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	dbName := "personal_items_test_" + bson.NewObjectID().Hex()
	m, err := NewMongo(ctx, uri, dbName)
	if err != nil {
		t.Skipf("mongo not reachable at %s: %v", uri, err)
	}
	// The CRUD part below should not be bound by the short probe timeout.
	ctx, cancel = context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	t.Cleanup(func() {
		_ = m.db.Drop(context.Background())
	})
	if err := m.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	// indexes exist as specified (§5): users.githubId unique, accounts.systemId,
	// secrets.type, secrets.expiresAt, webauthn_credentials.credentialId unique, .userId
	for _, ix := range [][2]string{
		{collUsers, "githubId_1"},
		{collAccounts, "systemId_1"},
		{collSecrets, "type_1"},
		{collSecrets, "expiresAt_1"},
		{collCredentials, "credentialId_1"},
		{collCredentials, "userId_1"},
	} {
		coll, keys := ix[0], ix[1]
		names, err := m.db.Collection(coll).Indexes().ListSpecifications(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, s := range names {
			if s.Name == keys {
				found = true
				if (keys == "githubId_1" || keys == "credentialId_1") && (s.Unique == nil || !*s.Unique) {
					t.Errorf("index %s must be unique", keys)
				}
			}
		}
		if !found {
			t.Errorf("index %s on %s not found", keys, coll)
		}
	}

	// systems CRUD + keyword
	if err := m.CreateSystem(ctx, &System{Name: "GitLab", Env: "生产"}); err != nil {
		t.Fatal(err)
	}
	// (CreateSystem above returns an error only on failure; ID is set in place)
	var sys *System
	{
		list, err := m.ListSystems(ctx, SystemFilter{Keyword: "git"})
		if err != nil || len(list) != 1 {
			t.Fatalf("ListSystems keyword=git: %v, %d", err, len(list))
		}
		sys = &list[0]
		if l, _ := m.ListSystems(ctx, SystemFilter{Keyword: "^Gi"}); len(l) != 0 {
			t.Fatalf("regex metachars must be literal: got %d", len(l))
		}
	}
	sys.Name = "GitLab 2"
	if err := m.UpdateSystem(ctx, sys); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.GetSystem(ctx, sys.ID); got.Name != "GitLab 2" || got.CreatedAt.IsZero() {
		t.Fatalf("GetSystem = %+v", got)
	}
	if err := m.UpdateSystem(ctx, &System{ID: bson.NewObjectID()}); err != ErrNotFound {
		t.Fatalf("UpdateSystem missing = %v, want ErrNotFound", err)
	}

	// accounts: count / list / cascade
	a := &Account{SystemID: sys.ID, Username: "alice", PasswordEnc: "v1:enc"}
	if err := m.CreateAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	if n, _ := m.CountAccounts(ctx, sys.ID); n != 1 {
		t.Fatalf("CountAccounts = %d", n)
	}
	if list, _ := m.ListAccounts(ctx, sys.ID); len(list) != 1 || list[0].Username != "alice" {
		t.Fatalf("ListAccounts = %+v", list)
	}
	if got, _ := m.GetAccount(ctx, a.ID); got.PasswordEnc != "v1:enc" {
		t.Fatalf("GetAccount = %+v", got)
	}
	a.Username = "alice2"
	if err := m.UpdateAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteSystem(ctx, sys.ID, true); err != nil {
		t.Fatal(err)
	}
	if n, _ := m.CountAccounts(ctx, sys.ID); n != 0 {
		t.Fatal("cascade must delete accounts")
	}
	if err := m.DeleteSystem(ctx, sys.ID, false); err != ErrNotFound {
		t.Fatalf("DeleteSystem missing = %v", err)
	}
	if _, err := m.GetAccount(ctx, a.ID); err != ErrNotFound {
		t.Fatalf("GetAccount after cascade = %v", err)
	}

	// secrets: filters (type / keyword / expiring) + optional expiresAt
	if err := m.CreateSystem(ctx, &System{Name: "S", Env: "开发"}); err != nil {
		t.Fatal(err)
	}
	slist, _ := m.ListSystems(ctx, SystemFilter{})
	linked := slist[0].ID
	expired := time.Now().Add(-time.Hour)
	soon := time.Now().Add(48 * time.Hour)
	for _, s := range []*Secret{
		{Name: "gh", Type: "PAT", ValueEnc: "v1:a", ExpiresAt: &expired},
		{Name: "ds", Type: "API Key", ValueEnc: "v1:b", ExpiresAt: &soon, SystemID: linked},
		{Name: "other", Type: "其他", ValueEnc: "v1:c"},
	} {
		if err := m.CreateSecret(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if l, _ := m.ListSecrets(ctx, SecretFilter{Type: "PAT"}); len(l) != 1 || l[0].Name != "gh" {
		t.Fatalf("type filter = %+v", l)
	}
	if l, _ := m.ListSecrets(ctx, SecretFilter{Keyword: "O"}); len(l) != 1 || l[0].Name != "other" {
		t.Fatalf("keyword (case-insensitive) = %+v", l)
	}
	if l, _ := m.ListSecrets(ctx, SecretFilter{Expiring: 30}); len(l) != 2 {
		t.Fatalf("expiring=30 should include expired+soon, got %d", len(l))
	}
	// expiresAt is optional and survives a round trip (nil stays nil / absent)
	var raw bson.M
	if err := m.secrets().FindOne(ctx, bson.M{"name": "other"}).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if _, has := raw["expiresAt"]; has {
		t.Fatalf("expiresAt must be absent when nil, got %v", raw)
	}
	if _, has := raw["systemId"]; has {
		t.Fatalf("systemId must be absent when zero, got %v", raw)
	}
	// update + delete
	sd, _ := m.ListSecrets(ctx, SecretFilter{Keyword: "ds"})
	sd[0].Name = "ds2"
	sd[0].ExpiresAt = nil
	if err := m.UpdateSecret(ctx, &sd[0]); err != nil {
		t.Fatal(err)
	}
	if g, _ := m.GetSecret(ctx, sd[0].ID); g.Name != "ds2" || g.ExpiresAt != nil || g.SystemID != linked {
		t.Fatalf("UpdateSecret round trip = %+v", g)
	}
	// unlinking on update must remove the field, not store a zero ObjectID
	sd[0].SystemID = bson.ObjectID{}
	if err := m.UpdateSecret(ctx, &sd[0]); err != nil {
		t.Fatal(err)
	}
	if err := m.secrets().FindOne(ctx, bson.M{"_id": sd[0].ID}).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if _, has := raw["systemId"]; has {
		t.Fatalf("systemId must be removed on unlink, got %v", raw["systemId"])
	}
	if _, has := raw["expiresAt"]; has {
		t.Fatalf("expiresAt must be removed when cleared, got %v", raw["expiresAt"])
	}
	if err := m.DeleteSecret(ctx, sd[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteSecret(ctx, sd[0].ID); err != ErrNotFound {
		t.Fatalf("DeleteSecret twice = %v", err)
	}

	// users: upsert keyed by githubId refreshes the row instead of duplicating
	u := &User{GithubID: 42, GithubLogin: "octo", AvatarURL: "https://a/1.png"}
	if err := m.UpsertUser(ctx, u); err != nil || u.ID.IsZero() {
		t.Fatalf("UpsertUser insert: %v id=%s", err, u.ID)
	}
	first := u.ID
	u2 := &User{GithubID: 42, GithubLogin: "octo-renamed", AvatarURL: "https://a/2.png"}
	if err := m.UpsertUser(ctx, u2); err != nil || u2.ID != first {
		t.Fatalf("UpsertUser must reuse the row: %v %s != %s", err, u2.ID, first)
	}
	if got, _ := m.GetUser(ctx, first); got.GithubLogin != "octo-renamed" || got.AvatarURL != "https://a/2.png" || got.CreatedAt.IsZero() {
		t.Fatalf("GetUser after upsert = %+v", got)
	}
	if users, _ := m.ListUsers(ctx); len(users) != 1 {
		t.Fatalf("ListUsers = %d, want 1", len(users))
	}
	if _, err := m.GetUser(ctx, bson.NewObjectID()); err != ErrNotFound {
		t.Fatalf("GetUser missing = %v, want ErrNotFound", err)
	}

	// credentials: insert then update by credentialId, list, delete all
	c := &Credential{UserID: first, CredentialID: "cred-1", PublicKey: []byte{1, 2}, Transports: []string{"internal"},
		Flags: CredentialFlags{UserPresent: true, BackupEligible: true, BackupState: true}}
	if err := m.SaveCredential(ctx, c); err != nil || c.ID.IsZero() {
		t.Fatalf("SaveCredential insert: %v", err)
	}
	c.SignCount = 9
	if err := m.SaveCredential(ctx, c); err != nil {
		t.Fatal(err)
	}
	creds, _ := m.ListCredentials(ctx, first)
	if len(creds) != 1 || creds[0].SignCount != 9 || !creds[0].Flags.BackupEligible || creds[0].LastUsedAt.IsZero() {
		t.Fatalf("ListCredentials = %+v", creds)
	}
	if other, _ := m.ListCredentials(ctx, bson.NewObjectID()); len(other) != 0 {
		t.Fatalf("credentials leaked to another user: %d", len(other))
	}
	if n, _ := m.DeleteCredentials(ctx, first); n != 1 {
		t.Fatalf("DeleteCredentials = %d, want 1", n)
	}
	if n, _ := m.DeleteCredentials(ctx, first); n != 0 {
		t.Fatalf("DeleteCredentials twice = %d, want 0", n)
	}
}

// TestDeleteSystemCascadeFailureKeepsSystem locks in the delete ordering:
// a failing child deletion must leave the parent system intact and retryable.
func TestDeleteSystemCascadeFailureKeepsSystem(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	sys := &System{Name: "GitHub", Env: "生产"}
	if err := f.CreateSystem(ctx, sys); err != nil {
		t.Fatal(err)
	}
	acc := &Account{SystemID: sys.ID, Username: "u", PasswordEnc: "v1:xxx"}
	if err := f.CreateAccount(ctx, acc); err != nil {
		t.Fatal(err)
	}
	f.DeleteAccountsErr = errors.New("injected failure")
	if err := f.DeleteSystem(ctx, sys.ID, true); err == nil {
		t.Fatal("want injected error")
	}
	if _, err := f.GetSystem(ctx, sys.ID); err != nil {
		t.Fatalf("system must remain after failed cascade: %v", err)
	}
	accounts, err := f.ListAccounts(ctx, sys.ID)
	if err != nil || len(accounts) != 1 {
		t.Fatalf("accounts must remain: %v, %v", accounts, err)
	}
	f.DeleteAccountsErr = nil
	if err := f.DeleteSystem(ctx, sys.ID, true); err != nil {
		t.Fatal(err)
	}
}

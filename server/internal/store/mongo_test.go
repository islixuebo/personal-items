package store

import (
	"context"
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
	// secrets.type, secrets.expiresAt
	for _, ix := range [][2]string{
		{collUsers, "githubId_1"},
		{collAccounts, "systemId_1"},
		{collSecrets, "type_1"},
		{collSecrets, "expiresAt_1"},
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
				if keys == "githubId_1" && (s.Unique == nil || !*s.Unique) {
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
}

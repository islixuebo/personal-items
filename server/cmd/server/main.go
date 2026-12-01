// Command server is the personal-items backend entry point.
//
// Scope so far: load configuration, validate MASTER_KEY / SESSION_SECRET,
// connect Mongo, ensure indexes and serve the /api CRUD routes. GitHub OAuth,
// WebAuthn and .env loading are added in later tasks.
package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"personal-items/server/internal/api"
	"personal-items/server/internal/crypto"
	"personal-items/server/internal/session"
	"personal-items/server/internal/store"
)

func main() {
	key, err := loadMasterKey(os.Getenv("MASTER_KEY"))
	if err != nil {
		log.Fatalf("startup: %v", err)
	}
	cip, err := crypto.New(key)
	if err != nil {
		log.Fatalf("startup: %v", err)
	}
	sm, err := session.NewManager(os.Getenv("SESSION_SECRET"), session.DefaultTTL)
	if err != nil {
		log.Fatalf("startup: %v", err)
	}

	uri := os.Getenv("MONGO_URI")
	if uri == "" {
		uri = "mongodb://127.0.0.1:27017"
	}
	dbName := os.Getenv("MONGO_DB")
	if dbName == "" {
		dbName = "personal_items"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	st, err := store.NewMongo(ctx, uri, dbName)
	if err != nil {
		log.Fatalf("startup: mongo %s: %v", uri, err)
	}
	if err := st.EnsureIndexes(ctx); err != nil {
		log.Fatalf("startup: ensure indexes: %v", err)
	}
	cancel()

	port := os.Getenv("PORT")
	if port == "" {
		port = "8090"
	}
	authCfg := api.AuthConfig{
		Port:               port,
		GithubClientID:     os.Getenv("GITHUB_CLIENT_ID"),
		GithubClientSecret: os.Getenv("GITHUB_CLIENT_SECRET"),
		GithubAllowedLogin: os.Getenv("GITHUB_ALLOWED_LOGIN"),
		DevFakeUser:        os.Getenv("DEV_FAKE_USER"),
		WebAuthnRPID:       os.Getenv("WEBAUTHN_RP_ID"),
	}
	if origins := os.Getenv("WEBAUTHN_RP_ORIGINS"); origins != "" {
		for _, o := range strings.Split(origins, ",") {
			if o = strings.TrimSpace(o); o != "" {
				authCfg.WebAuthnOrigins = append(authCfg.WebAuthnOrigins, o)
			}
		}
	}

	log.Printf("personal-items server ready on 127.0.0.1:%s (pid %d, %s)", port, os.Getpid(), time.Now().Format(time.RFC3339))
	if err := http.ListenAndServe("127.0.0.1:"+port, api.New(st, cip, sm, authCfg)); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

// loadMasterKey decodes the base64 MASTER_KEY and enforces 32 bytes.
func loadMasterKey(env string) ([]byte, error) {
	if env == "" {
		return nil, fmt.Errorf("MASTER_KEY is not set")
	}
	key, err := base64.StdEncoding.DecodeString(env)
	if err != nil {
		return nil, fmt.Errorf("MASTER_KEY is not valid base64: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("MASTER_KEY must be 32 bytes after base64 decoding, got %d", len(key))
	}
	return key, nil
}

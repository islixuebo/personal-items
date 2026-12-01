// Command server is the personal-items backend entry point.
//
// Loads configuration from the environment, validates MASTER_KEY /
// SESSION_SECRET, connects Mongo, ensures indexes and serves the /api routes
// plus the embedded frontend when present.
package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"personal-items/server/internal/api"
	"personal-items/server/internal/crypto"
	"personal-items/server/internal/session"
	"personal-items/server/internal/store"
	"personal-items/server/internal/web"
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
		port = "38417"
	}
	authCfg := api.AuthConfig{
		Port:               port,
		FrontendURL:        os.Getenv("FRONTEND_URL"),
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

	embedded := web.HasIndex()
	if !embedded && authCfg.FrontendURL == "" {
		authCfg.FrontendURL = "http://localhost:38418"
	}

	handler := api.New(st, cip, sm, authCfg)
	if embedded {
		root := http.NewServeMux()
		root.Handle("/api/", handler)
		root.Handle("/", spaHandler())
		handler = root
	}

	log.Printf("personal-items server ready on 127.0.0.1:%s (pid %d, %s)", port, os.Getpid(), time.Now().Format(time.RFC3339))
	if err := http.ListenAndServe("127.0.0.1:"+port, handler); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

// spaHandler serves embedded static assets and falls back to index.html for
// client-side paths, so refreshing a non-root URL still loads the app.
func spaHandler() http.Handler {
	sub, err := fs.Sub(web.Files, "dist")
	if err != nil {
		log.Fatalf("embed frontend: %v", err)
	}
	files := http.FileServer(http.FS(sub))
	serveIndex := func(w http.ResponseWriter) {
		// FileServer redirects /index.html to ./; serve the entry explicitly.
		data, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "index.html not embedded", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(data)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" || path == "index.html" {
			serveIndex(w)
			return
		}
		f, err := sub.Open(path)
		if err != nil {
			// Unknown client-side route: let the SPA handle it.
			serveIndex(w)
			return
		}
		_ = f.Close()
		files.ServeHTTP(w, r)
	})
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

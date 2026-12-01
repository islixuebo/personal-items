// Command server is the personal-items backend entry point.
//
// Task 1 scope: load configuration and validate MASTER_KEY. HTTP routing,
// Mongo wiring, OAuth and WebAuthn are added in later tasks.
package main

import (
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"time"

	"personal-items/server/internal/crypto"
	"personal-items/server/internal/session"
)

func main() {
	key, err := loadMasterKey(os.Getenv("MASTER_KEY"))
	if err != nil {
		log.Fatalf("startup: %v", err)
	}
	if _, err := crypto.New(key); err != nil {
		log.Fatalf("startup: %v", err)
	}
	if _, err := session.NewManager(os.Getenv("SESSION_SECRET"), session.DefaultTTL); err != nil {
		log.Fatalf("startup: %v", err)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8090"
	}
	log.Printf("personal-items server ready on 127.0.0.1:%s (pid %d, %s)", port, os.Getpid(), time.Now().Format(time.RFC3339))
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

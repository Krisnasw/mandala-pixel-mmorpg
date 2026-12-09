// Package auth is accounts and sessions: register, login, logout, token checks and saved settings.
// Tokens are random, shown to the client once and stored only as SHA-256.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

type UseCase struct {
	store  Store
	hasher PasswordHasher
	now    func() time.Time
}

// New builds the usecase. now is injected so tests control time.
func New(s Store, h PasswordHasher, now func() time.Time) *UseCase {
	return &UseCase{store: s, hasher: h, now: now}
}

func newToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Stored sessions are SHA-256 of the token, so a leaked database does not leak live sessions.
func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

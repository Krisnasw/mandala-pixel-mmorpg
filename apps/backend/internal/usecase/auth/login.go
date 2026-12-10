package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

type LoginInput struct {
	Username string
	Password string
}

// Login returns a new session token. Every bad username/password combination is the same
// ErrUnauthorized, after the same amount of hashing work.
func (uc *UseCase) Login(ctx context.Context, in LoginInput) (string, error) {
	Repos := uc.store.Repositories()
	acc, err := Repos.AccountByUsername(ctx, strings.TrimSpace(in.Username))
	if errors.Is(err, fault.ErrNotFound) {
		uc.hasher.Compare(uc.hasher.Dummy(), in.Password)
		return "", fault.ErrUnauthorized
	} else if err != nil {
		return "", err
	}
	if !uc.hasher.Compare(acc.PasswordHash, in.Password) {
		return "", fault.ErrUnauthorized
	}
	if acc.Banned { // only after the password: a stranger learns nothing about the account
		return "", fault.Invalid("This account has been banned.")
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	if err := Repos.CreateSession(ctx, hashToken(token), acc.ID, uc.now()); err != nil {
		return "", err
	}
	return token, nil
}

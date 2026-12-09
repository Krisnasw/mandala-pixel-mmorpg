package auth

import (
	"context"
	"regexp"
	"strings"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

var usernameRe = regexp.MustCompile(`^\w{3,20}$`)

const (
	minPassword = 6
	maxPassword = 72 // bcrypt only uses the first 72 bytes
)

type RegisterInput struct {
	Username string
	Password string
}

func (in *RegisterInput) validate() error {
	in.Username = strings.TrimSpace(in.Username)
	if !usernameRe.MatchString(in.Username) {
		return fault.Invalid("Username must be 3-20 letters, digits or _")
	}
	if len(in.Password) < minPassword || len(in.Password) > maxPassword {
		return fault.Invalid("Password must be 6-72 characters")
	}
	return nil
}

// Register creates an account and its first session together, so a crash can't leave an account the
// player never got a token for. It returns the session token.
func (uc *UseCase) Register(ctx context.Context, in RegisterInput) (string, error) {
	if err := in.validate(); err != nil {
		return "", err
	}
	hash, err := uc.hasher.Hash(in.Password)
	if err != nil {
		return "", err
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	now := uc.now()
	err = uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		acc, err := tx.CreateAccount(ctx, in.Username, hash, now)
		if err != nil {
			return err
		}
		return tx.CreateSession(ctx, hashToken(token), acc.ID, now)
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

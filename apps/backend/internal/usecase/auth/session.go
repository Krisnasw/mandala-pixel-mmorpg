package auth

import (
	"context"
	"errors"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// Authenticate maps a session token to its account id, or ErrUnauthorized.
func (uc *UseCase) Authenticate(ctx context.Context, token string) (int64, error) {
	if token == "" {
		return 0, fault.ErrUnauthorized
	}
	id, err := uc.store.Repositories().SessionAccountID(ctx, hashToken(token))
	if errors.Is(err, fault.ErrNotFound) {
		return 0, fault.ErrUnauthorized
	}
	return id, err
}

// Logout ends the session; an unknown or empty token is already logged out.
func (uc *UseCase) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return uc.store.Repositories().DeleteSession(ctx, hashToken(token))
}

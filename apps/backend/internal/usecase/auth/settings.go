package auth

import (
	"context"
	"encoding/json"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

const maxSettingsBytes = 32 << 10

// Settings returns the client's saved game settings, or nil when it never saved any.
func (uc *UseCase) Settings(ctx context.Context, accountID int64) (json.RawMessage, error) {
	return uc.store.Repositories().AccountSettings(ctx, accountID)
}

// SaveSettings stores the client's settings blob as-is; the server only checks it is JSON of sane size.
func (uc *UseCase) SaveSettings(ctx context.Context, accountID int64, v json.RawMessage) error {
	if len(v) > maxSettingsBytes || (len(v) > 0 && !json.Valid(v)) {
		return fault.Invalid("Invalid settings")
	}
	return uc.store.Repositories().SaveAccountSettings(ctx, accountID, v)
}

// Package market is the auction house. Every operation that moves gold or items between a character and
// the market commits the market rows and the character's saved bag and gold in one transaction, so a crash
// or a failed write keeps both sides or neither. Money and items only ever reach a character through
// claims (collect), and leave one only inside a listing or a purchase.
package market

import (
	"time"

	domain "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
)

type UseCase struct {
	store Store
	rules *domain.Rules
	now   func() time.Time
}

// New builds the usecase. now is injected so tests control time (listing ends, expiry, the week of tax).
func New(s Store, rules *domain.Rules, now func() time.Time) *UseCase {
	return &UseCase{store: s, rules: rules, now: now}
}

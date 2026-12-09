// Package market stores market changes: a listing, sale, cancel, collect or expiry commits the
// characters' progress (bags and gold) together with the listing, claim and sale rows in one
// transaction, so a crash can't leave an item or gold in two places or in none.
package market

import "time"

type UseCase struct {
	store Store
	now   func() time.Time
}

// New builds the usecase. now is injected so tests control time.
func New(s Store, now func() time.Time) *UseCase { return &UseCase{store: s, now: now} }

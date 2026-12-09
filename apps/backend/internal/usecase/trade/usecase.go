// Package trade stores a finished trade (or any hand-over between two players, such as the stacks a PvP
// death drops): both players' progress (bags and gold after the swap) commit in
// one transaction, so a crash can't leave one side saved and the other not.
package trade

import "time"

type UseCase struct {
	store Store
	now   func() time.Time
}

// New builds the usecase. now is injected so tests control time.
func New(s Store, now func() time.Time) *UseCase { return &UseCase{store: s, now: now} }

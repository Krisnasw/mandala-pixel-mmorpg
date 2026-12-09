// Package mail is the part of the mailbox that moves items and gold: sending a letter and claiming its
// attachments each commit together with the character's saved bag, so a crash keeps both or neither.
package mail

import "time"

type UseCase struct {
	store Store
	now   func() time.Time
}

// New builds the usecase. now is injected so tests control time.
func New(s Store, now func() time.Time) *UseCase { return &UseCase{store: s, now: now} }

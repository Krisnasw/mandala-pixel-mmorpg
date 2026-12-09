// Package character is the character select screen (list, create, delete) and loading a character to
// enter the world. Its exported API returns views, never rows.
package character

import "time"

// MaxPerAccount is how many characters one account may have (the client shows the "+" slot below it).
const MaxPerAccount = 4

type UseCase struct {
	repos   repos
	classes Classes
	now     func() time.Time
}

func New(r repos, c Classes, now func() time.Time) *UseCase {
	return &UseCase{repos: r, classes: c, now: now}
}

// Package fault is the backend's error vocabulary across layers. Repositories map driver errors to these
// sentinels, usecases return them (or a ValidationError), and the transport turns them into one response
// shape. Nothing above the repositories sees a pgx error.
package fault

import "errors"

var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("already exists")
	ErrUnauthorized = errors.New("unauthorized")
)

// ValidationError is a rule violation whose message is safe to show to the player.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Invalid returns a ValidationError with a player-facing message.
func Invalid(msg string) error { return &ValidationError{Msg: msg} }

// Conflict wraps ErrConflict with a player-facing message ("Username taken").
func Conflict(msg string) error { return &conflict{msg} }

type conflict struct{ msg string }

func (c *conflict) Error() string { return c.msg }
func (c *conflict) Unwrap() error { return ErrConflict }

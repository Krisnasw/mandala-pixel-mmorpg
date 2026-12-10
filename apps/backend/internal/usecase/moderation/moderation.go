// Package moderation is the staff commands the client sends as {t:"mod", op, arg}: ban, unban, mute, unmute,
// kick, freeze, unfreeze, restore and audit. State lives on the account (migration 0035); every action is
// logged. The world applies the live part (closing sockets, muting chat) from the Outcome.
package moderation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/staff"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// ErrDenied is returned to anyone who may not run the command; the world answers as if it did not exist.
var ErrDenied = errors.New("not allowed")

const auditLines = 15

type Repos interface {
	AccountByID(ctx context.Context, id int64) (entities.Account, error)
	AccountByUsername(ctx context.Context, username string) (entities.Account, error)
	SetStanding(ctx context.Context, id int64, banned, muted, frozen bool) error
	SetRole(ctx context.Context, username, role string) (bool, error)
	DeleteAccountSessions(ctx context.Context, id int64) error
	AddModLog(ctx context.Context, m entities.ModLog) error
	ModLog(ctx context.Context, limit int) ([]entities.ModLog, error)
	CharacterAccount(ctx context.Context, name string) (int64, error)
	RestoreCharacter(ctx context.Context, name string) (int64, error)
	Setting(ctx context.Context, key string) (string, error) // "" when unset
	SetSetting(ctx context.Context, key, value string) error
}

// eventsKey is the setting behind the "events" op: "off" stops new world events.
const eventsKey = "world_events"

// WorldEventsOn reads the persisted world-events switch (on unless an admin turned it off).
func (uc *UseCase) WorldEventsOn(ctx context.Context) (bool, error) {
	v, err := uc.store.Repositories().Setting(ctx, eventsKey)
	return v != "off", err
}

// Flag records a cheat signal the server detected (actor "system"), for staff to read with /audit. It never
// bans or acts: a human decides. reason is a short English note; detail may name the character involved.
func (uc *UseCase) Flag(ctx context.Context, name, reason string) error {
	return uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		return tx.AddModLog(ctx, entities.ModLog{Actor: "system", Op: "flag", Target: name, Detail: reason, CreatedAt: uc.now()})
	})
}

type Store interface {
	Transact(ctx context.Context, fn func(ctx context.Context, tx Repos) error) error
	Repositories() Repos
}

type UseCase struct {
	store Store
	now   func() time.Time
}

func New(s Store, now func() time.Time) *UseCase { return &UseCase{store: s, now: now} }

// Standing is what the transport and the world need to know about an account when a player joins.
type Standing struct {
	Role                  staff.Role
	Banned, Muted, Frozen bool
}

func (uc *UseCase) Standing(ctx context.Context, accountID int64) (Standing, error) {
	a, err := uc.store.Repositories().AccountByID(ctx, accountID)
	return Standing{Role: staff.Role(a.Role), Banned: a.Banned, Muted: a.Muted, Frozen: a.Frozen}, err
}

// GrantAdmins makes the named accounts admins (MYTHLORE_ADMINS at start); names with no account are skipped.
func (uc *UseCase) GrantAdmins(ctx context.Context, names []string) (granted int, err error) {
	r := uc.store.Repositories()
	for _, n := range names {
		ok, err := r.SetRole(ctx, strings.TrimSpace(n), string(staff.Admin))
		if err != nil {
			return granted, err
		}
		if ok {
			granted++
		}
	}
	return granted, nil
}

// Outcome is what a command did: text for the actor, and the live changes for the world to apply to the
// target account's online characters.
type Outcome struct {
	Lines         []string
	Account       int64  // the account acted on; 0 for audit
	Muted, Frozen *bool  // the new value, when the command changed it
	Kick          string // when set, disconnect the account's characters with this reason
	Events        *bool  // the new world-events switch, when the command set it
}

func flag(v bool) *bool { return &v }

// Run does one command for an account. The role is read from the database, not trusted from the socket.
func (uc *UseCase) Run(ctx context.Context, actorID int64, op, arg string) (Outcome, error) {
	var out Outcome
	err := uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		actor, err := tx.AccountByID(ctx, actorID)
		if err != nil {
			return err
		}
		if !staff.Can(staff.Role(actor.Role), op) {
			return ErrDenied
		}
		if op == "audit" {
			rows, err := tx.ModLog(ctx, auditLines)
			if err != nil {
				return err
			}
			out.Lines = []string{"Moderation log:"}
			for _, m := range rows {
				out.Lines = append(out.Lines, strings.TrimSpace(fmt.Sprintf("%s %s %s %s %s",
					m.CreatedAt.UTC().Format("2006-01-02 15:04"), m.Actor, m.Op, m.Target, m.Detail)))
			}
			if len(rows) == 0 {
				out.Lines = append(out.Lines, "Nothing logged yet.")
			}
			return nil
		}
		if op == "events" {
			on := strings.ToLower(strings.TrimSpace(arg))
			if on != "on" && on != "off" {
				return fault.Invalid("Usage: /events on|off")
			}
			if err := tx.SetSetting(ctx, eventsKey, on); err != nil {
				return err
			}
			out.Events = flag(on == "on")
			out.Lines = []string{"World events " + on + "."}
			return tx.AddModLog(ctx, entities.ModLog{ActorID: actor.ID, Actor: actor.Username, Op: op, Target: "world", Detail: on, CreatedAt: uc.now()})
		}
		name, detail, _ := strings.Cut(strings.TrimSpace(arg), " ")
		if name == "" {
			return fault.Invalid("Usage: /" + op + " Name")
		}
		detail = strings.TrimSpace(detail)
		var target entities.Account
		if op == "restore" {
			id, err := tx.RestoreCharacter(ctx, name)
			if errors.Is(err, fault.ErrNotFound) {
				return fault.Invalid("No deleted character named " + name)
			} else if err != nil {
				return err
			}
			if target, err = tx.AccountByID(ctx, id); err != nil {
				return err
			}
			out.Lines = []string{name + " restored."}
		} else {
			if target, err = uc.resolve(ctx, tx, name); err != nil {
				return err
			}
			if staff.Role(target.Role).Staff() && staff.Role(actor.Role) != staff.Admin {
				return fault.Invalid("You cannot do that to staff.")
			}
			if err := apply(ctx, tx, op, target, &out); err != nil {
				return err
			}
			out.Lines = []string{fmt.Sprintf("%s: %s done.", name, op)}
		}
		out.Account = target.ID
		return tx.AddModLog(ctx, entities.ModLog{ActorID: actor.ID, Actor: actor.Username, Op: op, Target: name,
			Detail: detail, CreatedAt: uc.now()})
	})
	return out, err
}

// resolve finds the account a name points at: a character name first, then an account name.
func (uc *UseCase) resolve(ctx context.Context, tx Repos, name string) (entities.Account, error) {
	id, err := tx.CharacterAccount(ctx, name)
	if errors.Is(err, fault.ErrNotFound) {
		a, err := tx.AccountByUsername(ctx, name)
		if errors.Is(err, fault.ErrNotFound) {
			return a, fault.Invalid("No player named " + name)
		}
		return a, err
	} else if err != nil {
		return entities.Account{}, err
	}
	return tx.AccountByID(ctx, id)
}

// apply changes the flags for op and fills what the world must do live.
func apply(ctx context.Context, tx Repos, op string, t entities.Account, out *Outcome) error {
	switch op {
	case "ban":
		t.Banned = true
		out.Kick = "You have been banned."
		if err := tx.DeleteAccountSessions(ctx, t.ID); err != nil { // no session survives a ban
			return err
		}
	case "unban":
		t.Banned = false
	case "mute":
		t.Muted, out.Muted = true, flag(true)
	case "unmute":
		t.Muted, out.Muted = false, flag(false)
	case "freeze":
		t.Frozen, out.Frozen = true, flag(true)
	case "unfreeze":
		t.Frozen, out.Frozen = false, flag(false)
	case "kick":
		out.Kick = "You were removed by a moderator."
		return nil
	}
	return tx.SetStanding(ctx, t.ID, t.Banned, t.Muted, t.Frozen)
}

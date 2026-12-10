package world

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/staff"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/moderation"
)

// Staff commands ({t:"mod", op, arg}), the announcement preference ({t:"annpref", hide}), the debug overlay
// ({t:"dbg", on}) and the goodbye ({t:"bye"}). Roles and bans live on the account (moderation usecase);
// the world only applies the live part: closing sockets, muting chat, freezing trade.

const (
	dbgEveryMs  = 250  // the client redraws the overlay from the last "dbg" it got
	dbgRange    = 1200 // px: monsters farther from the player are left out
	mythicRar   = 5    // the client's rarity list: Common ... Mythic (5), Divine (6)
	errUnknown  = "Unknown command /%s. Try /p, /g, /w Name, /invite Name, /trade Name, /duel Name, /ginvite Name, /leave."
	frozenReply = "Your account is frozen."
	mutedReply  = "You are muted."
)

var errFrozen = errors.New(frozenReply)

// frozenOps are the messages that move gold or items between players or stores; a frozen account cannot send them.
// shortcut: guild deposits and dungeon shops are not frozen, extend when abuse shows up.
var frozenOps = map[string]bool{"eco": true, "trade": true, "mail": true}

// modStore is the moderation usecase.
type modStore interface {
	Run(ctx context.Context, actor int64, op, arg string) (moderation.Outcome, error)
	Flag(ctx context.Context, name, reason string) error
}

// modGate refuses a message a muted or frozen account may not send; true means it was handled.
func (w *World) modGate(p *Player, in Input) bool {
	switch {
	case p.muted && in.T == "chat":
		w.sys(p, "", mutedReply)
	case p.frozen && frozenOps[in.T]:
		w.refuse(p, errFrozen)
	default:
		return false
	}
	return true
}

// modOp handles {t:"mod", op, arg}. Anyone below the command's role gets the "unknown command" text.
func (w *World) modOp(p *Player, in Input) {
	if !staff.Can(p.role, in.Op) || w.deps.Mod == nil {
		w.sys(p, "", fmt.Sprintf(errUnknown, in.Op))
		return
	}
	id, acct, op, arg := p.char.ID, p.acct, in.Op, in.Arg
	w.saves.Add(1)
	go func() {
		defer w.saves.Done()
		ctx, cancel := context.WithTimeout(context.Background(), saveTimout)
		defer cancel()
		out, err := w.deps.Mod.Run(ctx, acct, op, arg)
		w.mu.Lock()
		defer w.mu.Unlock()
		w.modDone(id, op, out, err)
	}()
}

// modDone answers the actor (if still online) and applies the outcome to the target's online characters.
func (w *World) modDone(actor int64, op string, out moderation.Outcome, err error) {
	me := w.players[actor]
	if err != nil {
		var v *fault.ValidationError
		switch {
		case me == nil:
		case errors.Is(err, moderation.ErrDenied):
			w.sys(me, "", fmt.Sprintf(errUnknown, op))
		case errors.As(err, &v), errors.Is(err, fault.ErrConflict):
			w.refuse(me, err)
		default:
			w.storeFailed(actor, "mod "+op, err)
		}
		return
	}
	if out.Events != nil {
		w.wevOff = !*out.Events
	}
	for _, o := range w.players {
		if out.Account == 0 || o.acct != out.Account {
			continue
		}
		if out.Muted != nil {
			o.muted = *out.Muted
		}
		if out.Frozen != nil {
			o.frozen = *out.Frozen
		}
		if out.Kick != "" {
			o.conn.Close(out.Kick)
		}
	}
	if me != nil {
		for _, l := range out.Lines {
			w.sys(me, "", l)
		}
	}
}

// debugOp handles {t:"dbg", on}: only staff get the overlay (welcome.dev says whether the client may ask).
func (w *World) debugOp(p *Player, in Input) {
	p.dbg = in.On && p.role.Staff()
	p.dbgAt = 0
}

// tickDebug sends each debugging player the monsters around it as the client's overlay rows:
// [id, name, x, y, homeX, homeY, patrol radius, aggro radius, leash radius, state].
func (w *World) tickDebug(now int64) {
	for _, p := range w.players {
		if !p.dbg || now-p.dbgAt < dbgEveryMs {
			continue
		}
		p.dbgAt = now
		rows := [][]any{}
		for _, m := range p.zone.monsters {
			if !m.alive() || math.Hypot(m.x-p.x, m.y-p.y) > dbgRange {
				continue
			}
			state := [...]string{"", "chase", "return", ""}[m.state]
			rows = append(rows, []any{m.id, m.def.Name, m.x, m.y, m.homeX, m.homeY, float64(m.area.R) * 32,
				m.def.Aggro, m.def.Leash, state})
		}
		w.send(p.conn, map[string]any{"t": "dbg", "mobs": rows})
	}
}

// bye is the client's goodbye: leave and save now. There is no reconnect grace in this world, so this is
// the same as a closed socket, only earlier and certain.
func (w *World) bye(p *Player) { w.leaveLocked(p) }

// annPref handles {t:"annpref", hide}: the client resends it on every welcome, so it needs no saving.
func (w *World) annPref(p *Player, in Input) { p.annHide = in.Hide }

// announce tells everyone about something the player did. The player always hears it; with "do not announce
// my own drops" on, the others do not hear about drops.
func (w *World) announce(about *Player, cat, text string) {
	msg := map[string]any{"t": "ann", "cue": "rare", "w": map[string]any{"text": text, "cat": cat, "who": about.char.Name, "lvl": "banner"}}
	for _, o := range w.players {
		if o == about || !(cat == "drops" && about.annHide) {
			w.send(o.conn, msg)
		}
	}
}

// announceFinds announces Mythic and Divine gear that dropped.
func (w *World) announceFinds(p *Player, items []item.Item) {
	for _, it := range items {
		if d := w.deps.Data.Items.Def(it.Base); d != nil && d.Kind == "equip" && it.Rar >= mythicRar {
			w.announce(p, "drops", fmt.Sprintf("%s found %s!", p.char.Name, d.Name))
		}
	}
}

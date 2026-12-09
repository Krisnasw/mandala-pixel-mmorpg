package world

import (
	"encoding/json"
	"errors"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
)

func loadBuild(ch Character) skill.Build {
	b := skill.NewBuild()
	if len(ch.Build) > 0 {
		_ = json.Unmarshal(ch.Build, &b) // a corrupt build starts empty rather than blocking the join
	}
	b.Normalize()
	for len(b.Runes.Slots) < runeSlots(ch.Job) { // the client's qoe: one slot list per class size
		b.Runes.Slots = append(b.Runes.Slots, nil)
	}
	return b
}

// learn takes one rank of a skill (or a talent choice) when the client's own check (J4) allows it.
// shortcut: stage is the character's stored stage, class quests (M3b) will raise it.
func (w *World) learn(p *Player, id string) {
	if id == "" {
		return
	}
	if why := w.deps.Data.Skills.CanLearn(p.char.Job, p.char.Level, max(1, p.char.Stage), p.build, id); why != "" {
		w.refuse(p, errors.New(why))
		return
	}
	skill.Learn(&p.build, id)
	w.sendBuild(p)
	w.save(p.char.ID, p.progress())
}

// respec refunds every skill point, free, out of combat only (the client's "book.resetTip").
func (w *World) respec(p *Player) {
	if p.inCombat(w.nowMs()) {
		w.refuse(p, errInCombat)
		return
	}
	w.deps.Data.Skills.Reset(&p.build)
	w.sendBuild(p)
	w.save(p.char.ID, p.progress())
}

func (w *World) sendBuild(p *Player) {
	w.send(p.conn, map[string]any{"t": "build", "build": p.build})
}

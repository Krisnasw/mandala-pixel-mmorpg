package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/moderation"
)

func TestWorldEventPaysOfflineFighterByMail(t *testing.T) {
	w, _, a, b, _ := startEvent(t)
	fs := newFakeSocial()
	w.deps.Social = fs
	w.mu.Lock()
	rollEvent(w, func(e *worldEvent) bool { return e.goal > 1 })
	e := w.wev
	z := w.zones[e.zone]
	now := w.nowMs()
	z.hurtMonster(z.monsters[e.mobs[0]], b, 1<<30, now) // b fights, then logs off
	w.leaveLocked(b)
	for _, id := range e.mobs[1:] {
		z.hurtMonster(z.monsters[id], a, 1<<30, now)
	}
	state := e.state
	w.mu.Unlock()
	w.saves.Wait()
	if state != "won" {
		t.Fatalf("state %s", state)
	}
	var got []entities.Mail
	for _, m := range fs.mail {
		if m.ToID == b.char.ID {
			got = append(got, m)
		}
	}
	if len(got) != 1 || got[0].Gold <= 0 {
		t.Fatalf("the offline fighter gets gold by letter: %+v", fs.mail)
	}
	for _, m := range fs.mail {
		if m.ToID == a.char.ID {
			t.Fatal("the online fighter is paid directly")
		}
	}
}

func TestModEventsOutcomeFlipsTheSwitch(t *testing.T) {
	w, _, _ := dungeonWorld(t)
	off := false
	w.mu.Lock()
	w.modDone(0, "events", moderation.Outcome{Events: &off}, nil)
	if !w.wevOff {
		t.Fatal("off")
	}
	on := true
	w.modDone(0, "events", moderation.Outcome{Events: &on}, nil)
	if w.wevOff {
		t.Fatal("on")
	}
	w.mu.Unlock()
}

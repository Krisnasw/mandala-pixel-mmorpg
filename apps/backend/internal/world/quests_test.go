package world

import (
	"testing"
)

// standBy puts the player next to an NPC of its zone.
func standBy(t *testing.T, w *World, p *Player, npc string) {
	t.Helper()
	o := w.deps.Data.ObjectByID(p.zone.def.ID, npc)
	if o == nil {
		t.Fatalf("no %s in %s", npc, p.zone.def.ID)
	}
	w.mu.Lock()
	p.x, p.y = o.X, o.Y+40
	w.mu.Unlock()
}

func TestPrologueFromAcceptToReward(t *testing.T) {
	w, fp, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	if conn.last("quests") == nil {
		t.Fatal("join sends the quest log")
	}
	q := w.deps.Data.Quests.Def("main_prologue")

	w.Handle(p, Input{T: "quest", Op: "accept", Key: q.ID})
	if conn.last("no")["why"] != errNotHere.Error() {
		t.Fatal("accepting needs the quest giver nearby")
	}
	standBy(t, w, p, q.GiverID())
	w.Handle(p, Input{T: "quest", Op: "accept", Key: q.ID})
	if p.quests.Active[q.ID] == nil || conn.last("sys")["cue"] != "quest" {
		t.Fatal("accept adds the quest and plays its cue")
	}

	w.Handle(p, Input{T: "quest", Op: "talk", NPC: "lorekeeper:eldoria"})
	w.Handle(p, Input{T: "quest", Op: "talk", NPC: "merchant:eldoria"}) // too far: no credit
	if got := p.quests.Active[q.ID].P; got[0] != 1 || got[2] != 0 {
		t.Fatalf("talk credits only the NPC you stand by: %v", got)
	}
	w.Handle(p, Input{T: "quest", Op: "turnin", Key: q.ID})
	if conn.last("no")["why"] != errQuestNotDone.Error() {
		t.Fatal("an unfinished quest cannot be handed in")
	}

	for _, npc := range []string{"merchant:eldoria", "banker:eldoria"} {
		standBy(t, w, p, npc)
		w.Handle(p, Input{T: "quest", Op: "talk", NPC: npc})
	}
	for _, o := range q.Objectives {
		if o.Kind == "visit" {
			w.mu.Lock()
			p.x, p.y = o.X, o.Y
			w.questVisit(p)
			w.mu.Unlock()
		}
	}
	if !w.deps.Data.Quests.Ready(p.quests, q) {
		t.Fatalf("every objective done: %v", p.quests.Active[q.ID].P)
	}

	gold, exp, level := p.char.Gold, p.char.Exp, p.char.Level
	standBy(t, w, p, q.GiverID())
	w.Handle(p, Input{T: "quest", Op: "turnin", Key: q.ID})
	if p.quests.Active[q.ID] != nil || p.quests.Done[q.ID].N != 1 || conn.last("sys")["cue"] != "questdone" {
		t.Fatal("turn-in closes the quest")
	}
	if p.char.Gold != gold+q.Reward.Gold || (p.char.Exp == exp && p.char.Level == level) || p.rep["crown"] != 100 {
		t.Fatalf("reward: gold %d exp %d rep %v", p.char.Gold, p.char.Exp, p.rep)
	}
	w.saves.Wait()
	if len(fp.saves[c.ID].Quests) < 10 || string(fp.saves[c.ID].Rep) != `{"crown":100}` {
		t.Fatal("the quest log and reputation are saved")
	}
}

func TestKillsAdvanceQuestsAndTrialsRaiseStage(t *testing.T) {
	w, _, c := setup(t)
	c.Quests = []byte(`{"active":{"side_eldoria":{"p":[5,0]},"gone_quest":{"p":[1]}},"done":{"prog_knight_2":{"n":1}}}`)
	p := w.Join(&fakeConn{}, c)
	if p.quests.Active["gone_quest"] != nil || p.char.Stage != 2 {
		t.Fatalf("join drops unknown quests and derives the stage: stage %d", p.char.Stage)
	}
	w.mu.Lock()
	w.questKill(p, "mossling")
	w.questKill(p, "mossling")
	w.questKill(p, "boar")
	w.mu.Unlock()
	if got := p.quests.Active["side_eldoria"].P; got[0] != 6 || got[1] != 1 {
		t.Fatalf("kills advance and cap: %v", got)
	}
}

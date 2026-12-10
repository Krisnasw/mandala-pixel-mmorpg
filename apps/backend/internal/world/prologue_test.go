package world

import (
	"strings"
	"testing"
	"time"
)

const playLife = `{"pro":{"st":"play","cp":0,"rw":0}}`

// proTick runs the story one step at the clock's time.
func proTick(w *World) {
	w.mu.Lock()
	w.tickPro(w.nowMs())
	w.mu.Unlock()
}

// proGo puts the player at a named spot of the prologue zone.
func proGo(w *World, p *Player, spot string) {
	w.mu.Lock()
	p.x, p.y = proPos(spot)
	w.mu.Unlock()
}

// proKillAll kills what is alive in the player's prologue zone.
func proKillAll(w *World, p *Player) {
	w.mu.Lock()
	for _, m := range p.zone.monsters {
		if m.alive() {
			p.zone.hurtMonster(m, p, m.hp, w.nowMs())
		}
	}
	w.mu.Unlock()
}

func proStage(p *Player) string { return proStages[p.pr.stage] }

func wantRefusal(t *testing.T, conn *fakeConn, want error) {
	t.Helper()
	if got := conn.last("no"); got == nil || got["why"] != want.Error() {
		t.Fatalf("refusal = %v, want %q", got, want)
	}
	conn.msgs = nil
}

func TestNewCharacterStartsInThePrologue(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, playLife)
	if p.pr == nil || p.zone.def.ID != proZoneID || conn.last("welcome")["zone"] != proZoneID {
		t.Fatalf("starts in Emberwatch: %v", p.zone.def.ID)
	}
	if w.zones[proZoneID] != nil || len(p.zone.monsters) != 0 {
		t.Fatal("the zone is the player's own copy")
	}
	if v := conn.last("pro")["v"].(map[string]any); v["s"] != "open" || v["i"] != 0.0 || v["n"] != 15.0 {
		t.Fatalf("the story opens with its scene: %v", v)
	}
	if lf := conn.last("life")["life"].(map[string]any)["pro"].(map[string]any); lf["st"] != "play" {
		t.Fatalf("the client reads life.pro: %v", lf)
	}
	if x, y := p.x, p.y; x != 0 && y != 0 && p.zone.def.Blocked(x, y) {
		t.Fatal("start on open ground")
	}
}

func TestProRefusalsInsideTheStory(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, playLife)
	w.Handle(p, Input{T: "in", S: 5, X: 1, R: 1})
	wantRefusal(t, conn, errProFrozen)
	if p.ack != 5 {
		t.Fatal("a refused step is still acknowledged")
	}
	for _, in := range []Input{{T: "dng", Op: "enter"}, {T: "party", Op: "invite"}, {T: "eco", Op: "list"}} {
		w.Handle(p, in)
		wantRefusal(t, conn, errProNot)
	}
	w.Handle(p, Input{T: "obj", Op: "recall"})
	wantRefusal(t, conn, errProFinish)
	w.Handle(p, Input{T: "pro", Op: "replay"})
	wantRefusal(t, conn, errProIn)
	w.Handle(p, Input{T: "pro", Op: "talk"})
	wantRefusal(t, conn, errProNobody)

	w.Handle(p, Input{T: "pro", Op: "seen"})
	proGo(w, p, "spawn")
	w.Handle(p, Input{T: "pro", Op: "take"}) // not the sword's stage: nothing happens
	if proStage(p) != "walk" {
		t.Fatalf("seen moves on: %s", proStage(p))
	}
	proGo(w, p, "court")
	proTick(w)
	w.Handle(p, Input{T: "pro", Op: "take"})
	wantRefusal(t, conn, errProSword)
	if len(p.bag.Inv) != 0 {
		t.Fatal("nothing taken from afar")
	}
}

func TestPrologueRunsToTheWake(t *testing.T) {
	w, p, conn, clock, fp := joinLife(t, playLife)
	pr := p.pr
	w.Handle(p, Input{T: "pro", Op: "seen"})
	proGo(w, p, "court")
	proTick(w)
	if proStage(p) != "loot" {
		t.Fatalf("the courtyard leads to the sword: %s", proStage(p))
	}
	proGo(w, p, "sword")
	w.Handle(p, Input{T: "pro", Op: "take"})
	if _, ok := p.bag.Eq["weapon"]; ok || len(p.bag.Inv) != 1 || proStage(p) != "equip" {
		t.Fatalf("the sword goes into the bag: %v %s", p.bag.Inv, proStage(p))
	}
	w.Handle(p, Input{T: "inv", Op: "equip", UID: p.bag.Inv[0].UID})
	proTick(w)
	if proStage(p) != "basic" || pr.of != 3 || pr.left() != 3 {
		t.Fatalf("equipping starts the hounds: %s %d", proStage(p), pr.of)
	}
	if v := conn.last("pro")["v"].(map[string]any); v["of"] != 3.0 || v["k"] != 0.0 || v["mx"] == nil {
		t.Fatalf("the tracker: %v", v)
	}
	proKillAll(w, p)
	proTick(w)
	if proStage(p) != "skill" || p.build.Skills[w.skillOf(p)] != 1 || p.life.Pro.SK != 1 {
		t.Fatalf("the first skill is taught: %s %v", proStage(p), p.build.Skills)
	}
	if p.char.Exp != 0 || p.char.Gold != 0 {
		t.Fatal("the hounds give nothing")
	}
	w.mu.Lock()
	p.cdReady["any"] = clock.Now().UnixMilli() + 5000
	w.mu.Unlock()
	proTick(w)
	if proStage(p) != "lock" {
		t.Fatalf("a cast moves on: %s", proStage(p))
	}
	for _, want := range []string{"dodge", "knight"} {
		proKillAll(w, p)
		proTick(w)
		if proStage(p) != want {
			t.Fatalf("stage = %s, want %s", proStage(p), want)
		}
	}
	w.Handle(p, Input{T: "pro", Op: "talk"})
	wantRefusal(t, conn, errProNobody) // too far from Ser Kael
	proGo(w, p, "knight")
	w.Handle(p, Input{T: "pro", Op: "talk"})
	if conn.last("pro")["v"].(map[string]any)["talk"] != true {
		t.Fatal("Ser Kael speaks")
	}
	clock.Add(proTalkMs * time.Millisecond)
	proTick(w)
	if proStage(p) != "potion" || p.hp > p.stats.MaxHP*proFirstPct+1 {
		t.Fatalf("the knight's potions: %s hp %v", proStage(p), p.hp)
	}
	potions := 0
	for _, it := range p.bag.Inv {
		if it.Base == "hp_potion" {
			potions += it.Qty
		}
	}
	if potions != 3 {
		t.Fatalf("three potions: %d", potions)
	}
	w.Handle(p, Input{T: "inv", Op: "use", UID: func() string {
		for _, it := range p.bag.Inv {
			if it.Base == "hp_potion" {
				return it.UID
			}
		}
		return ""
	}()})
	proTick(w)
	if proStage(p) != "pack" {
		t.Fatalf("drinking moves on: %s", proStage(p))
	}
	proKillAll(w, p)
	proTick(w)
	baseHP := p.stats.MaxHP
	proGo(w, p, "mage")
	w.Handle(p, Input{T: "pro", Op: "talk"})
	clock.Add(proTalkMs * time.Millisecond)
	proTick(w)
	if proStage(p) != "dragon" || !pr.blessed || pr.boss == nil || p.stats.MaxHP <= baseHP {
		t.Fatalf("the blessing and the dragon: %s", proStage(p))
	}
	if p.life.Pro.CP != stDragon {
		t.Fatalf("the checkpoint follows the story: %d", p.life.Pro.CP)
	}

	// The dragon cannot kill: blows leave one health until the scripted fall.
	w.mu.Lock()
	p.zone.hurtPlayer(p, 1_000_000, w.nowMs())
	w.mu.Unlock()
	if !p.alive() || p.hp != 1 {
		t.Fatalf("nobody falls early: hp %v", p.hp)
	}
	proTick(w) // Ser Kael heals
	if p.hp < p.stats.MaxHP*0.6 || conn.last("pro")["ev"] != "ally" {
		t.Fatalf("Ser Kael keeps the player standing: %v", p.hp)
	}
	w.mu.Lock()
	pr.boss.state = chase
	w.mu.Unlock()
	proTick(w) // the hold-on timer starts
	if f := conn.last("pro")["v"].(map[string]any)["f"]; f != 60.0 {
		t.Fatalf("hold on: %v", f)
	}
	clock.Add(proHoldMs * time.Millisecond)
	proTick(w)
	if proStage(p) != "finale" {
		t.Fatalf("the finale: %s", proStage(p))
	}
	clock.Add(proFinaleMs * time.Millisecond)
	proTick(w)
	if v := conn.last("pro"); v["ev"] != "fall" || v["v"].(map[string]any)["down"] != true {
		t.Fatalf("the player is struck down: %v", v)
	}
	w.Handle(p, Input{T: "in", S: 9, X: 1})
	wantRefusal(t, conn, errProFrozen)
	clock.Add(proFallMs * time.Millisecond)
	proTick(w)

	// The wake: Eldoria, the reward, the main quest, the saved state.
	if p.pr != nil || p.zone.def.ID != StartZone || len(w.zones) != 1 {
		t.Fatalf("awake in Eldoria: %v %v", p.zone.def.ID, len(w.zones))
	}
	if wk := conn.last("pro"); wk["ev"] != "wake" || wk["v"] != nil {
		t.Fatalf("the wake event: %v", wk)
	}
	if p.life.Pro.St != "done" || p.life.Pro.RW != 1 || p.life.J.C["prologue"] != 1 || p.quests.Active[proQuest] == nil {
		t.Fatalf("the reward: %+v %v", p.life.Pro, p.life.J.C)
	}
	if p.hp != p.stats.MaxHP || p.pr != nil {
		t.Fatal("awake at full health without the blessing")
	}
	w.saves.Wait()
	if got := fp.saves[p.char.ID]; got.Zone != StartZone || !strings.Contains(string(got.Life), `"st":"done"`) {
		t.Fatalf("saved: %s %s", got.Zone, got.Life)
	}
}

func TestPrologueResumesAtItsCheckpoint(t *testing.T) {
	w, p, _, _, fp := joinLife(t, `{"pro":{"st":"play","cp":8,"rw":0}}`)
	if p.pr == nil || proStage(p) != "knight" {
		t.Fatalf("resumes where it left off: %v", p.pr)
	}
	w.Leave(p)
	if len(w.zones) != 1 {
		t.Fatal("the private zone closes with its player")
	}
	w.saves.Wait()
	_ = fp
	// A fight lost to a crash restarts from the dragon's start, not from the finale.
	_, p2, _, _, _ := joinLife(t, `{"pro":{"st":"play","cp":13,"rw":0}}`)
	if proStage(p2) != "dragon" {
		t.Fatalf("the finale resumes at the dragon: %s", proStage(p2))
	}
}

func TestSkippedPrologueRewardsOnce(t *testing.T) {
	_, p, _, _, _ := joinLife(t, `{"pro":{"st":"skip","cp":0,"rw":0}}`)
	if p.pr != nil || p.zone.def.ID != StartZone {
		t.Fatal("a skip starts in Eldoria")
	}
	if p.life.Pro.RW != 1 || p.life.J.C["prologue"] != 1 || p.quests.Active[proQuest] == nil {
		t.Fatalf("the skip keeps the reward: %+v %v", p.life.Pro, p.life.J.C)
	}
}

func TestReplayGivesNoRewardAndReturns(t *testing.T) {
	w, p, conn, clock, _ := joinLife(t, `{"pro":{"st":"done","cp":14,"rw":1}}`)
	if p.pr != nil {
		t.Fatal("a finished prologue is not replayed on its own")
	}
	x, y := p.x, p.y
	w.Handle(p, Input{T: "pro", Op: "replay"})
	if p.pr == nil || !p.pr.replay || p.zone.def.ID != proZoneID {
		t.Fatalf("the replay starts: %v", conn.last("no"))
	}
	if v := conn.last("pro")["v"].(map[string]any); v["rp"] != true {
		t.Fatalf("the client is told it is a replay: %v", v)
	}
	if p.life.Pro.St != "done" {
		t.Fatal("a replay leaves the saved state alone")
	}
	w.Handle(p, Input{T: "pro", Op: "seen"})
	w.mu.Lock()
	w.proEnter(p.pr, stFinale)
	w.mu.Unlock()
	clock.Add(proFinaleMs * time.Millisecond)
	proTick(w)
	clock.Add(proFallMs * time.Millisecond)
	proTick(w)
	if p.pr != nil || p.zone.def.ID != StartZone || p.x != x || p.y != y {
		t.Fatalf("back where it began: %v %v,%v", p.zone.def.ID, p.x, p.y)
	}
	if wk := conn.last("pro"); wk["ev"] != "wake" {
		t.Fatal("the wake is shown")
	}
	if p.life.J.C["prologue"] != 0 || p.quests.Active[proQuest] != nil {
		t.Fatal("a replay pays nothing")
	}
}

func TestReplayRefusals(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{"pro":{"st":"done","cp":14,"rw":1}}`)
	w.mu.Lock()
	w.partySeq++
	pt := &party{id: w.partySeq, leader: p.char.ID, members: []int64{p.char.ID}}
	w.parties[pt.id] = pt
	p.party = pt.id
	w.mu.Unlock()
	w.Handle(p, Input{T: "pro", Op: "replay"})
	wantRefusal(t, conn, errProWhere)
	if p.pr != nil {
		t.Fatal("no replay in a party")
	}
}

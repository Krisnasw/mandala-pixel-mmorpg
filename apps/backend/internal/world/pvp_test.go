package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/pvp"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

const (
	depthZone = "x_frostveil"
	clock0    = int64(1_000_000) // the test clock's fixed "now" (setup)
)

// openSpot is a walkable pixel of a zone outside its town and sanctuary, near tile (tx, ty).
func openSpot(t *testing.T, w *World, zone string, tx int) (float64, float64) {
	t.Helper()
	z := w.deps.Data.Zones[zone]
	for ; tx < z.W-2; tx++ {
		x, y := gamedata.TileCenter(tx), gamedata.TileCenter(60)
		if !z.Blocked(x, y) && !z.Blocked(x+30, y) && !w.deps.Data.InTown(zone, x, y) && !w.deps.Data.InSanctuary(zone, x, y) {
			return x, y
		}
	}
	t.Fatalf("no open spot in %s", zone)
	return 0, 0
}

// pvpPair puts two level 30 predators 30 px apart in the Depths of Frostveil, away from the sanctuary.
func pvpPair(t *testing.T) (*World, *fakeProgress, *Player, *Player, *fakeConn, *fakeConn) {
	t.Helper()
	w, fp, c := setup(t)
	x, y := openSpot(t, w, depthZone, 50)
	c.Level, c.Zone, c.X, c.Y, c.HasPos = 30, depthZone, x, y, true
	ca, cb := &fakeConn{}, &fakeConn{}
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name, c2.X = 2, "u-2", "Bran", x+30
	b := w.Join(cb, c2)
	if a.zone.def.ID != depthZone || b.zone != a.zone {
		t.Fatalf("both must join the Depths, got %s", a.zone.def.ID)
	}
	w.Handle(a, Input{T: "pvp", Op: "pmode", Mode: "predator"})
	w.Handle(b, Input{T: "pvp", Op: "pmode", Mode: "predator"})
	return w, fp, a, b, ca, cb
}

// swing has a attack b until b is dead or n ticks pass.
func swing(w *World, a, b *Player, n int) {
	a.seen[b.char.ID] = true
	w.Handle(a, Input{T: "tgt", ID: b.char.ID})
	w.Handle(a, Input{T: "act", K: 0})
	for i := range n {
		if !b.alive() {
			return
		}
		w.mu.Lock()
		w.tick(clock0 + int64(i)*50)
		w.mu.Unlock()
	}
}

func TestPvpKillInTheDepths(t *testing.T) {
	w, fp, a, b, ca, cb := pvpPair(t)
	b.hp = 1
	exp, gold, bag := b.char.Exp, b.char.Gold, len(b.bag.Inv)
	swing(w, a, b, 60)
	if b.alive() || b.deadUntil == 0 {
		t.Fatalf("b must be dead: hp %v, %v", b.hp, ca.last("no"))
	}
	if a.pvp.Kills != 1 || a.pvp.Honor != pvp.HonorPerKill || a.streak != 1 || b.pvp.Deaths != 1 || b.pvp.Kills != 0 {
		t.Fatalf("record: a %+v streak %d, b %+v", a.pvp, a.streak, b.pvp)
	}
	if !a.hostile() {
		t.Fatal("striking a player who was not hostile makes the attacker hostile")
	}
	if b.hostile() || b.tagUntil == 0 || a.tagUntil == 0 {
		t.Fatalf("both are tagged and the victim is not hostile: tags %d %d", a.tagUntil, b.tagUntil)
	}
	if b.char.Exp != exp || b.char.Gold != gold || len(b.bag.Inv) != bag {
		t.Fatal("dying to a player costs no EXP or gold, and an empty bag drops nothing")
	}
	w.saves.Wait()
	if s := fp.saves[a.char.ID]; s.PvpKills != 1 || s.Honor != 10 {
		t.Fatalf("the killer's record must be saved: %+v", s)
	}
	if s := fp.saves[b.char.ID]; s.PvpDeaths != 1 {
		t.Fatalf("the victim's record must be saved: %+v", s)
	}
	if ca.last("sys") == nil || cb.last("sys") == nil {
		t.Fatal("both are told about the kill")
	}

	// the same victim again within 10 minutes pays no honour, the kill still counts
	w.mu.Lock()
	b.zone.revive(b)
	b.hp = 1
	b.tagUntil, b.x, b.y = 0, a.x+30, a.y
	w.mu.Unlock()
	swing(w, a, b, 60)
	if a.pvp.Kills != 2 || a.pvp.Honor != 10 || a.streak != 2 || b.pvp.Deaths != 2 {
		t.Fatalf("repeat kill: a %+v streak %d, b %+v", a.pvp, a.streak, b.pvp)
	}

	// leaving saves the record
	w.Leave(a)
	w.saves.Wait()
	if s := fp.saves[a.char.ID]; s.PvpKills != 2 || s.Honor != 10 {
		t.Fatalf("logout saves the record: %+v", s)
	}
}

func TestPvpWeakVictimPaysNoHonour(t *testing.T) {
	w, _, a, b, _, _ := pvpPair(t)
	w.mu.Lock()
	b.char.Level = a.char.Level - pvp.HonorLevelGap
	b.hp = 1
	w.mu.Unlock()
	swing(w, a, b, 60)
	if a.pvp.Kills != 1 || a.pvp.Honor != 0 {
		t.Fatalf("a weak victim counts as a kill but pays no honour: %+v", a.pvp)
	}
}

func TestPvpBountyStartsAndEnds(t *testing.T) {
	w, _, a, b, ca, cb := pvpPair(t)
	w.mu.Lock()
	a.streak = pvp.BountyStreak - 1
	b.hp = 1
	w.mu.Unlock()
	swing(w, a, b, 60)
	if !a.bounty || a.streak != pvp.BountyStreak {
		t.Fatalf("the fifth kill in a row puts a bounty on the killer: streak %d", a.streak)
	}
	w.mu.Lock()
	w.tick(clock0 + 5000)
	w.mu.Unlock()
	marks, _ := cb.last("bounty")["marks"].([]any)
	if len(marks) != 1 {
		t.Fatalf("bounty marks go to the zone: %v", cb.last("bounty"))
	}
	m := marks[0].(map[string]any)
	if m["id"] != float64(a.char.ID) || m["name"] != "Tess" || m["n"] != float64(pvp.BountyStreak) || m["x"] == nil || m["y"] == nil {
		t.Fatalf("mark shape {id, name, n, x, y}: %v", m)
	}

	// b comes back and ends it: a is hostile, so a prepared b may hit it too
	w.mu.Lock()
	b.zone.revive(b)
	b.tagUntil, b.x, b.y, b.pvpMode = 0, a.x+30, a.y, pvp.Prepared
	a.hp, a.target, a.attacking = 1, 0, false
	w.mu.Unlock()
	honor := b.pvp.Honor
	swing(w, b, a, 60)
	if a.alive() || a.bounty || a.streak != 0 {
		t.Fatalf("the death ends the streak and the bounty: alive %v bounty %v", a.alive(), a.bounty)
	}
	if got := b.pvp.Honor - honor; got != pvp.BountyHonor && got != pvp.BountyHonor+pvp.HonorPerKill {
		t.Fatalf("ending a bounty pays %d honour (plus the kill's), got %d", pvp.BountyHonor, got)
	}
	if marks, _ := ca.last("bounty")["marks"].([]any); len(marks) != 0 {
		t.Fatalf("the marks are cleared: %v", ca.last("bounty"))
	}
}

func TestPvpDamageIsScaled(t *testing.T) {
	if pvpDamage(100) != 60 || pvpDamage(1) != 1 || pvpDamage(0) != 0 {
		t.Fatalf("damage to players is x0.6 (at least 1): %d %d %d", pvpDamage(100), pvpDamage(1), pvpDamage(0))
	}
	w, _, a, b, _, _ := pvpPair(t)
	w.mu.Lock()
	defer w.mu.Unlock()
	before := b.hp
	w.hitPlayer(a, b, combat.Hit{Amount: 100}, clock0)
	if before-b.hp != 60 {
		t.Fatalf("a 100 hit takes 60 hp, took %v", before-b.hp)
	}
}

// blockedWhy has a try to attack b and returns the refusal ("" when the swing started).
func blockedWhy(w *World, a, b *Player, ca *fakeConn) string {
	ca.msgs = nil
	a.seen[b.char.ID] = true // the client was sent this nearby player (interest management)
	w.Handle(a, Input{T: "tgt", ID: b.char.ID})
	w.Handle(a, Input{T: "act", K: 0})
	if no := ca.last("no"); no != nil {
		return no["why"].(string)
	}
	if !a.attacking {
		return "no swing and no refusal"
	}
	w.Handle(a, Input{T: "tgt", ID: 0})
	return ""
}

func TestPvpIsBlockedByTheRules(t *testing.T) {
	w, _, a, b, ca, _ := pvpPair(t)
	if why := blockedWhy(w, a, b, ca); why != "" {
		t.Fatalf("open ground must allow it: %q", why)
	}
	sx, sy := gamedata.TileCenter(w.deps.Data.Zones[depthZone].Sanctuary.TX), gamedata.TileCenter(w.deps.Data.Zones[depthZone].Sanctuary.TY)
	cases := []struct {
		name string
		edit func()
		undo func()
		want string
	}{
		{"party", func() { a.party, b.party = 5, 5 }, func() { a.party, b.party = 0, 0 }, "You cannot attack a member of your party"},
		{"guild", func() { w.guildOfChar[a.char.ID], w.guildOfChar[b.char.ID] = 9, 9 },
			func() { delete(w.guildOfChar, a.char.ID); delete(w.guildOfChar, b.char.ID) }, "You cannot attack a member of your guild"},
		{"peaceful", func() { a.pvpMode = pvp.Peaceful }, func() { a.pvpMode = pvp.Predator }, "You are in peaceful mode"},
		{"prepared against a calm player", func() { a.pvpMode = pvp.Prepared }, func() { a.pvpMode = pvp.Predator },
			"That player is not hostile (you are in prepared mode)"},
		{"victim in the sanctuary", func() { b.x, b.y = sx, sy }, func() { b.x, b.y = a.x+30, a.y }, "That player is in the sanctuary"},
		{"attacking from the sanctuary", func() { a.x, a.y = sx, sy }, func() { a.x, a.y = b.x-30, b.y }, "You cannot fight from the sanctuary"},
		{"dead victim", func() { b.deadUntil = clock0 + 10_000 }, func() { b.deadUntil = 0 }, errNotThere.Error()},
	}
	for _, c := range cases {
		c.edit()
		if got := blockedWhy(w, a, b, ca); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		c.undo()
	}

	// prepared may hit a hostile player; a tagged victim loses the sanctuary's protection
	a.pvpMode = pvp.Prepared
	w.makeHostile(b, clock0)
	if why := blockedWhy(w, a, b, ca); why != "" {
		t.Errorf("prepared against a hostile player: %q", why)
	}
	a.pvpMode = pvp.Predator
	b.x, b.y, b.tagUntil = sx, sy, clock0+pvp.TagMs
	if why := blockedWhy(w, a, b, ca); why != "" {
		t.Errorf("a tagged player is not safe in the sanctuary: %q", why)
	}
}

func TestPvpIsRefusedOutsideTheDepths(t *testing.T) {
	for _, zone := range []string{"eldoria", "starfields"} { // a town, and a field zone
		w, _, c := setup(t)
		c.Level = 30
		ca, cb := &fakeConn{}, &fakeConn{}
		a := w.Join(ca, c)
		c2 := c
		c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
		b := w.Join(cb, c2)
		w.mu.Lock()
		if zone != "eldoria" {
			x, y := openSpot(t, w, zone, 90)
			w.transfer(a, zone, x, y)
			w.transfer(b, zone, x+30, y)
		}
		a.pvpMode, b.pvpMode = pvp.Predator, pvp.Predator
		w.mu.Unlock()
		if why := blockedWhy(w, a, b, ca); why != "Fighting other players is not allowed here" {
			t.Errorf("%s: %q", zone, why)
		}
	}
}

func TestPvpAreaSkillAndStatusNerf(t *testing.T) {
	w, _, a, b, _, _ := pvpPair(t)
	// a third player in a's party stands in the blast too
	cc := &fakeConn{}
	c3 := Character{ID: 3, UUID: "u-3", Name: "Cora", Job: "knight", Stage: 1, Level: 30, Zone: depthZone, X: a.x, Y: a.y + 30, HasPos: true}
	third := w.Join(cc, c3)
	w.mu.Lock()
	a.party, third.party = 5, 5
	a.build.Skills["aegis_wave"] = 1
	a.res = a.stats.MaxRes
	hpB, hpC := b.hp, third.hp
	w.mu.Unlock()
	w.Handle(a, Input{T: "use", A: "aegis_wave"})
	if b.hp >= hpB {
		t.Fatalf("an area skill hurts the player in reach: %v", b.hp)
	}
	if third.hp != hpC {
		t.Fatal("a party member is never hit by an area skill")
	}
	idx, def := w.deps.Data.Abilities.Status("enfeeble")
	f := b.fx[idx]
	if f == nil {
		t.Fatalf("the skill's status lands on the player: %v", b.fx)
	}
	if want := int64(def.Ms * pvp.StatusMul); f.until-clock0 != want || f.pow != def.Pow*pvp.StatusMul {
		t.Fatalf("status against a player: power %v duration %d, want %v and %d", f.pow, f.until-clock0, def.Pow*pvp.StatusMul, want)
	}
	if !a.hostile() || a.tagUntil == 0 || b.tagUntil == 0 {
		t.Fatal("a skill hit tags both and makes a striker of a calm player hostile")
	}
}

func TestPvpSkillIsBlockedInSafeGround(t *testing.T) {
	w, _, c := setup(t)
	c.Level = 30
	c.Build = []byte(`{"skills":{"aegis_wave":1}}`)
	a := w.Join(&fakeConn{}, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name, c2.Build = 2, "u-2", "Bran", nil
	b := w.Join(&fakeConn{}, c2)
	w.mu.Lock()
	a.pvpMode, a.res = pvp.Predator, a.stats.MaxRes
	hp := b.hp
	w.mu.Unlock()
	w.Handle(a, Input{T: "use", A: "aegis_wave"})
	if b.hp != hp || len(b.fx) != 0 {
		t.Fatal("a skill must not hurt a player in a safe zone")
	}
}

func TestDepthsPortalAsksFirstAndHonoursTheGate(t *testing.T) {
	w, _, c := setup(t)
	c.Level, c.Zone, c.HasPos = 30, "frostveil", true
	c.X, c.Y = openSpot(t, w, "frostveil", 60)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	if p.zone.def.ID != "frostveil" {
		t.Fatalf("joined %s", p.zone.def.ID)
	}

	w.mu.Lock()
	p.char.Level = 17 // below the Depths' gate (their host's minimum level, 18)
	w.mu.Unlock()
	stepOnPortal(t, w, p, depthZone)
	if why, _ := conn.last("no")["why"].(string); why != "The Depths open at level 18" || conn.last("depthask") != nil {
		t.Fatalf("the gate refuses first: %q", why)
	}

	w.mu.Lock()
	p.char.Level, p.onPortal = 30, false
	w.mu.Unlock()
	stepOnPortal(t, w, p, depthZone)
	ask := conn.last("depthask")
	if ask == nil || ask["zone"] != depthZone || ask["level"] != float64(18) || p.zone.def.ID != "frostveil" {
		t.Fatalf("stepping on the portal asks, and does not travel: %v in %s", ask, p.zone.def.ID)
	}
	w.Handle(p, Input{T: "depth", Op: "enter"})
	if p.zone.def.ID != depthZone || conn.last("welcome")["zone"] != depthZone || conn.last("bounty") == nil {
		t.Fatalf("depth enter travels: %s", p.zone.def.ID)
	}
	w.Handle(p, Input{T: "depth", Op: "enter"}) // nothing pending now
	if p.zone.def.ID != depthZone {
		t.Fatal("a second confirm must do nothing")
	}

	// no recall from open PvP ground, and no leaving while tagged
	conn.msgs = nil
	w.Handle(p, Input{T: "obj", Op: "recall"})
	if conn.last("no")["why"] != errNoRecallPvp.Error() || p.zone.def.ID != depthZone {
		t.Fatalf("recall: %v", conn.last("no"))
	}
	w.mu.Lock()
	p.tagUntil = clock0 + 5_000
	w.mu.Unlock()
	conn.msgs = nil
	stepOnPortal(t, w, p, "frostveil")
	if conn.last("no")["why"] != errNoLeavePvp.Error() || p.zone.def.ID != depthZone {
		t.Fatalf("a tagged player cannot leave: %v", conn.last("no"))
	}
	w.mu.Lock()
	p.tagUntil, p.onPortal = 0, false
	w.mu.Unlock()
	stepOnPortal(t, w, p, "frostveil")
	if p.zone.def.ID != "frostveil" {
		t.Fatal("an untagged player leaves freely")
	}
}

func TestDepthsMonstersAreTougher(t *testing.T) {
	w, _, _ := setup(t)
	w.mu.Lock()
	defer w.mu.Unlock()
	depth, host := w.zone(depthZone), w.zone("frostveil")
	for _, m := range depth.monsters {
		base := w.deps.Data.Monsters[m.def.ID]
		if m.def.Level != base.Level+3 || m.def.HP <= base.HP || m.hp != m.def.HP || m.def.Atk <= base.Atk {
			t.Fatalf("%s in the Depths: %+v from %+v", m.def.ID, m.def, base)
		}
	}
	for _, m := range host.monsters {
		if m.def != w.deps.Data.Monsters[m.def.ID] {
			t.Fatal("the host region keeps the shared definitions")
		}
	}
}

func TestPvpOpsAndRank(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	if p.mode() != pvp.Prepared {
		t.Fatal("prepared is the default mode")
	}
	w.Handle(p, Input{T: "pvp", Op: "pmode", Mode: "peaceful"})
	w.Handle(p, Input{T: "pvp", Op: "pmode", Mode: "berserk"})
	if p.mode() != pvp.Peaceful {
		t.Fatalf("a bad mode is ignored: %q", p.pvpMode)
	}
	p.pvp = pvpState{Kills: 3, Deaths: 1, Honor: 25}
	w.Handle(p, Input{T: "pvp", Op: "rank", By: "rating"})
	me, _ := conn.last("pvprank")["me"].(map[string]any)
	if me == nil || me["kills"] != float64(3) || me["deaths"] != float64(1) || me["honor"] != float64(25) {
		t.Fatalf("pvprank: %v", conn.last("pvprank"))
	}
	w.Handle(p, Input{T: "pvp", Op: "nonsense"})
	if conn.last("no")["why"] != errNotYet.Error() {
		t.Fatal("unknown ops are refused")
	}
}

func TestPvpDamageOverTimeIsHalvedAndCredited(t *testing.T) {
	w, _, a, b, _, _ := pvpPair(t)
	w.mu.Lock()
	a.char.Job = "assassin"
	a.recalcStats(w.deps.Data)
	a.build.Skills["fan_of_knives"] = 1
	a.res = a.stats.MaxRes
	w.mu.Unlock()
	w.Handle(a, Input{T: "use", A: "fan_of_knives"})
	idx, def := w.deps.Data.Abilities.Status("poison")
	f := b.fx[idx]
	if f == nil || f.dps <= 0 {
		t.Fatalf("poison must land: %v", b.fx)
	}
	if want := def.Dot * max(a.stats.Atk, a.stats.Matk) * pvp.StatusMul; f.dps != want {
		t.Fatalf("damage over time on a player is halved: %v, want %v", f.dps, want)
	}
	hp := b.hp
	w.mu.Lock()
	w.tick(clock0 + dotTickMs + 100)
	w.mu.Unlock()
	if b.hp >= hp {
		t.Fatal("the poison ticks on the player")
	}

	// the sanctuary stops it: the attacker may not hurt a calm player there
	w.mu.Lock()
	b.x, b.y, b.tagUntil, a.tagUntil = gamedata.TileCenter(w.deps.Data.Zones[depthZone].Sanctuary.TX), gamedata.TileCenter(w.deps.Data.Zones[depthZone].Sanctuary.TY), 0, 0
	hp = b.hp
	w.tick(clock0 + 2*dotTickMs + 200)
	w.mu.Unlock()
	if b.hp < hp {
		t.Fatalf("no damage over time in the sanctuary: %v -> %v", hp, b.hp)
	}
}

// seqRand rolls the given values in turn, then 0.999 (every chance fails).
type seqRand struct{ v []float64 }

func (r *seqRand) Float64() float64 {
	if len(r.v) == 0 {
		return 0.999
	}
	x := r.v[0]
	r.v = r.v[1:]
	return x
}
func (r *seqRand) Int64N(n int64) int64 { return 0 }

func sword(bound int) item.Item {
	return item.Item{Base: "greatsword", Ilvl: 1, Aff: []item.Affix{}, Qty: 1, Bd: bound}
}

func TestPvpDeathDropsBagStacksToTheKiller(t *testing.T) {
	w, fp, a, b, ca, cb := pvpPair(t)
	ft := &fakeTrader{progress: fp}
	w.deps.Trades = ft
	w.mu.Lock()
	a.bag, b.bag = item.NewBag(), item.NewBag()
	r := w.deps.Data.Items
	r.Add(&b.bag, []item.Item{{Base: "hp_potion", Qty: 5}, sword(0), sword(1), sword(0), {Base: "mana_potion", Qty: 2}}, newUID)
	worn := item.Item{Base: "longsword", Ilvl: 1, Aff: []item.Affix{}, Qty: 1, Bd: 1}
	b.bag.Eq["weapon"] = worn
	b.char.Gold, b.char.Exp = 700, 55
	// rolls in bag order: potion drops, free sword stays, bound sword is never rolled, last sword drops, mp potion stays
	w.deps.Rand = &seqRand{[]float64{0.1, 0.5, 0.2, 0.9}}
	w.pvpKill(a, b, clock0)
	w.mu.Unlock()
	w.saves.Wait()

	if got := bases(a.bag.Inv); len(got) != 2 || got[0] != "hp_potion" || got[1] != "greatsword" {
		t.Fatalf("killer bag: %v", got)
	}
	if got := bases(b.bag.Inv); len(got) != 3 || got[0] != "greatsword" || got[1] != "greatsword" || got[2] != "mana_potion" || b.bag.Inv[1].Bd == 0 {
		t.Fatalf("victim keeps the unrolled, the bound and the unlucky stacks: %v", got)
	}
	if b.bag.Eq["weapon"].Base != "longsword" || b.char.Gold != 700 || b.char.Exp != 55 {
		t.Fatal("worn gear, gold and EXP are untouched")
	}
	if loot := ca.last("loot"); loot == nil || len(loot["items"].([]any)) != 2 {
		t.Fatalf("the killer is told with a loot message: %v", loot)
	}
	if cb.last("inv") == nil || ca.last("inv") == nil {
		t.Fatal("both bags are resent")
	}
	if len(ft.settled) != 1 || len(ft.settled[0][0].Progress.Inventory) == 0 || len(ft.settled[0][1].Progress.Inventory) == 0 {
		t.Fatalf("both bags are saved in one transaction: %d", len(ft.settled))
	}
	if sys := cb.last("sys"); sys == nil {
		t.Fatal("the victim is told what was lost")
	}
}

func TestPvpDeathFullBagKeepsItems(t *testing.T) {
	w, _, a, b, _, cb := pvpPair(t)
	w.mu.Lock()
	r := w.deps.Data.Items
	a.bag = item.NewBag()
	for range r.BagSize {
		r.Add(&a.bag, []item.Item{sword(0)}, newUID)
	}
	b.bag = item.NewBag()
	r.Add(&b.bag, []item.Item{{Base: "hp_potion", Qty: 5}}, newUID)
	w.deps.Rand = lowRand{}
	to := w.pvpDeathPenalty(b, a)
	w.mu.Unlock()
	if to != nil || len(b.bag.Inv) != 1 || len(a.bag.Inv) != r.BagSize {
		t.Fatalf("a stack that does not fit stays with the victim: %v", to)
	}
	if cb.last("sys") != nil {
		t.Fatal("nothing was lost, nothing is said")
	}
}

func bases(inv []item.Item) []string {
	out := []string{}
	for _, it := range inv {
		out = append(out, it.Base)
	}
	return out
}

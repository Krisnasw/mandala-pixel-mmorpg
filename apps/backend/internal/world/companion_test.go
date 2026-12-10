package world

import (
	"math"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/companion"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
)

func compPlayer(t *testing.T) (*World, *testClock, *Player, *fakeConn) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.mu.Lock()
	p.bag = item.NewBag()
	w.mu.Unlock()
	return w, clock, p, conn
}

func compGive(w *World, p *Player, base string, qty int) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.deps.Data.Items.Add(&p.bag, []item.Item{{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: qty}}, newUID)
	return p.bag.Inv[len(p.bag.Inv)-1].UID
}

// pet adds a pet straight to the list, with no extra stats unless given.
func compPet(p *Player, uid, kind string, level, tier, gr int) *companion.Pet {
	p.comp.Pets = append(p.comp.Pets, companion.Pet{UID: uid, Kind: kind, Name: "Pet " + uid, Level: level, Tier: tier, Gr: gr})
	return &p.comp.Pets[len(p.comp.Pets)-1]
}

func compOp(w *World, p *Player, op string, in Input) {
	in.T, in.Op = "comp", op
	w.Handle(p, in)
}

func compRefusal(c *fakeConn) string {
	if m := c.last("no"); m != nil {
		return m["why"].(string)
	}
	return ""
}

func expectRefused(t *testing.T, c *fakeConn, want error, what string) {
	t.Helper()
	if got := compRefusal(c); got != want.Error() {
		t.Fatalf("%s: refused with %q, want %q", what, got, want)
	}
	c.msgs = nil
}

func TestWhistleAndReinsBecomCompanions(t *testing.T) {
	w, _, p, conn := compPlayer(t)
	uid := compGive(w, p, "pet_ember_kit_t2", 2)
	w.Handle(p, Input{T: "inv", Op: "use", UID: uid})
	if len(p.comp.Pets) != 1 || p.bag.Inv[0].Qty != 1 {
		t.Fatalf("one whistle used: pets %d, left %d", len(p.comp.Pets), p.bag.Inv[0].Qty)
	}
	got := p.comp.Pets[0]
	if got.Kind != "ember_kit" || got.Tier != 2 || got.Level != 1 || got.Gr < 30 || got.Gr > 100 || len(got.Xs) != 2 || got.Name != "Ember Kit" {
		t.Fatalf("an Epic Ember Kit with its grade and two extra stats: %+v", got)
	}
	if m := conn.last("comp"); m == nil || len(m["comp"].(map[string]any)["pets"].([]any)) != 1 {
		t.Fatalf("the client is sent the list: %v", m)
	}
	div := compGive(w, p, "pet_div_seraph_lion", 1)
	w.Handle(p, Input{T: "inv", Op: "use", UID: div})
	if d := p.comp.Pets[1]; d.Tier != 5 || len(d.Xs) != 5 {
		t.Fatalf("a Divine pet joins at tier 5 with five extra stats: %+v", d)
	}
	reins := compGive(w, p, "mount_plains_strider", 1)
	w.Handle(p, Input{T: "inv", Op: "use", UID: reins})
	if len(p.comp.Mounts) != 1 || p.comp.Mounts[0] != "plains_strider" {
		t.Fatalf("mounts %v", p.comp.Mounts)
	}
	again := compGive(w, p, "mount_plains_strider", 1)
	conn.msgs = nil
	w.Handle(p, Input{T: "inv", Op: "use", UID: again})
	expectRefused(t, conn, errHaveMount, "the same mount twice")
	if _, ok := p.bag.Peek(again); !ok {
		t.Fatal("the refused reins stay in the bag")
	}
	for len(p.comp.Pets) < w.deps.Data.Comp.MaxPets {
		compPet(p, newUID(), "ember_kit", 1, 0, 50)
	}
	full := compGive(w, p, "pet_moss_sprout", 1)
	w.Handle(p, Input{T: "inv", Op: "use", UID: full})
	expectRefused(t, conn, errPetsFull, "too many pets")
	if _, ok := p.bag.Peek(full); !ok {
		t.Fatal("the whistle stays when the list is full")
	}
}

func TestSummonedPetAddsItsBonusToStats(t *testing.T) {
	w, _, p, conn := compPlayer(t)
	base := p.stats
	compPet(p, "a", "ember_kit", 20, 2, 100) // +11.2% attack (8 at level 20, x1.4 at Epic) and 125*100*20/6000 flat
	compOp(w, p, "summon", Input{UID: "a"})
	want := math.Round(base.Atk*1.112) + 42
	if p.comp.Pet != "a" || p.stats.Atk != want {
		t.Fatalf("attack %v, want %v (from %v)", p.stats.Atk, want, base.Atk)
	}
	if m := conn.last("stats"); m == nil || m["stats"].(map[string]any)["atk"] != want {
		t.Fatalf("the client is told the new stats: %v", m)
	}
	compOp(w, p, "dismiss", Input{})
	if p.comp.Pet != "" || p.stats.Atk != base.Atk {
		t.Fatalf("dismissed: attack %v, want %v", p.stats.Atk, base.Atk)
	}
	if look := p.look(); len(look) != 0 {
		t.Fatalf("nothing to draw: %v", look)
	}
	compOp(w, p, "summon", Input{UID: "nope"})
	expectRefused(t, conn, errNoPet, "unknown pet")
	p.comp.Pets[0].Xs = []companion.Slot{{Stat: "crit", Gr: 100}} // 5.5% * 100 * 20 / 6000 at Epic (2): 2*100*20/6000
	compOp(w, p, "summon", Input{UID: "a"})
	if p.stats.Crit != math.Round((base.Crit+0.7)*10)/10 {
		t.Fatalf("an extra stat slot adds its flat bonus: crit %v from %v", p.stats.Crit, base.Crit)
	}
	if r := p.remote(); r["pet"].([]any)[0] != "ember_kit" || r["id"] != p.char.ID {
		t.Fatalf("other players get the pet in the player's add entry: %v", r)
	}
	if look := p.look(); look["pet"].([]any)[0] != "ember_kit" || look["pet"].([]any)[3] != 2 {
		t.Fatalf("others see the pet: %v", look)
	}
}

func TestMountSpeedMovesLikeTheClientPredicts(t *testing.T) {
	w, clock, p, conn := compPlayer(t)
	omenDay(t, w, clock, "fair_winds", 12) // Wanderer's Day would add its own 5%
	w.refreshStats(p.char.ID)
	base := p.stats.MoveMul
	compOp(w, p, "mount", Input{Key: "plains_strider"})
	expectRefused(t, conn, errNoMount, "a mount not owned")
	p.comp.Mounts = []string{"plains_strider", "sky_griffin"}
	compOp(w, p, "mount", Input{Key: "plains_strider"})
	want := math.Round(base*1.3*1000) / 1000
	if p.comp.Riding != "plains_strider" || p.stats.MoveMul != want {
		t.Fatalf("moveMul %v, want %v", p.stats.MoveMul, want)
	}
	x, y := movement.Step(p.zone.def, p.x, p.y, 1, 0, false, want)
	w.Handle(p, Input{T: "in", S: 1, X: 1})
	if p.x != x || p.y != y || p.x == 0 {
		t.Fatalf("the step is the client's: (%v,%v) want (%v,%v)", p.x, p.y, x, y)
	}
	if p.look()["mnt"] != "plains_strider" {
		t.Fatal("others see the mount")
	}
	compOp(w, p, "dismount", Input{})
	if p.comp.Riding != "" || p.stats.MoveMul != base {
		t.Fatalf("on foot: %v", p.stats.MoveMul)
	}
}

func TestMountRefusals(t *testing.T) {
	w, _, p, conn := compPlayer(t)
	p.comp.Mounts = []string{"plains_strider"}
	p.arena = true
	compOp(w, p, "mount", Input{Key: "plains_strider"})
	expectRefused(t, conn, errNoRide, "the arena")
	p.arena = false
	p.attacking = true
	compOp(w, p, "mount", Input{Key: "plains_strider"})
	expectRefused(t, conn, errNoRideFite, "fighting")
	p.attacking = false
	compOp(w, p, "mount", Input{Key: "plains_strider"})
	if p.comp.Riding == "" {
		t.Fatal("riding in a field")
	}
	w.mu.Lock()
	w.afoot(p) // an attack or a cast
	w.mu.Unlock()
	if p.comp.Riding != "" || conn.last("comp") == nil {
		t.Fatal("attacking puts the rider back on foot")
	}
	compOp(w, p, "mount", Input{Key: "plains_strider"})
	w.mu.Lock()
	p.arena = true
	w.compEnters(p, p.zone) // the arena takes no mounts along
	w.mu.Unlock()
	if p.comp.Riding != "" {
		t.Fatal("no mount in the arena")
	}
}

func TestFlyingMountCrossesWater(t *testing.T) {
	w, clock, p, _ := compPlayer(t)
	omenDay(t, w, clock, "fair_winds", 12)
	w.refreshStats(p.char.ID)
	base := p.stats.MoveMul
	var found bool
	for _, z := range w.deps.Data.Zones {
		for ty := 2; ty < z.H-2 && !found; ty++ {
			for tx := 2; tx < z.W-2 && !found; tx++ {
				x, y := float64(tx*32+16), float64(ty*32+16)
				found = z.Blocked(x, y) && !z.BlockedFly(x, y)
			}
		}
	}
	if !found {
		t.Fatal("some zone has water or trees a flier crosses")
	}
	p.comp.Mounts = []string{"sky_griffin"}
	compOp(w, p, "mount", Input{Key: "sky_griffin"})
	if !p.flying(w.deps.Data) || w.moveBlocker(p) == movement.Blocker(p.zone.def) {
		t.Fatal("a griffin flies")
	}
	if want := math.Round(base*1.7*1000) / 1000; want != p.stats.MoveMul {
		t.Fatalf("griffin speed %v", p.stats.MoveMul)
	}
}

func TestFeedingRaisesTiers(t *testing.T) {
	w, _, p, conn := compPlayer(t)
	compPet(p, "t", "ember_kit", 1, 0, 60)
	compPet(p, "same", "ember_kit", 1, 2, 60) // 20 tier exp
	compPet(p, "other", "moss_sprout", 1, 1, 60)
	compPet(p, "out", "frost_owlet", 1, 0, 60)
	compOp(w, p, "summon", Input{UID: "out"})
	compOp(w, p, "feed", Input{UID: "t", Food: "out"})
	expectRefused(t, conn, errFeedOut, "eating the summoned pet")
	compOp(w, p, "feed", Input{UID: "t", Food: "t"})
	expectRefused(t, conn, errFeedSelf, "eating itself")
	compOp(w, p, "feed", Input{UID: "t", Food: "same"})
	if got := p.comp.ByUID("t"); got.Tx != 10 || got.Tier != 1 || len(got.Xs) != 1 || p.comp.ByUID("same") != nil {
		t.Fatalf("20 tier exp makes a Rare (10 to get there), with an extra stat; the food is gone: %+v", got)
	}
	compOp(w, p, "feed", Input{UID: "t", Food: "other"}) // another kind gives 40% of 10
	if got := p.comp.ByUID("t"); got.Tx != 14 {
		t.Fatalf("24 tier exp: %+v", got)
	}
	for i := 0; i < 10; i++ { // 200 more tier exp: 100 to Epic
		compPet(p, newUID(), "ember_kit", 1, 2, 60)
		compOp(w, p, "feed", Input{UID: "t", Food: p.comp.Pets[len(p.comp.Pets)-1].UID})
	}
	got := p.comp.ByUID("t")
	if got.Tier != 2 || got.Tx != 114 || len(got.Xs) != 2 {
		t.Fatalf("Epic with 114 tier exp and two extra stats: %+v", got)
	}
	got.Tier = 4
	compPet(p, "snack", "ember_kit", 1, 0, 60)
	compOp(w, p, "feed", Input{UID: "t", Food: "snack"})
	expectRefused(t, conn, errFeedMax, "a Mythic pet is at its cap")
	if p.comp.ByUID("snack") == nil {
		t.Fatal("a refused feed eats nothing")
	}
}

func TestRenameRegradeRelease(t *testing.T) {
	w, _, p, conn := compPlayer(t)
	compPet(p, "a", "ember_kit", 1, 0, 40)
	compOp(w, p, "rename", Input{UID: "a", Name: "  Cinder "})
	if p.comp.Pets[0].Name != "Cinder" {
		t.Fatalf("renamed: %q", p.comp.Pets[0].Name)
	}
	for _, bad := range []string{"x", "7 Lives", "Averyveryverylongname", ""} {
		compOp(w, p, "rename", Input{UID: "a", Name: bad})
		expectRefused(t, conn, errPetName, bad)
	}
	compOp(w, p, "regrade", Input{UID: "a"})
	expectRefused(t, conn, errNoAP, "no activity points")
	p.life.Act.N = 25000 + 7
	compOp(w, p, "regrade", Input{UID: "a"})
	if p.life.Act.N != 7 || p.comp.Pets[0].Gr < 30 || p.comp.Pets[0].Gr > 100 {
		t.Fatalf("25000 spent: %d left, grade %d", p.life.Act.N, p.comp.Pets[0].Gr)
	}
	if life := conn.last("life")["life"].(map[string]any)["act"].(map[string]any); life["n"] != 7.0 {
		t.Fatalf("the client sees its points: %v", life)
	}
	compOp(w, p, "summon", Input{UID: "a"})
	compOp(w, p, "release", Input{UID: "nope"})
	expectRefused(t, conn, errNoPet, "release")
	compOp(w, p, "release", Input{UID: "a"})
	if len(p.comp.Pets) != 0 || p.comp.Pet != "" {
		t.Fatalf("released and no longer summoned: %+v", p.comp)
	}
}

func TestExpeditionsRunInRealTime(t *testing.T) {
	w, clock, p, conn := compPlayer(t)
	compPet(p, "a", "ember_kit", 10, 1, 80)
	compPet(p, "b", "moss_sprout", 1, 0, 40)
	compPet(p, "c", "frost_owlet", 1, 0, 40)
	compOp(w, p, "summon", Input{UID: "a"})
	compOp(w, p, "exsend", Input{UID: "a", Zone: "eldoria", H: 8})
	expectRefused(t, conn, errExSummoned, "the summoned pet")
	compOp(w, p, "exsend", Input{UID: "b", Zone: "eldoria", H: 5})
	expectRefused(t, conn, errExHours, "an odd trip length")
	compOp(w, p, "exsend", Input{UID: "b", Zone: "verdant", H: 8})
	expectRefused(t, conn, errExMap, "a map not attuned")
	compOp(w, p, "exsend", Input{UID: "b", Zone: "nowhere", H: 8})
	expectRefused(t, conn, errExMap, "a map that does not exist")
	compOp(w, p, "dismiss", Input{})
	compOp(w, p, "exsend", Input{UID: "a", Zone: "eldoria", H: 8})
	compOp(w, p, "exsend", Input{UID: "b", Zone: "eldoria", H: 4})
	if len(p.comp.Ex) != 2 {
		t.Fatalf("two away: %+v", p.comp.Ex)
	}
	for _, ex := range conn.last("comp")["comp"].(map[string]any)["ex"].([]any) {
		if ex.(map[string]any)["find"] != nil {
			t.Fatal("what it finds stays hidden until it is claimed")
		}
	}
	compOp(w, p, "exsend", Input{UID: "c", Zone: "eldoria", H: 4})
	expectRefused(t, conn, errNoSlot, "two slots at this level")
	compOp(w, p, "exsend", Input{UID: "a", Zone: "eldoria", H: 4})
	expectRefused(t, conn, errPetAway, "already away")
	compOp(w, p, "summon", Input{UID: "a"})
	expectRefused(t, conn, errPetAway, "summoning a pet that is away")
	compOp(w, p, "release", Input{UID: "a"})
	expectRefused(t, conn, errPetAway, "releasing a pet that is away")
	compOp(w, p, "exclaim", Input{UID: "b"})
	expectRefused(t, conn, errNotBack, "claiming early")
	compOp(w, p, "exclaim", Input{UID: "c"})
	expectRefused(t, conn, errNoTrip, "claiming a pet that is home")

	clock.Add(5 * time.Hour) // b (4h) is back, a (8h) is not
	compOp(w, p, "exclaim", Input{UID: "b"})
	if len(p.comp.Ex) != 1 || len(p.comp.Exl) != 1 || len(p.bag.Inv) == 0 {
		t.Fatalf("claimed: ex %d, log %d, bag %d", len(p.comp.Ex), len(p.comp.Exl), len(p.bag.Inv))
	}
	log := p.comp.Exl[0]
	if log.Name != "Pet b" || log.Zone != "eldoria" || log.Pexp != 41 || len(log.Items) == 0 || log.Items[0].Qty != log.N {
		t.Fatalf("the log tells the trip: %+v", log)
	}
	if got := p.bag.Inv[0]; got.Base != log.Item && got.Base != log.Items[0].Base {
		t.Fatalf("the bag holds the find: %+v vs %+v", got, log)
	}
	if b := p.comp.ByUID("b"); b.Exp != 41 || b.Level != 1 {
		t.Fatalf("pet exp: %+v", b)
	}
	if m := conn.last("inv"); m == nil {
		t.Fatal("the bag is resent")
	}

	compOp(w, p, "exrecall", Input{UID: "c"})
	expectRefused(t, conn, errNoTrip, "recalling a pet that is home")
	compOp(w, p, "exrecall", Input{UID: "a"})
	if len(p.comp.Ex) != 0 || p.comp.AwayAt("a") >= 0 || len(p.comp.Exl) != 1 || p.comp.ByUID("a") == nil {
		t.Fatalf("recalled: it brings nothing: %+v", p.comp)
	}
}

func TestExpeditionClaimNeedsRoomInTheBag(t *testing.T) {
	w, clock, p, conn := compPlayer(t)
	compPet(p, "a", "ember_kit", 1, 0, 50)
	compOp(w, p, "exsend", Input{UID: "a", Zone: "eldoria", H: 4})
	clock.Add(4 * time.Hour)
	w.mu.Lock()
	for len(p.bag.Inv) < w.deps.Data.Items.BagSize {
		p.bag.Inv = append(p.bag.Inv, item.Item{UID: newUID(), Base: "longsword", Qty: 1})
	}
	w.mu.Unlock()
	compOp(w, p, "exclaim", Input{UID: "a"})
	expectRefused(t, conn, item.ErrBagFull, "a full bag")
	if len(p.comp.Ex) != 1 {
		t.Fatal("the trip waits for room")
	}
	w.mu.Lock()
	p.bag.Inv = p.bag.Inv[:5]
	w.mu.Unlock()
	compOp(w, p, "exclaim", Input{UID: "a"})
	if len(p.comp.Ex) != 0 || len(p.bag.Inv) < 6 {
		t.Fatalf("claimed once there is room: %d", len(p.bag.Inv))
	}
}

func TestExpeditionSlotsGrowAtLevel60(t *testing.T) {
	w, _, _, _ := compPlayer(t)
	if w.exSlots(59) != 2 || w.exSlots(60) != 3 {
		t.Fatalf("slots %d, %d", w.exSlots(59), w.exSlots(60))
	}
}

func TestPetsShareKillExp(t *testing.T) {
	w, _, p, conn := compPlayer(t)
	if got := w.petExp(p, 1000); got != 1000 || p.comp.Pets != nil && len(p.comp.Pets) > 0 {
		t.Fatalf("no pet: %d", got)
	}
	compPet(p, "a", "ember_kit", 1, 0, 50)
	compOp(w, p, "summon", Input{UID: "a"})
	conn.msgs = nil
	if got := w.petExp(p, 1000); got != 1000 { // 15% = 150: a level (120), 30 left
		t.Fatalf("exp for the owner: %d", got)
	}
	if a := p.comp.Pets[0]; a.Level != 2 || a.Exp != 30 {
		t.Fatalf("the pet took 150 exp: %+v", a)
	}
	if conn.last("comp") == nil || conn.last("stats") == nil {
		t.Fatal("a level-up is sent")
	}
	compPet(p, "lion", "div_seraph_lion", 1, 5, 50)
	compOp(w, p, "summon", Input{UID: "lion"})
	if got := w.petExp(p, 1000); got != 1050 {
		t.Fatalf("a Seraph Lion adds 5%%: %d", got)
	}
}

func TestWorldBossPetDrops(t *testing.T) {
	w, _, _, _ := compPlayer(t)
	got := map[string]bool{}
	for i := 0; i < 3000; i++ {
		for _, it := range w.wbPets(10) {
			d := w.deps.Data.Items.Def(it.Base)
			if d == nil || d.Kind != "pet" || it.Qty != 1 || it.Rar < 0 || it.Rar > 5 {
				t.Fatalf("a pet whistle: %+v", it)
			}
			got[it.Base] = true
		}
	}
	if len(got) < 5 {
		t.Fatalf("pets of several kinds and tiers drop at 38%% a boss: %v", got)
	}
	for base := range got {
		if base == "pet_div_seraph_lion" {
			t.Fatal("Divine pets are not boss drops")
		}
	}
}

func TestCompanionsSurviveTheSave(t *testing.T) {
	w, _, p, _ := compPlayer(t)
	compPet(p, "a", "ember_kit", 7, 1, 77).Xs = []companion.Slot{{Stat: "def", Gr: 90}}
	p.comp.Mounts, p.comp.Riding = []string{"plains_strider"}, "plains_strider"
	compPet(p, "b", "moss_sprout", 1, 0, 40)
	compOp(w, p, "exsend", Input{UID: "b", Zone: "eldoria", H: 12})
	saved := p.progress().Companions
	q := &Player{}
	w.loadComp(q, saved)
	if len(q.comp.Pets) != 2 || q.comp.Pets[0].Xs[0].Stat != "def" || q.comp.Riding != "plains_strider" || len(q.comp.Ex) != 1 || q.comp.Ex[0].Find == nil {
		t.Fatalf("round trip: %s", saved)
	}
	w.loadComp(q, []byte(`{"pets":[{"uid":"x","kind":"gone","level":9}],"mounts":["nope"],"riding":"nope","pet":"x"}`))
	if len(q.comp.Pets) != 0 || len(q.comp.Mounts) != 0 || q.comp.Riding != "" || q.comp.Pet != "" || q.comp.Exl == nil {
		t.Fatalf("junk is cleaned: %+v", q.comp)
	}
}

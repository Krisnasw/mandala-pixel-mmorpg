package world

import (
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// atSteward joins with the given life state, gold and bag items, standing by the Housing Steward.
func atSteward(t *testing.T, life string, give ...string) (*World, *Player, *fakeConn, *testClock) {
	t.Helper()
	w, p, conn, now, _ := joinLife(t, life)
	o := w.deps.Data.ObjectByID(StartZone, homeSteward)
	if o == nil {
		t.Fatal("no steward in Eldoria")
	}
	p.x, p.y, p.char.Gold = o.X, o.Y, 1_000_000
	for _, base := range give {
		if _, lost := w.deps.Data.Items.Add(&p.bag, []item.Item{plainItem(base, 1)}, newUID); lost > 0 {
			t.Fatal("bag full")
		}
	}
	return w, p, conn, now
}

func uidOf(p *Player, base string) string {
	for _, it := range p.bag.Inv {
		if it.Base == base {
			return it.UID
		}
	}
	return ""
}

func whyNo(conn *fakeConn) string {
	if no := conn.last("no"); no != nil {
		s, _ := no["why"].(string)
		return s
	}
	return ""
}

func goHome(t *testing.T, w *World, p *Player) {
	t.Helper()
	w.Handle(p, Input{T: "life", Op: "home"})
	if p.zone.home != p.char.ID {
		t.Fatalf("not in the own home: zone %s", p.zone.def.ID)
	}
}

func TestHomeEnterAndLeave(t *testing.T) {
	w, p, conn, _ := atSteward(t, `{}`)
	goHome(t, w, p)
	if h := conn.last("home"); h == nil || h["owner"] != "Tess" || h["mine"] != true {
		t.Fatalf("home view = %v", h)
	}
	if conn.last("welcome")["zone"] != homeMap {
		t.Fatal("the welcome moves the client into the home map")
	}
	w.Handle(p, Input{T: "life", Op: "leave"})
	if p.zone.def.ID != StartZone || conn.last("home")["owner"] != nil {
		t.Fatal("leave returns to Eldoria and clears the home")
	}
	w.mu.Lock()
	n := len(w.zones)
	w.mu.Unlock()
	if n != 1 {
		t.Fatalf("an empty home closes: %d zones", n)
	}
	w.Handle(p, Input{T: "life", Op: "leave"})
	if whyNo(conn) != errNotHome.Error() {
		t.Fatal("leave outside a home is refused")
	}
	p.x += 1000
	w.Handle(p, Input{T: "life", Op: "home"})
	if whyNo(conn) != errStewardFar.Error() {
		t.Fatal("the steward must be near")
	}
}

func TestHomeVisit(t *testing.T) {
	w, p, _, _ := atSteward(t, `{}`)
	goHome(t, w, p)
	c2 := Character{ID: 2, UUID: "u-2", Name: "Vik", Job: "knight", Stage: 1, Level: 1}
	conn2 := &fakeConn{}
	v := w.Join(conn2, c2)
	o := w.deps.Data.ObjectByID(StartZone, homeSteward)
	v.x, v.y = o.X, o.Y
	w.Handle(v, Input{T: "life", Op: "home", Name: "nobody"})
	if whyNo(conn2) != errNotOnline.Error() {
		t.Fatal("unknown name")
	}
	w.Handle(v, Input{T: "life", Op: "home", Name: "tess"})
	if v.zone != p.zone || conn2.last("home")["mine"] != false || conn2.last("home")["owner"] != "Tess" {
		t.Fatalf("visitor sees the home: %v", conn2.last("home"))
	}
	w.Handle(v, Input{T: "life", Op: "place", UID: "x", TX: 5, TY: 5})
	if whyNo(conn2) != errPlaceOwn.Error() {
		t.Fatalf("visitors change nothing: %q", whyNo(conn2))
	}
	w.Handle(v, Input{T: "life", Op: "rest"})
	if whyNo(conn2) != errRestOwn.Error() {
		t.Fatal("no resting in another's bed")
	}
	w.Leave(p) // the owner logs off: visitors go back out
	w.mu.Lock()
	n := len(w.zones)
	w.mu.Unlock()
	if v.zone.def.ID != StartZone || n != 1 {
		t.Fatalf("the home closes with its owner: %s, %d zones", v.zone.def.ID, n)
	}
}

func TestHomeFurniture(t *testing.T) {
	w, p, conn, _ := atSteward(t, `{}`, "furn_table", "furn_table", "moonleaf_seed", "iron_ore")
	w.Handle(p, Input{T: "life", Op: "place", UID: uidOf(p, "furn_table"), TX: 5, TY: 5})
	if whyNo(conn) != errNotHome.Error() {
		t.Fatal("place outside a home")
	}
	goHome(t, w, p)
	uid := uidOf(p, "furn_table")
	for _, c := range []struct {
		name string
		in   Input
		want string
	}{
		{"not furniture", Input{UID: uidOf(p, "iron_ore"), TX: 5, TY: 5}, errNotFurn.Error()},
		{"no such item", Input{UID: "zzz", TX: 5, TY: 5}, item.ErrNoItem.Error()},
		{"off the floor", Input{UID: uid, TX: 0, TY: 0}, errNoFit.Error()},
		{"on a garden plot", Input{UID: uid, TX: 19, TY: 13}, errOccupied.Error()},
	} {
		c.in.T, c.in.Op = "life", "place"
		w.Handle(p, c.in)
		if got := whyNo(conn); got != c.want || len(p.life.Home.Furn) != 0 {
			t.Fatalf("%s: refusal %q, want %q", c.name, got, c.want)
		}
		conn.msgs = nil
	}
	w.Handle(p, Input{T: "life", Op: "place", UID: uid, TX: 5, TY: 5})
	if len(p.life.Home.Furn) != 1 || p.bag.CountBase("furn_table") != 1 {
		t.Fatalf("placed: %v, bag %d", p.life.Home.Furn, p.bag.CountBase("furn_table"))
	}
	if h := conn.last("home"); len(h["furn"].([]any)) != 1 {
		t.Fatal("the home view is resent")
	}
	w.Handle(p, Input{T: "life", Op: "place", UID: uidOf(p, "furn_table"), TX: 5, TY: 5})
	if whyNo(conn) != errOccupied.Error() {
		t.Fatal("one piece per tile")
	}
	w.Handle(p, Input{T: "life", Op: "pickup", TX: 6, TY: 5})
	if whyNo(conn) != errNothingHere.Error() {
		t.Fatal("pickup of an empty tile")
	}
	w.Handle(p, Input{T: "life", Op: "pickup", TX: 5, TY: 5})
	if len(p.life.Home.Furn) != 0 || p.bag.CountBase("furn_table") != 2 {
		t.Fatal("picked up into the bag")
	}
	r := &w.deps.Data.Life.Home // the cap
	for i := range r.Max {
		p.life.Home.Furn = append(p.life.Home.Furn, homeFurn{"furn_chair", r.Rect.X0 + i%10, r.Rect.Y0 + i/10})
	}
	w.Handle(p, Input{T: "life", Op: "place", UID: uidOf(p, "furn_table"), TX: r.Rect.X1, TY: r.Rect.Y1})
	if whyNo(conn) != "A home holds at most 30 pieces" {
		t.Fatalf("cap: %q", whyNo(conn))
	}
}

func TestHomeRestTiming(t *testing.T) {
	w, p, conn, now := atSteward(t, `{}`, "furn_bed")
	goHome(t, w, p)
	w.Handle(p, Input{T: "life", Op: "rest"})
	if whyNo(conn) != errNearBed.Error() {
		t.Fatal("no bed")
	}
	w.Handle(p, Input{T: "life", Op: "place", UID: uidOf(p, "furn_bed"), TX: 12, TY: 12})
	p.x, p.y = 13*32+16, 13*32+16
	w.Handle(p, Input{T: "life", Op: "rest"})
	i, _ := w.deps.Data.Abilities.Status(restedStatus)
	if p.fx[i] == nil || p.life.Home.RestAt != w.nowMs() {
		t.Fatalf("rested after sleeping: %v", conn.last("no"))
	}
	if left := p.fx[i].until - w.nowMs(); left != 30*60000 {
		t.Fatalf("rested for %d ms", left)
	}
	now.Add(20*time.Hour - time.Millisecond)
	w.Handle(p, Input{T: "life", Op: "rest"})
	if whyNo(conn) != errNotTired.Error() {
		t.Fatal("once every 20 hours")
	}
	now.Add(time.Millisecond)
	conn.msgs = nil
	w.Handle(p, Input{T: "life", Op: "rest"})
	if whyNo(conn) != "" || p.life.Home.RestAt != w.nowMs() {
		t.Fatal("rest again after 20 hours")
	}
	p.x = 22*32 + 16
	p.life.Home.RestAt = 1
	w.Handle(p, Input{T: "life", Op: "rest"})
	if whyNo(conn) != errNearBed.Error() {
		t.Fatal("lie down next to the bed")
	}
}

func TestHomeGarden(t *testing.T) {
	w, p, conn, now := atSteward(t, `{}`, "moonleaf_seed", "sunpetal_seed", "furn_chair")
	goHome(t, w, p)
	seed := uidOf(p, "moonleaf_seed")
	for _, c := range []struct {
		name string
		in   Input
		want string
	}{
		{"unknown plot", Input{Op: "plant", Plot: 3, UID: seed}, errPlot.Error()},
		{"not a seed", Input{Op: "plant", Plot: 0, UID: uidOf(p, "furn_chair")}, errNotSeed.Error()},
		{"nothing grows", Input{Op: "harvest", Plot: 0}, errNoCrop.Error()},
	} {
		c.in.T = "life"
		w.Handle(p, c.in)
		if got := whyNo(conn); got != c.want {
			t.Fatalf("%s: %q, want %q", c.name, got, c.want)
		}
		conn.msgs = nil
	}
	w.Handle(p, Input{T: "life", Op: "plant", Plot: 1, UID: seed})
	if p.life.Home.Garden[1] == nil || p.bag.CountBase("moonleaf_seed") != 0 {
		t.Fatal("planted, seed used")
	}
	w.Handle(p, Input{T: "life", Op: "plant", Plot: 1, UID: uidOf(p, "sunpetal_seed")})
	if whyNo(conn) != errPlotUsed.Error() {
		t.Fatal("plot in use")
	}
	w.Handle(p, Input{T: "life", Op: "harvest", Plot: 1})
	if whyNo(conn) != errNotRipe.Error() {
		t.Fatal("not ripe")
	}
	now.Add(120*time.Minute - time.Millisecond)
	conn.msgs = nil
	w.Handle(p, Input{T: "life", Op: "harvest", Plot: 1})
	if whyNo(conn) != errNotRipe.Error() {
		t.Fatal("one ms short")
	}
	now.Add(time.Millisecond)
	w.Handle(p, Input{T: "life", Op: "harvest", Plot: 1})
	if p.bag.CountBase("moonleaf") != 6 || p.life.Home.Garden[1] != nil {
		t.Fatalf("harvest gives 6 moonleaf: %d %v", p.bag.CountBase("moonleaf"), conn.last("no"))
	}
	w.Handle(p, Input{T: "life", Op: "plant", Plot: 0, UID: uidOf(p, "sunpetal_seed")}) // a full bag keeps the crop growing
	now.Add(2 * time.Hour)
	for len(p.bag.Inv) < w.deps.Data.Items.BagSize {
		it := plainItem("furn_chair", 5)
		it.UID = newUID()
		p.bag.Inv = append(p.bag.Inv, it)
	}
	w.Handle(p, Input{T: "life", Op: "harvest", Plot: 0})
	if whyNo(conn) != item.ErrBagFull.Error() || p.life.Home.Garden[0] == nil {
		t.Fatal("full bag: nothing lost")
	}
}

func TestHomeShopAndSavedState(t *testing.T) {
	w, p, conn, _ := atSteward(t, `{}`)
	w.Handle(p, Input{T: "life", Op: "buy", Base: "furn_bed"})
	if p.char.Gold != 1_000_000-3000 || p.bag.CountBase("furn_bed") != 1 {
		t.Fatalf("bought a bed: gold %d", p.char.Gold)
	}
	w.Handle(p, Input{T: "life", Op: "buy", Base: "ore_spore"})
	if p.char.Gold != 1_000_000-3000-300 || p.bag.CountBase("ore_spore") != 1 {
		t.Fatal("seeds cost their item price")
	}
	w.Handle(p, Input{T: "life", Op: "buy", Base: "iron_ore"})
	if whyNo(conn) != errNotSold.Error() {
		t.Fatal("only furniture and seeds")
	}
	p.char.Gold = 10
	w.Handle(p, Input{T: "life", Op: "buy", Base: "furn_chair"})
	if whyNo(conn) != errNoGold.Error() || p.bag.CountBase("furn_chair") != 0 {
		t.Fatal("not enough gold")
	}
	p.x += 1000
	p.char.Gold = 1_000_000
	w.Handle(p, Input{T: "life", Op: "buy", Base: "furn_chair"})
	if whyNo(conn) != errStewardFar.Error() {
		t.Fatal("buy at the steward")
	}

	// the life state is kept and cleaned on load
	p.life.Home = homeState{Furn: []homeFurn{{"furn_lamp", 4, 4}, {"junk", 4, 5}, {"furn_lamp", 99, 4}}, Garden: []*plot{nil, {"moonleaf_seed", 5}, {"junk", 1}, nil, nil}}
	raw := p.progress().Life
	_, q, _, _, _ := joinLife(t, string(raw))
	if len(q.life.Home.Furn) != 1 || len(q.life.Home.Garden) != 3 || q.life.Home.Garden[1] == nil || q.life.Home.Garden[2] != nil {
		t.Fatalf("cleaned home: %+v", q.life.Home)
	}
}

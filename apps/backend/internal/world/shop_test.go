package world

import (
	"strings"
	"testing"
	"time"
)

// gachaRand returns scripted values: f for Float64 (cycled), 0 for Int64N.
type gachaRand struct {
	f []float64
	i int
}

func (r *gachaRand) Float64() float64   { v := r.f[r.i%len(r.f)]; r.i++; return v }
func (r *gachaRand) Int64N(int64) int64 { return 0 }

func shopPlayer(t *testing.T, rolls ...float64) (*World, *testClock, *Player, *fakeConn) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	w.deps.Rand = &gachaRand{f: rolls}
	conn := &fakeConn{}
	return w, clock, w.Join(conn, c), conn
}

func TestGachaRatesAndDivine(t *testing.T) {
	// 0.50 -> Normal (55%), 0.9996 -> Divine (last 0.05%), 0.9990 -> Mythic.
	w, _, p, conn := shopPlayer(t, 0.50, 0.9996, 0.9990)
	p.shop.RD, p.shop.FreeDay = 100000, day(w.nowMs())+1
	w.Handle(p, Input{T: "shop", Op: "draw", N: 10})
	res := conn.last("gacha")["res"].([]any)
	if len(res) != 10 {
		t.Fatalf("ten draws, got %d", len(res))
	}
	want := []float64{0, 5, 4, 0, 5, 4, 0, 5, 4, 0}
	for i, r := range res {
		m := r.(map[string]any)
		if m["tier"] != want[i] {
			t.Fatalf("draw %d tier %v want %v", i, m["tier"], want[i])
		}
		if want[i] == 5 && m["kind"] != w.deps.Data.Pets.Divine[0] {
			t.Fatalf("divine kind %v", m["kind"])
		}
	}
	if len(p.comp.Pets) != 10 || p.shop.RD != 100000-1000 {
		t.Fatalf("pets %d rd %d", len(p.comp.Pets), p.shop.RD)
	}
	var sum float64
	for _, o := range gachaOdds {
		sum += o
	}
	if sum != 100 {
		t.Fatalf("odds add to %v", sum)
	}
}

func TestGachaFreeDailyAndCost(t *testing.T) {
	w, clock, p, conn := shopPlayer(t, 0.5)
	w.Handle(p, Input{T: "shop", Op: "info"})
	if v := conn.last("shop")["v"].(map[string]any); v["free"] != true || v["rd"] != 0.0 {
		t.Fatalf("fresh: %v", v)
	}
	w.Handle(p, Input{T: "shop", Op: "draw", N: 1}) // free: no Red Diamonds needed
	if g := conn.last("gacha"); g["free"] != true || g["rd"] != 0.0 || len(p.comp.Pets) != 1 {
		t.Fatalf("free draw: %v", g)
	}
	w.Handle(p, Input{T: "shop", Op: "draw", N: 1}) // second today: costs, and there is nothing
	if conn.last("no")["why"] != errNoRD.Error() || len(p.comp.Pets) != 1 {
		t.Fatalf("second draw: %v", conn.last("no"))
	}
	p.shop.RD = 150
	w.Handle(p, Input{T: "shop", Op: "draw", N: 1})
	if p.shop.RD != 50 || conn.last("gacha")["free"] != false {
		t.Fatalf("paid draw: rd %d", p.shop.RD)
	}
	w.Handle(p, Input{T: "shop", Op: "draw", N: 10}) // 50 < 1000
	if conn.last("no")["why"] != errNoRD.Error() || p.shop.RD != 50 {
		t.Fatal("ten draws need 1000")
	}
	w.Handle(p, Input{T: "shop", Op: "draw", N: 3})
	if conn.last("no")["why"] != errGachaN.Error() {
		t.Fatal("only 1 or 10")
	}
	clock.Add(24 * time.Hour) // next UTC day: free again
	w.Handle(p, Input{T: "shop", Op: "info"})
	if conn.last("shop")["v"].(map[string]any)["free"] != true {
		t.Fatal("free draw returns next day")
	}
}

func TestGachaHistoryAndLoad(t *testing.T) {
	w, _, p, conn := shopPlayer(t, 0.5)
	p.shop.RD = 100 * 25
	for range 25 {
		w.Handle(p, Input{T: "shop", Op: "draw", N: 1})
	}
	w.Handle(p, Input{T: "shop", Op: "history"})
	hist := conn.last("shop")["v"].(map[string]any)["hist"].([]any)
	if len(hist) != gachaHist {
		t.Fatalf("history capped at %d, got %d", gachaHist, len(hist))
	}
	if h := hist[0].(map[string]any); h["n"] != 1.0 || len(h["res"].([]any)) != 1 {
		t.Fatalf("entry: %v", h)
	}
	w.Handle(p, Input{T: "shop", Op: "bogus"})
	if conn.last("no")["why"] != errShopUnknownO.Error() {
		t.Fatal("unknown op refused")
	}
	q := &Player{}
	w.loadShop(q, []byte(`{"rd":7,"fd":3}`))
	if q.shop.RD != 7 || q.shop.FreeDay != 3 {
		t.Fatalf("load: %+v", q.shop)
	}
}

func TestGachaFullCompanionListGivesWhistles(t *testing.T) {
	w, _, p, conn := shopPlayer(t, 0.5)
	r := w.deps.Data.Comp
	for len(p.comp.Pets) < r.MaxPets {
		p.comp.Pets = append(p.comp.Pets, r.New(newUID(), w.deps.Data.Pets.Kinds[0], 0, w.deps.Rand))
	}
	before := len(p.bag.Inv)
	w.Handle(p, Input{T: "shop", Op: "draw", N: 1})
	if g := conn.last("gacha"); g == nil || g["bag"] != 1.0 {
		t.Fatalf("gacha: %v no: %v", g, conn.last("no"))
	}
	if len(p.comp.Pets) != r.MaxPets || len(p.bag.Inv) != before+1 || !strings.HasPrefix(p.bag.Inv[len(p.bag.Inv)-1].Base, "pet_") {
		t.Fatalf("pets %d bag %d", len(p.comp.Pets), len(p.bag.Inv))
	}
}

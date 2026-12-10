package world

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

const dayMs = 24 * time.Hour

// se sends a Server Event op under the world's lock like the socket does.
func se(w *World, p *Player, a string, in Input) {
	in.A = a
	life(w, p, "se", in)
}

func TestPrivilegeTrackRules(t *testing.T) {
	w, p, conn, clock, _ := joinLife(t, `{}`)
	clock.Set(time.UnixMilli(4*int64(dayMs/time.Millisecond) + 12*3_600_000)) // Monday 12:00 UTC: day 1 of the track
	se(w, p, "priv", Input{D: 9})
	if why(conn) != errSeDay.Error() {
		t.Fatalf("unknown day: %v", why(conn))
	}
	se(w, p, "priv", Input{D: 2})
	if why(conn) != errSeNotYet.Error() {
		t.Fatalf("not yet: %v", why(conn))
	}
	se(w, p, "priv", Input{D: 1})
	if p.life.SE.R != 1 || len(p.bag.Inv) == 0 || p.bag.Inv[0].Bd != 1 {
		t.Fatalf("day 1 claimed and bound: %+v", p.life.SE)
	}
	se(w, p, "priv", Input{D: 1})
	if why(conn) != errClaimed.Error() {
		t.Fatalf("again: %v", why(conn))
	}
	clock.Add(2 * dayMs) // Wednesday: day 2 was missed
	se(w, p, "priv", Input{D: 3})
	if why(conn) != errSeEarlier.Error() {
		t.Fatalf("skipping: %v", why(conn))
	}
	se(w, p, "priv", Input{D: 2})
	se(w, p, "priv", Input{D: 3})
	if p.life.SE.R != 3 || why(conn) != errSeOneDay.Error() {
		t.Fatalf("a missed day is claimed later, one a day: %+v %v", p.life.SE, why(conn))
	}
	clock.Add(dayMs)
	se(w, p, "priv", Input{D: 3})
	se(w, p, "priv", Input{D: 3, Prem: true})
	if why(conn) != errSePremOff.Error() {
		t.Fatalf("premium locked: %v", why(conn))
	}
	se(w, p, "prem", Input{})
	if p.life.SE.PM != 0 {
		t.Fatal("unlocking needs 3000 activity points")
	}
	setAP(w, p, 3500)
	se(w, p, "prem", Input{})
	if p.life.SE.PM != 1 || p.life.Act.N != 500 {
		t.Fatalf("unlock costs 3000: %+v %d", p.life.SE, p.life.Act.N)
	}
	se(w, p, "prem", Input{})
	if why(conn) != errSePremHave.Error() {
		t.Fatalf("twice: %v", why(conn))
	}
	se(w, p, "priv", Input{D: 4, Prem: true})
	if why(conn) != errSeRegFirst.Error() {
		t.Fatalf("regular first: %v", why(conn))
	}
	se(w, p, "priv", Input{D: 1, Prem: true})
	se(w, p, "priv", Input{D: 1, Prem: true})
	if p.life.SE.P != 1 || why(conn) != errClaimed.Error() {
		t.Fatalf("premium row once: %+v %v", p.life.SE, why(conn))
	}
	clock.Add(7 * dayMs) // the next Monday starts the track again
	se(w, p, "priv", Input{D: 1, Prem: true})
	if why(conn) != errSePremOff.Error() || p.life.SE.R != 0 || p.life.SE.PM != 0 {
		t.Fatalf("a new week resets the track: %+v %v", p.life.SE, why(conn))
	}
}

func TestPrivilegeRewardsAreTheClientsAndFullBagRefuses(t *testing.T) {
	r := joinRules(t)
	a := r.SEPrivilege(1, 5, 7, 100, true, "knight", 0)
	b := r.SEPrivilege(1, 5, 7, 100, true, "knight", 0)
	if len(a.Kinds) != 4 || a.Gold != 4*r.SEPrivilege(1, 5, 7, 100, false, "knight", 0).Gold/4 || a.Gold != b.Gold {
		t.Fatalf("day 7 gives every kind, always the same: %+v", a)
	}
	// level 100 premium day 7: relic, 2x2 stones of 7, tier 5 steak and pie
	want := map[string]int{"arm_relic": 1, "upgrade_stone": 2 * 2 * 7, "dish_steak_6": 3, "dish_pie_6": 2}
	for _, it := range a.Items {
		if want[it.Base] != it.Qty || it.Bd != 1 {
			t.Fatalf("%s x%d: %+v", it.Base, it.Qty, a.Items)
		}
		delete(want, it.Base)
	}
	if len(want) != 0 {
		t.Fatalf("missing %v", want)
	}
	if g := r.SEPrivilege(1, 5, 1, 10, false, "knight", 0).Gold; g != 0 && g != 2*210*10 {
		t.Fatalf("a regular gold day is 2 x the hourly gold of 10 levels: %d", g)
	}

	w, p, conn, clock, _ := joinLife(t, `{}`)
	clock.Set(time.UnixMilli(4*int64(dayMs/time.Millisecond) + 12*3_600_000))
	for len(p.bag.Inv) < w.deps.Data.Items.BagSize {
		p.bag.Inv = append(p.bag.Inv, item.Item{UID: newUID(), Base: "cloth_robe", Ilvl: 1, Aff: []item.Affix{}, Qty: 1})
	}
	se(w, p, "priv", Input{D: 1})
	if why(conn) != item.ErrBagFull.Error() || p.life.SE.R != 0 {
		t.Fatalf("a full bag keeps the day unclaimed: %v %+v", why(conn), p.life.SE)
	}
}

func joinRules(t *testing.T) *item.Rules {
	t.Helper()
	w, _, _ := setup(t)
	return w.deps.Data.Items
}

func TestLevelEmpowermentGear(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	se(w, p, "lvl", Input{M: json.RawMessage(`10`)})
	if why(conn) != errSeNone.Error() {
		t.Fatalf("level 1: %v", why(conn))
	}
	w.mu.Lock()
	p.char.Level = 35
	w.mu.Unlock()
	se(w, p, "lvl", Input{M: json.RawMessage(`15`)})
	if why(conn) != errSeMile.Error() {
		t.Fatalf("not a milestone: %v", why(conn))
	}
	se(w, p, "lvl", Input{M: json.RawMessage(`10`)})
	rar := map[int]int{}
	for _, it := range p.bag.Inv {
		if it.Ilvl != 10 || it.Bd != 1 {
			t.Fatalf("milestone item level and bound: %+v", it)
		}
		rar[it.Rar]++
	}
	if rar[4] != 1 || rar[3] != 1 || rar[2] != 2 || p.life.SE.LC != 1 {
		t.Fatalf("1 Legendary, 1 Epic, 2 Rare: %v %+v", rar, p.life.SE)
	}
	se(w, p, "lvl", Input{M: json.RawMessage(`10`)})
	if why(conn) != errClaimed.Error() {
		t.Fatalf("once: %v", why(conn))
	}
	n := len(p.bag.Inv)
	se(w, p, "lvl", Input{M: json.RawMessage(`"all"`)})
	if p.life.SE.LC != 7 || len(p.bag.Inv) != n+8 {
		t.Fatalf("all ready levels (20, 30): %+v %d", p.life.SE, len(p.bag.Inv)-n)
	}
	se(w, p, "lvl", Input{M: json.RawMessage(`"all"`)})
	if why(conn) != errSeNone.Error() {
		t.Fatalf("nothing left: %v", why(conn))
	}
}

func TestSigilMilestone(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	w.mu.Lock()
	p.char.Level = 80
	w.mu.Unlock()
	se(w, p, "sigil", Input{M: json.RawMessage(`80`)})
	if p.life.SE.SC != 8 || len(p.bag.Inv) == 0 {
		t.Fatalf("claimed: %+v %v", p.life.SE, why(conn))
	}
	s := p.bag.Inv[len(p.bag.Inv)-1]
	if _, _, ok := item.SigilOf(s.Base); !ok || s.St != 2 || len(s.Sks) != 1 || s.Bd != 1 {
		t.Fatalf("a bound tier 2 sigil (level 80) with one skill: %+v", s)
	}
	for _, sk := range s.Sks {
		if w.deps.Data.Skills.JobOf(sk.ID) != "knight" {
			t.Fatalf("a skill of the class: %s", sk.ID)
		}
	}
	se(w, p, "sigil", Input{M: json.RawMessage(`90`)})
	if why(conn) != errSeNone.Error() {
		t.Fatalf("not reached: %v", why(conn))
	}
}

func TestFiestaAndBlessingScroll(t *testing.T) {
	w, p, conn, clock, _ := joinLife(t, `{}`)
	se(w, p, "fiesta", Input{})
	if why(conn) != "Earn 2000 more activity points this week" {
		t.Fatalf("nothing earned: %v", why(conn))
	}
	w.mu.Lock()
	p.life.SE.AE = 4500
	w.mu.Unlock()
	se(w, p, "fiesta", Input{})
	if p.bag.CountBase("bless_scroll") != 4 || p.life.SE.AC != 2 {
		t.Fatalf("two claims of two scrolls: %d %+v", p.bag.CountBase("bless_scroll"), p.life.SE)
	}
	se(w, p, "fiesta", Input{})
	if why(conn) != "Earn 1500 more activity points this week" {
		t.Fatalf("%v", why(conn))
	}
	w.mu.Lock()
	p.life.SE.AE = 9000
	w.mu.Unlock()
	se(w, p, "fiesta", Input{})
	se(w, p, "fiesta", Input{})
	if p.bag.CountBase("bless_scroll") != 6 || p.life.SE.AC != 3 || why(conn) != "At most 3 Fiesta claims a week: come back next week" {
		t.Fatalf("three a week: %d %v", p.bag.CountBase("bless_scroll"), why(conn))
	}

	uid := p.bag.Inv[0].UID
	w.Handle(p, Input{T: "inv", Op: "use", UID: uid})
	if got := p.life.Act.Bless - clock.Now().UnixMilli(); got != 3*3_600_000 || p.bag.CountBase("bless_scroll") != 5 {
		t.Fatalf("a scroll adds 3 hours: %d", got)
	}
	w.mu.Lock()
	p.life.Act.Bless = clock.Now().UnixMilli() + 22*3_600_000
	w.mu.Unlock()
	w.Handle(p, Input{T: "inv", Op: "use", UID: uid})
	if p.bag.CountBase("bless_scroll") != 5 || p.life.Act.Bless != clock.Now().UnixMilli()+22*3_600_000 {
		t.Fatalf("a scroll that would pass 24 hours is kept: %v", why(conn))
	}
}

func TestActivityPointsEarningAndDailyCap(t *testing.T) {
	w, p, conn, clock, _ := joinLife(t, `{}`)
	earn := func(kind string, n int) {
		w.mu.Lock()
		w.track(p, kind, n)
		w.mu.Unlock()
	}
	earn("dailyq", 1)
	earn("wboss", 1)
	earn("cook", 1)
	earn("energy", 10)
	if p.life.Act.N != 40+80+50+10 || p.life.SE.AE != 180 {
		t.Fatalf("daily quest 40, boss reward 80, craft 50, 1 per energy: %+v %+v", p.life.Act, p.life.SE)
	}
	if m := conn.last("act"); m == nil || m["src"] != "gather" {
		t.Fatalf("the client is told: %v", m)
	}
	earn("energy", 5000)
	if p.life.Act.Today != apDayCap || p.life.Act.N != apDayCap {
		t.Fatalf("at most 1000 a day: %+v", p.life.Act)
	}
	w.mu.Lock()
	p.life.Act.N = 0 // spending does not give the day's room back
	w.mu.Unlock()
	earn("craft", 1)
	if p.life.Act.N != 0 {
		t.Fatal("capped")
	}
	clock.Add(dayMs)
	w.mu.Lock()
	w.apLogin(p)
	w.apLogin(p)
	w.mu.Unlock()
	if p.life.Act.N != 100 || p.life.Act.Today != 100 {
		t.Fatalf("the daily login gives 100 once, the cap starts over: %+v", p.life.Act)
	}
}

func TestWardrobeAppearanceAndVisibility(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	other := w.Join(&fakeConn{}, Character{ID: 2, UUID: "u-2", Name: "Bo", Job: "knight", Stage: 1, Level: 1})
	life(w, p, "look", Input{Slot: "helmet", Base: "plate_helm"})
	if why(conn) != errNoLook.Error() {
		t.Fatalf("not collected: %v", why(conn))
	}
	life(w, p, "look", Input{Slot: "ring", Base: ""})
	if why(conn) != errLookSlot.Error() {
		t.Fatalf("slot: %v", why(conn))
	}
	w.mu.Lock()
	p.bag.Eq["helmet"] = item.Item{UID: "h1", Base: "plate_helm", Ilvl: 1, Aff: []item.Affix{}, Qty: 1}
	if !w.noteLooks(p) {
		t.Fatal("wearing a helmet collects its look")
	}
	p.ap["helmet"], p.ap["helmetColor"] = float64(1), float64(2) // the creation look
	w.mu.Unlock()
	life(w, p, "look", Input{Slot: "armor", Base: "plate_helm"})
	if why(conn) != errNoLook.Error() {
		t.Fatalf("a helmet is not an armour look: %v", why(conn))
	}
	life(w, p, "look", Input{Slot: "helmet", Base: "plate_helm"})
	if p.life.Tmog["helmet"] != "plate_helm" || p.ap["helmet"] != float64(3) || p.ap["helmetColor"] != float64(6) {
		t.Fatalf("applied: %+v %v", p.life.Tmog, p.ap)
	}
	sees := func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		p.zone.buildGrid()
		snap := p.zone.snapFor(other, w.nowMs())
		for _, a := range snap["add"].([]any) {
			if m, ok := a.(map[string]any); ok && m["id"] == p.char.ID {
				var ap map[string]any
				_ = json.Unmarshal(m["ap"].(rawJSON), &ap)
				return ap["helmet"] == float64(3)
			}
		}
		return false
	}
	if !sees() {
		t.Fatal("zone-mates must see the new look")
	}
	if conn.last("life")["life"].(map[string]any)["tmog"].(map[string]any)["helmet"] != "plate_helm" {
		t.Fatal("the client is told")
	}
	life(w, p, "look", Input{Slot: "helmet", Base: ""})
	if len(p.life.Tmog) != 0 || p.ap["helmet"] != float64(1) || p.ap["helmetColor"] != float64(2) {
		t.Fatalf("cleared restores the creation look: %v", p.ap)
	}
	if sees() {
		t.Fatal("others see the real look again")
	}
}

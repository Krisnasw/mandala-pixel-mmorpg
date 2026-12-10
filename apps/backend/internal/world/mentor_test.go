package world

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	mentoruc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/mentor"
)

// fakeMentor answers the mentor usecase with what a test sets; the rules themselves are tested in the usecase.
type fakeMentor struct {
	mu     sync.Mutex
	view   mentoruc.View
	asked  mentoruc.Asked
	ended  mentoruc.Ended
	events []mentoruc.Event
	err    error
	calls  []string
	bought []int // costs
	saved  entities.CharacterProgress
	levels [][2]int
}

func (f *fakeMentor) rec(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }

func (f *fakeMentor) List(context.Context, int64) (mentoruc.View, error) { return f.view, nil }
func (f *fakeMentor) Ask(_ context.Context, _ int64, name string) (mentoruc.Asked, error) {
	f.rec("ask " + name)
	return f.asked, f.err
}
func (f *fakeMentor) Accept(_ context.Context, _, other int64) (mentoruc.Asked, error) {
	f.rec("accept")
	return f.asked, f.err
}
func (f *fakeMentor) Remove(_ context.Context, _, other int64) (mentoruc.Ended, error) {
	f.rec("remove")
	return f.ended, f.err
}
func (f *fakeMentor) Levelled(_ context.Context, _ int64, from, to int) ([]mentoruc.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.levels = append(f.levels, [2]int{from, to})
	return f.events, nil
}
func (f *fakeMentor) Buy(_ context.Context, _ int64, cost int, sage bool, p entities.CharacterProgress) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bought, f.saved = append(f.bought, cost), p
	f.view.Stats.Points -= cost
	f.view.Stats.Sage = f.view.Stats.Sage || sage
	return nil
}

func sysTexts(c *fakeConn) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, m := range c.msgs {
		if m["t"] == "sys" {
			out = append(out, m["text"].(string))
		}
	}
	return out
}

// mentorPair has Tess (id 1, level 100) and Bran (id 2, level 20) online with the fake store.
func mentorPair(t *testing.T) (*World, *fakeMentor, *Player, *Player, *fakeConn, *fakeConn) {
	t.Helper()
	w, _, c := setup(t)
	f := &fakeMentor{}
	w.deps.Mentor = f
	ca, cb := &fakeConn{}, &fakeConn{}
	c.Level = 100
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name, c2.Level = 2, "u-2", "Bran", 20
	b := w.Join(cb, c2)
	w.saves.Wait()
	return w, f, a, b, ca, cb
}

func TestMentorListSendsThePanel(t *testing.T) {
	w, f, a, b, ca, cb := mentorPair(t)
	f.view = mentoruc.View{
		Links: []entities.MentorLink{{ID: 2, Name: "Bran", Level: 20, Job: "mage", Accepted: true}, {ID: 9, Name: "Zed", Level: 30, Incoming: true}, {ID: 8, Name: "Yan", Level: 50}},
		Stats: entities.MentorStats{Points: 4, Earned: 9, Graduates: 2, CooldownUntil: 77},
	}
	w.Handle(a, Input{T: "mentor", Op: "list"})
	w.saves.Wait()
	v := ca.last("mentor")["v"].(map[string]any)
	if v["points"] != 4.0 || v["earned"] != 9.0 || v["graduates"] != 2.0 || v["cooldownUntil"] != 77.0 {
		t.Fatalf("stats: %v", v)
	}
	want := map[float64][]any{2: {"bond", "apprentice", true}, 9: {"in", "apprentice", false}, 8: {"out", "apprentice", false}}
	for _, e := range v["list"].([]any) {
		e := e.(map[string]any)
		if w := want[e["id"].(float64)]; e["state"] != w[0] || e["role"] != w[1] || e["online"] != w[2] {
			t.Fatalf("row %v, want %v", e, w)
		}
	}
	if !slices.Equal(a.mentor.ids, []int64{2, 9, 8}) || a.mentor.mentor != 0 {
		t.Fatalf("cache %+v", a.mentor)
	}

	// From the apprentice's side the mentor row says so, and presence reaches the mentor list.
	f.view = mentoruc.View{Links: []entities.MentorLink{{ID: 1, Name: "Tess", Level: 100, Mentor: true, Accepted: true}}}
	w.Handle(b, Input{T: "mentor", Op: "list"})
	w.saves.Wait()
	if b.mentor.mentor != 1 || cb.last("mentor")["v"].(map[string]any)["list"].([]any)[0].(map[string]any)["role"] != "mentor" {
		t.Fatalf("apprentice side: %+v", b.mentor)
	}
	w.Leave(a)
	if off := cb.last("presence")["off"].([]any); len(off) != 1 || off[0] != 1.0 {
		t.Fatal("a mentor logging off is announced to the apprentice")
	}
}

func TestMentorAskAcceptEnd(t *testing.T) {
	w, f, a, b, ca, cb := mentorPair(t)
	mentor := entities.MentorChar{ID: 1, Name: "Tess", Level: 100}
	apprentice := entities.MentorChar{ID: 2, Name: "Bran", Level: 20}

	// The mentor offers.
	f.asked = mentoruc.Asked{Me: mentor, Other: apprentice, AsMentor: true}
	w.Handle(a, Input{T: "mentor", Op: "ask", Name: "Bran"})
	w.saves.Wait()
	if got := sysTexts(ca); got[len(got)-1] != "Mentor request sent to Bran." {
		t.Fatalf("sender: %v", got)
	}
	if got := sysTexts(cb); got[len(got)-1] != "Tess offers to be your mentor. Open the friends list to answer." {
		t.Fatalf("receiver: %v", got)
	}

	// A refused request answers with the rule's own text and tells nobody else.
	f.err = mentoruc.ErrAsked
	w.Handle(a, Input{T: "mentor", Op: "ask", Name: "Bran"})
	w.saves.Wait()
	if ca.last("no")["why"] != mentoruc.ErrAsked.Error() {
		t.Fatalf("refusal: %v", ca.last("no"))
	}
	// A store failure is "try again", not the rule text.
	f.err = errors.New("db down")
	w.Handle(a, Input{T: "mentor", Op: "ask", Name: "Bran"})
	w.saves.Wait()
	if ca.last("no")["why"] != errTryLater.Error() {
		t.Fatalf("store failure: %v", ca.last("no"))
	}
	f.err = nil

	// Bran accepts.
	f.asked = mentoruc.Asked{Me: apprentice, Other: mentor, Bonded: true}
	w.Handle(b, Input{T: "mentor", Op: "accept", ID: 1})
	w.saves.Wait()
	for _, c := range []*fakeConn{ca, cb} {
		if got := sysTexts(c); got[len(got)-1] != "Tess is now the mentor of Bran." {
			t.Fatalf("bond notice: %v", got)
		}
	}

	// Ending the bond tells both.
	f.ended = mentoruc.Ended{Other: entities.MentorLink{ID: 2, Name: "Bran"}, Bond: true, Waiting: true}
	w.Handle(a, Input{T: "mentor", Op: "remove", ID: 2})
	w.saves.Wait()
	if got := sysTexts(cb); got[len(got)-1] != "The mentorship between Tess and Bran has ended." {
		t.Fatalf("end notice: %v", got)
	}
	w.Handle(a, Input{T: "mentor", Op: "nonsense"})
	if ca.last("no")["why"] != errMentorOp.Error() {
		t.Fatal("unknown op")
	}
}

func TestMentorShop(t *testing.T) {
	w, f, a, _, ca, _ := mentorPair(t)
	f.view = mentoruc.View{Stats: entities.MentorStats{Points: 6, Earned: 6}}
	w.Handle(a, Input{T: "mentor", Op: "list"})
	w.saves.Wait()
	buy := func(id string) { w.Handle(a, Input{T: "mentor", Op: "buy", Item: id}); w.saves.Wait() }

	buy("nothing")
	if ca.last("no")["why"] != errMentorShop.Error() {
		t.Fatal("unknown line")
	}
	buy("sage") // 50 points
	if ca.last("no")["why"] != "Not enough Mentor Points: Title: Sage Mentor costs 50." || a.mentor.stats.Points != 6 {
		t.Fatalf("short: %v", ca.last("no"))
	}

	// A full bag refuses and spends nothing.
	full := slices.Clone(a.bag.Inv)
	for i := len(a.bag.Inv); i < w.deps.Data.Items.BagSize; i++ {
		a.bag.Inv = append(a.bag.Inv, item.Item{UID: newUID(), Base: "iron_ore", Ilvl: 1, Aff: []item.Affix{}, Qty: 1})
	}
	buy("scroll")
	if ca.last("no")["why"] != item.ErrBagFull.Error() || a.mentor.stats.Points != 6 || len(f.bought) != 0 {
		t.Fatalf("full bag: %v %v", ca.last("no"), f.bought)
	}
	a.bag.Inv = full

	buy("scroll")
	if a.bag.CountBase("scroll_random") != 1 || a.mentor.stats.Points != 0 || !slices.Equal(f.bought, []int{6}) {
		t.Fatalf("bought: %d points %d %v", a.bag.CountBase("scroll_random"), a.mentor.stats.Points, f.bought)
	}
	var inv []item.Item
	if err := json.Unmarshal(f.saved.Inventory, &inv); err != nil || !slices.ContainsFunc(inv, func(i item.Item) bool { return i.Base == "scroll_random" }) {
		t.Fatalf("the bag is committed with the points: %v", err)
	}
	if got := sysTexts(ca); got[len(got)-1] != "Bought Random Rune Scroll for 6 Mentor Points." {
		t.Fatalf("notice: %v", got)
	}

	// The title is bought once.
	a.mentor.stats.Points, f.view.Stats.Points = 50, 50
	buy("sage")
	if !a.mentor.stats.Sage || a.mentor.stats.Points != 0 {
		t.Fatal("title unlocked")
	}
	a.mentor.stats.Points, f.view.Stats.Points = 50, 50
	buy("sage")
	if ca.last("no")["why"] != errMentorOwn.Error() || a.mentor.stats.Points != 50 {
		t.Fatal("a second title is refused")
	}
}

func TestMentorLevelsCreditTheMentor(t *testing.T) {
	w, f, a, b, ca, cb := mentorPair(t)
	b.mentor = mentorState{loaded: true, mentor: 1}
	f.events = []mentoruc.Event{{Mentor: entities.MentorChar{ID: 1, Name: "Tess"}, Apprentice: entities.MentorChar{ID: 2, Name: "Bran"}, Level: 30, Points: 1}}
	w.mu.Lock()
	b.char.Exp = 0
	w.gainExp(b, 1_000_000)
	w.mu.Unlock()
	w.saves.Wait()
	f.mu.Lock()
	got := f.levels
	f.mu.Unlock()
	if len(got) != 1 || got[0][0] != 20 || got[0][1] != b.char.Level || b.char.Level <= 20 {
		t.Fatalf("levels reported: %v (now %d)", got, b.char.Level)
	}
	if t1 := sysTexts(ca); t1[len(t1)-1] != "Your apprentice Bran reached level 30. You earned 1 Mentor Points." {
		t.Fatalf("mentor told: %v", t1)
	}
	f.events = []mentoruc.Event{{Mentor: entities.MentorChar{ID: 1, Name: "Tess"}, Apprentice: entities.MentorChar{ID: 2, Name: "Bran"}, Level: 70, Points: 5, Graduated: true}}
	w.mu.Lock()
	b.mentor = mentorState{loaded: true, mentor: 1}
	w.mentorLevelled(b, 69, 70)
	w.mu.Unlock()
	w.saves.Wait()
	if t2 := sysTexts(cb); t2[len(t2)-1] != "You have graduated! Your apprenticeship with Tess is complete." {
		t.Fatalf("apprentice told: %v", t2)
	}
	_ = a
}

func TestMentorExpBonus(t *testing.T) {
	w, _, a, b, _, _ := mentorPair(t)
	b.mentor = mentorState{loaded: true, mentor: 1}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.mentorBonus(b) != 0 || w.mentorBonus(a) != 0 {
		t.Fatal("no bonus outside a party")
	}
	a.party, b.party = 5, 5
	if w.mentorBonus(b) != mentorExpPct || w.mentorBonus(a) != 0 {
		t.Fatalf("the apprentice gains while with the mentor: %v", w.mentorBonus(b))
	}
	if got := w.expBonus(b, 100); got != 110 {
		t.Fatalf("EXP of a 100 kill: %d", got)
	}
	a.party = 6
	if w.mentorBonus(b) != 0 {
		t.Fatal("another party")
	}
	a.party = 5
	w.leaveLocked(a)
	if w.mentorBonus(b) != 0 {
		t.Fatal("the mentor went away")
	}
}

func TestMentorNeedsAStore(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.Handle(p, Input{T: "mentor", Op: "list"})
	if conn.last("no")["why"] != errNotYet.Error() {
		t.Fatal("without a store the panel is unavailable")
	}
}

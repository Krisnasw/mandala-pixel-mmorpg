package world

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

const cfgOK = `{"attack":true,"skillList":[],"bar":[]}`

func afkStart(t *testing.T) (*World, *testClock, *fakeProgress, Character, *Player, *fakeConn) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	fp := w.deps.Progress.(*fakeProgress)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.Handle(p, Input{T: "auto", On: true, Cfg: json.RawMessage(cfgOK)})
	return w, clock, fp, c, p, conn
}

func TestAfkInfoAndRefusals(t *testing.T) {
	w, _, c := dungeonWorld(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	ask := func() map[string]any {
		w.Handle(p, Input{T: "afk", Op: "info"})
		return conn.last("afk")
	}
	if m := ask(); m["left"] != float64(afkCapSecs) || m["cap"] != float64(afkCapSecs) || m["no"] != "hunting" {
		t.Fatalf("hunting must come first: %v", m)
	}
	w.Handle(p, Input{T: "auto", On: true, Cfg: json.RawMessage(cfgOK)})
	if m := ask(); m["no"] != nil {
		t.Fatalf("free to go: %v", m)
	}

	w.mu.Lock()
	p.tagUntil = w.nowMs() + 4500
	w.mu.Unlock()
	if m := ask(); m["no"] != "tagged" || m["sec"] != 5.0 {
		t.Fatalf("a fresh fight: %v", m)
	}
	w.mu.Lock()
	p.tagUntil, p.arena = 0, true
	w.mu.Unlock()
	if m := ask(); m["no"] != "instance" {
		t.Fatalf("not in the arena: %v", m)
	}
	w.mu.Lock()
	p.arena, p.deadUntil = false, w.nowMs()+1000
	w.mu.Unlock()
	if m := ask(); m["no"] != "dead" {
		t.Fatalf("dead: %v", m)
	}
	w.Handle(p, Input{T: "afk", Op: "start"})
	if conn.last("afk")["ok"] != nil || p.life.AFK.On {
		t.Fatal("a refused start changes nothing")
	}
	w.Handle(p, Input{T: "afk", Op: "stop"})
	if conn.last("no")["why"] != errNotYet.Error() {
		t.Fatal("unknown op")
	}
}

func TestAfkPaysTheTimeAwayAtLogin(t *testing.T) {
	w, clock, fp, c, p, conn := afkStart(t)
	w.Handle(p, Input{T: "afk", Op: "start"})
	if conn.last("afk")["ok"] != true || !p.life.AFK.On || p.life.AFK.Zone != "eldoria" {
		t.Fatalf("start: %v", conn.last("afk"))
	}
	w.saves.Wait()
	if !json.Valid(fp.saves[c.ID].Life) {
		t.Fatal("the away state is saved before the client leaves")
	}
	w.Leave(p)
	w.saves.Wait()

	clock.Add(time.Hour)
	c.Life = fp.saves[c.ID].Life
	conn2 := &fakeConn{}
	p2 := w.Join(conn2, c)
	m := conn2.last("afk")
	sum, _ := m["sum"].(map[string]any)
	if sum == nil || sum["secs"] != 3600.0 || sum["kills"] != float64(3600/afkKillSecs) || sum["why"] != "login" {
		t.Fatalf("summary: %v", m)
	}
	if sum["exp"].(float64) <= 0 || sum["gold"].(float64) <= 0 || p2.char.Gold != int64(sum["gold"].(float64)) {
		t.Fatalf("the hour pays: %v, gold %d", sum, p2.char.Gold)
	}
	if p2.char.Level == 1 && p2.char.Exp == 0 {
		t.Fatal("EXP is applied")
	}
	if m["left"] != float64(afkCapSecs-3600) || p2.life.AFK.On || p2.life.AFK.Used != 3600 {
		t.Fatalf("the hour is used: %v %+v", m, p2.life.AFK)
	}
	life := conn2.last("life")["life"].(map[string]any)["afk"].(map[string]any)
	if life["on"] != false || life["used"] != 3600.0 {
		t.Fatalf("life.afk: %v", life)
	}
}

func TestAfkBudgetAndDayReset(t *testing.T) {
	w, clock, fp, c, p, _ := afkStart(t)
	w.Handle(p, Input{T: "afk", Op: "start"})
	w.Leave(p)
	w.saves.Wait()
	clock.Add(9 * time.Hour) // more than the day's 4 h (and still the same UTC day: the clock starts at 00:16)
	c.Life = fp.saves[c.ID].Life
	conn := &fakeConn{}
	p2 := w.Join(conn, c)
	sum := conn.last("afk")["sum"].(map[string]any)
	if sum["secs"] != float64(afkCapSecs) || sum["why"] != "budget" {
		t.Fatalf("capped at the budget: %v", sum)
	}
	w.Handle(p2, Input{T: "auto", On: true, Cfg: json.RawMessage(cfgOK)})
	w.Handle(p2, Input{T: "afk", Op: "info"})
	if m := conn.last("afk"); m["left"] != 0.0 || m["no"] != "budget" {
		t.Fatalf("spent: %v", m)
	}
	w.Handle(p2, Input{T: "afk", Op: "start"})
	if p2.life.AFK.On {
		t.Fatal("no start without time left")
	}
	clock.Add(24 * time.Hour) // 00:00 UTC passes
	w.Handle(p2, Input{T: "afk", Op: "info"})
	if m := conn.last("afk"); m["left"] != float64(afkCapSecs) || m["no"] != nil {
		t.Fatalf("a new day: %v", m)
	}
}

func TestAfkEndsWhenTheBagIsFull(t *testing.T) {
	w, clock, fp, c, p, _ := afkStart(t)
	w.Handle(p, Input{T: "afk", Op: "start"})
	w.Leave(p)
	w.saves.Wait()
	clock.Add(time.Hour)
	var inv []item.Item
	_ = json.Unmarshal(fp.saves[c.ID].Inventory, &inv)
	for len(inv) < w.deps.Data.Items.BagSize {
		inv = append(inv, item.Item{UID: newUID(), Base: "iron_ore", Ilvl: 1, Aff: []item.Affix{}, Qty: 1, Up: len(inv)})
	}
	c.Inventory, _ = json.Marshal(inv)
	c.Life = fp.saves[c.ID].Life
	conn := &fakeConn{}
	w.Join(conn, c)
	sum := conn.last("afk")["sum"].(map[string]any)
	if sum["why"] != "full" || sum["secs"].(float64) >= 3600 {
		t.Fatalf("a full bag ends it early: %v", sum)
	}
}

func TestProRefusals(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	for _, op := range []string{"seen", "take", "talk"} {
		w.Handle(p, Input{T: "pro", Op: op})
		if conn.last("no")["why"] != errProOut.Error() {
			t.Fatalf("%s outside the prologue", op)
		}
	}
	w.Handle(p, Input{T: "pro", Op: "replay"})
	if conn.last("no")["why"] != errNotYet.Error() {
		t.Fatal("replay is not available")
	}
}

package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// stepOnPortal puts the player on the start zone's portal to `to` and runs one tick.
func stepOnPortal(t *testing.T, w *World, p *Player, to string) {
	t.Helper()
	for _, pt := range p.zone.def.Portals {
		if pt.To == to {
			w.mu.Lock()
			p.x, p.y = gamedata.TileCenter(pt.TX), gamedata.TileCenter(pt.TY)
			p.zone.tickPlayer(p, 1_000_000, 0.05)
			w.mu.Unlock()
			return
		}
	}
	t.Fatalf("no portal to %s", to)
}

func TestPortalNeedsLevelThenMovesZone(t *testing.T) {
	w, fp, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	stepOnPortal(t, w, p, "starfields")
	if p.zone.def.ID != StartZone || conn.last("no") == nil {
		t.Fatal("a level 1 character must be refused at the starfields portal")
	}
	refusals := len(conn.msgs)
	w.mu.Lock()
	p.zone.tickPlayer(p, 1_000_050, 0.05)
	w.mu.Unlock()
	if len(conn.msgs) != refusals {
		t.Fatal("standing on the portal must not repeat the refusal every tick")
	}

	p.char.Level = 10
	w.mu.Lock()
	p.onPortal = false
	w.mu.Unlock()
	stepOnPortal(t, w, p, "starfields")
	if p.zone.def.ID != "starfields" || conn.last("welcome")["zone"] != "starfields" {
		t.Fatalf("portal must move the player and send a new welcome, in %s", p.zone.def.ID)
	}
	if w.zones[StartZone].players[c.ID] != nil {
		t.Fatal("the player must leave the old zone")
	}
	w.saves.Wait()
	if fp.saves[c.ID].Zone != "starfields" {
		t.Fatal("the new zone must be saved")
	}

	w.Leave(p)
	c.Level, c.Zone, c.X, c.Y, c.HasPos = 10, "starfields", p.x, p.y, true
	p2 := w.Join(&fakeConn{}, c)
	if p2.zone.def.ID != "starfields" {
		t.Fatal("rejoining must put the character back in its saved zone")
	}
}

func TestWaykeeperAttunesAndTeleports(t *testing.T) {
	w, _, c := setup(t)
	c.Level = 10
	conn := &fakeConn{}
	p := w.Join(conn, c)
	d := w.deps.Data
	home := d.Object(StartZone, "waykeeper")

	w.mu.Lock()
	p.x, p.y = home.X, home.Y+40
	w.mu.Unlock()
	w.Handle(p, Input{T: "obj", Op: "tp", To: "starfields"})
	if conn.last("no")["why"] != errNotAttuned.Error() {
		t.Fatal("travel to a zone never visited must be refused")
	}

	// Walk into starfields, attune its waykeeper, come back.
	stepOnPortal(t, w, p, "starfields")
	wk := d.Object("starfields", "waykeeper")
	w.mu.Lock()
	p.x, p.y = wk.X, wk.Y+40
	p.zone.tickPlayer(p, 1_000_100, 0.05)
	w.mu.Unlock()
	if conn.last("disc") == nil {
		t.Fatal("standing by a waykeeper must attune its waypoint")
	}
	w.Handle(p, Input{T: "obj", Op: "recall"})
	if p.zone.def.ID != "starfields" {
		t.Fatal("recall goes to this zone's own town")
	}
	w.mu.Lock()
	w.transfer(p, StartZone, home.X, home.Y+40)
	w.mu.Unlock()

	w.Handle(p, Input{T: "obj", Op: "tp", To: "starfields"})
	if conn.last("no")["why"] != errNoGold.Error() {
		t.Fatal("travel costs gold")
	}
	p.char.Gold = 100
	w.Handle(p, Input{T: "obj", Op: "tp", To: "starfields"})
	if p.zone.def.ID != "starfields" || p.char.Gold != 100-d.TeleportCost("starfields") {
		t.Fatalf("teleport: zone %s gold %d", p.zone.def.ID, p.char.Gold)
	}
	if p.y != wk.Y+d.Travel.TpArrive {
		t.Fatal("arrival is just below the target waykeeper")
	}
}

func TestNoTravelInCombat(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.mu.Lock()
	p.lastCombat = w.nowMs()
	w.mu.Unlock()
	w.Handle(p, Input{T: "obj", Op: "recall"})
	if conn.last("no")["why"] != errInCombat.Error() {
		t.Fatal("recall in combat must be refused")
	}
}

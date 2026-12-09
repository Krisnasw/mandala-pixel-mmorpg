package world

import (
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

func TestWorldBoss(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	b := w.deps.Data.WorldBosses.List[0] // the Shadow Knight in Dreadmoor
	ca, cb := &fakeConn{}, &fakeConn{}
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
	bb := w.Join(cb, c2)
	if list := ca.last("wbosses")["list"].([]any); len(list) != 14 || list[0].(map[string]any)["alive"] != true {
		t.Fatalf("the list on join: %v", list)
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	x, y := gamedata.TileCenter(b.TX), gamedata.TileCenter(b.TY)
	w.transfer(a, b.Zone, x, y)
	w.transfer(bb, b.Zone, x, y)
	var boss *monster
	for _, m := range a.zone.monsters {
		if m.world {
			boss = m
		}
	}
	md := w.deps.Data.Monsters[b.Type]
	if boss == nil || boss.def.ID != b.Type || boss.def.HP != int(float64(md.HP)*0.6+0.5) {
		t.Fatal("the boss stands in its zone at 60% health")
	}

	now := w.nowMs()
	r0 := len(bb.bag.Inv)
	a.life.RW.Day, a.life.RW.WB = day(now), 3 // a has no reward left today
	z := a.zone
	z.hurtMonster(boss, bb, boss.def.HP/100-1, now) // just under 1%
	z.hurtMonster(boss, a, boss.hp, now)
	if boss.alive() {
		t.Fatal("down")
	}
	if len(bb.bag.Inv) != r0 || bb.life.RW.WB != 0 || a.life.RW.WB != 3 {
		t.Fatal("under 1% or over the daily cap: no reward")
	}

	clock.Add(time.Duration(md.RespawnMs) * time.Millisecond)
	z.tick(w.nowMs())
	if !boss.alive() || boss.dmg != nil {
		t.Fatal("it comes back with a clean slate")
	}
	clock.Add(24 * time.Hour) // a new day
	z.hurtMonster(boss, bb, boss.def.HP/50, w.nowMs())
	z.hurtMonster(boss, a, boss.hp, w.nowMs())
	if a.life.RW.WB != 1 || bb.life.RW.WB != 1 || len(bb.bag.Inv) <= r0 {
		t.Fatalf("both took a reward: %d %d", a.life.RW.WB, bb.life.RW.WB)
	}
}

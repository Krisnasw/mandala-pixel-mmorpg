package world

// World bosses: the client's WORLD_BOSSES stand at fixed spots of their zones and respawn after their
// respawnMs. Everyone in the zone who dealt at least 1% of a boss's health when it falls takes a reward
// (a boss-level elite drop with its gold), up to the client's daily cap; they also get its "boss" quest credit.
// shortcut: no adds or enrage; add with those systems.

import "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"

const wbListMs = 5000 // how often the boss list ({t:"wbosses"}) is resent

func day(now int64) int64 { return now / 86_400_000 } // the client's Np: days since the epoch, UTC

// wbLeft is how many world boss rewards the player may still take today.
func (w *World) wbLeft(p *Player) int {
	w.rwRoll(p)
	return max(0, w.deps.Data.WorldBosses.RewardsPerDay-p.life.RW.WB)
}

func (w *World) worldBossDown(z *zone, m *monster, share []*Player) {
	need := max(1, m.def.HP/100)
	gold, drop := m.def.Rates()
	for id, dealt := range m.dmg {
		p := z.players[id]
		if p == nil || dealt < need {
			continue
		}
		if !inPlayers(share, p) { // the killer's group already got its credit
			w.questKill(p, m.def.ID)
		}
		if w.wbLeft(p) == 0 {
			w.sys(p, "", "No boss reward left today")
			continue
		}
		p.life.RW.WB++
		w.seasonGain(p, "wboss")
		w.track(p, "wboss", 1)
		w.giveLoot(p, m.def.Level, true, drop, gold)
		w.bossScrolls(p, "world", m.def.Level)
		w.cosDrop(p, m.def.ID)
		w.giveDrops(p, item.WorldBossArm(w.deps.Rand, m.def.Level)) // the client's B$
		w.giveDrops(p, w.wbPets(m.def.Level))
		w.giveDrops(p, w.reins(w.deps.Data.Comp.WorldMount(w.deps.Rand, m.def.Level)))
		w.sendLife(p)
	}
	w.sendWorldBosses(nil)
}

func inPlayers(list []*Player, p *Player) bool {
	for _, o := range list {
		if o == p {
			return true
		}
	}
	return false
}

// sendWorldBosses sends the boss list to one player, or to everyone when p is nil.
func (w *World) sendWorldBosses(p *Player) {
	list := []map[string]any{}
	for _, b := range w.deps.Data.WorldBosses.List {
		alive, hp := true, 1.0 // a zone nobody has opened yet spawns its boss fresh
		if z := w.zones[b.Zone]; z != nil {
			for _, m := range z.monsters {
				if m.world && m.def.ID == b.Type {
					alive, hp = m.alive(), float64(m.hp)/float64(max(1, m.def.HP))
				}
			}
		}
		list = append(list, map[string]any{"type": b.Type, "zone": b.Zone, "alive": alive, "hp": hp,
			"pvp": w.deps.Data.IsDepths(b.Zone)})
	}
	msg := map[string]any{"t": "wbosses", "list": list}
	if p != nil {
		w.send(p.conn, msg)
		return
	}
	for _, o := range w.players {
		w.send(o.conn, msg)
	}
}

func (w *World) tickWorldBosses(now int64) {
	if now-w.wbSentAt >= wbListMs {
		w.wbSentAt = now
		w.sendWorldBosses(nil)
	}
}

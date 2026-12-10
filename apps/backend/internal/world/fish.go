package world

import (
	"errors"
	"fmt"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

const (
	fishCooldownMs = 4000 // iDe (FISH_COOLDOWN_MS)
	waterTile      = 2    // the tile id At() reports for water
	waterReach     = 2    // atWater(): water within 2 tiles of the feet
)

var (
	errNoFishing   = errors.New("There is no fishing here")                  // the client's noFishing
	errNotAtWater  = errors.New("Stand at the water to fish")                // atWater
	errFishCooling = errors.New("The line is still settling, wait a moment") // shortcut: the client only disables the button; wording is ours
)

// atWater mirrors the client's atWater: some water tile in the 5x5 tiles around the feet.
func atWater(z *gamedata.Zone, x, y float64) bool {
	tx, ty := int(math.Floor(x/gamedata.TileSize)), int(math.Floor(y/gamedata.TileSize))
	for dy := -waterReach; dy <= waterReach; dy++ {
		for dx := -waterReach; dx <= waterReach; dx++ {
			if z.TileAt(tx+dx, ty+dy) == waterTile {
				return true
			}
		}
	}
	return false
}

// fish is {t:"life", op:"fish"}: a cast at water in a field zone. The catch is the fishing material of the
// zone's tier (V2), gated by the fishing level (qu), costs energy (rx), may be hauled x2..x4 (oDe) and earns
// profession XP (j9); casts are 4 s apart (iDe).
// shortcut: the catch is always the zone-tier fish (the client defines no rarer catch); upgrade with fishing spots.
func (w *World) fish(p *Player) error {
	d := w.deps.Data
	def := p.zone.def
	if def.Kind != "field" { // the client's te[zone].kind is empty only for field zones
		return errNoFishing
	}
	if !atWater(def, p.x, p.y) {
		return errNotAtWater
	}
	level := 1
	if len(def.Level) > 0 {
		level = def.Level[0]
	}
	tier := profession.ZoneTier(level)
	mat := d.Life.Mat("fishing", tier)
	if mat == "" {
		return errNoFishing
	}
	lv := p.life.Prof["fishing"].Lv
	if need := profession.LevelFor(tier); lv < need {
		return gateText("fishing", need, tier, lv, d.Items.Def(mat).Name)
	}
	now := w.nowMs()
	if p.fishReadyAt > now {
		return errFishCooling
	}
	cost, left := profession.EnergyCost(tier), p.energyLeft(now)
	if left < cost {
		return fmt.Errorf("Not enough energy: this takes %d, you have %d (it fills again tomorrow)", cost, left)
	}
	qty := w.omenQty(profession.Haul(lv, w.deps.Rand.Float64()), "quiet_tide", "fish")
	trial := p.bag.Clone()
	added, lost := d.Items.Add(&trial, []item.Item{{Base: mat, Ilvl: 1, Aff: []item.Affix{}, Qty: qty}}, newUID)
	if lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	p.life.Energy.N, p.life.Energy.Day = left-cost, profession.Day(now)
	p.gainProf("fishing", profession.GatherXP(tier))
	p.fishReadyAt = now + fishCooldownMs
	w.send(p.conn, map[string]any{"t": "loot", "gold": 0, "items": added})
	w.sendInv(p)
	w.sendLife(p)
	w.track(p, "gather", 1)
	w.track(p, "energy", cost)
	w.advance(p, func(ob *quest.Objective) int {
		if ob.Kind == "collect" && ob.Item == mat {
			return qty
		}
		return 0
	})
	w.save(p.char.ID, p.progress())
	return nil
}

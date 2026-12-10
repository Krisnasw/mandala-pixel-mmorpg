package world

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

var (
	errNotGear    = errors.New("Not equipment") // the client's notEquip
	errMaxUp      = errors.New("That item is fully upgraded")
	errNoStones   = errors.New("Not enough upgrade stones")
	errNotScroll  = errors.New("That is not a Rune Scroll") // notScroll
	errNoScrolls  = errors.New("You have no Rune Scrolls to read")
	errDisOnly    = errors.New("Only equipment can be dismantled") // disOnly
	errDailyTaken = errors.New("Come back tomorrow")
	errPotMax     = errors.New("Your potions are fully upgraded") // potMax
)

// potionSteps is the client's x9: the material for each potion level, gear_tool then gear_tech.
var potionSteps = [10]struct {
	mat string
	qty int
}{{"gear_tool", 1}, {"gear_tool", 5}, {"gear_tool", 20}, {"gear_tool", 50}, {"gear_tool", 100},
	{"gear_tech", 5}, {"gear_tech", 10}, {"gear_tech", 20}, {"gear_tech", 40}, {"gear_tech", 50}}

// refreshGear recomputes what worn gear feeds into: look, stats and the HP cap.
func (w *World) refreshGear(p *Player) {
	p.syncWeaponLook(w.deps.Data.Items)
	p.recalcStats(w.deps.Data)
	p.hpDirty = true
	w.sendStats(p)
}

// upgrade tries to take a bag or worn item up one level (the client's Hz, bB): gold and stones are spent
// either way, a failure leaves the item as it was.
func (w *World) upgrade(p *Player, uid string) error {
	r := w.deps.Data.Items
	var it item.Item
	slot, bagIdx := "", slices.IndexFunc(p.bag.Inv, func(i item.Item) bool { return i.UID == uid })
	switch {
	case uid == "":
		return item.ErrNoItem
	case bagIdx >= 0:
		it = p.bag.Inv[bagIdx]
	default:
		for s, e := range p.bag.Eq {
			if e.UID == uid {
				slot, it = s, e
			}
		}
		if slot == "" {
			return item.ErrNoItem
		}
	}
	if d := r.Def(it.Base); d == nil || d.Kind != "equip" {
		return errNotGear
	}
	if it.Up >= item.MaxUpgrade {
		return errMaxUp
	}
	gold, stones := item.UpgradeCost(it.Up, it.Ilvl)
	if p.char.Gold < gold {
		return errNoGold
	}
	if p.bag.CountBase(item.StoneItem) < stones {
		return errNoStones
	}
	_ = p.bag.TakeBase(item.StoneItem, stones) // counted above; TakeBase may move indexes, so look again
	p.char.Gold -= gold
	ok := w.deps.Rand.Float64()*100 < w.upgradeChance(item.UpgradeChance[it.Up])
	w.track(p, "upgrade", 1)
	if ok {
		it.Up++
		if slot != "" {
			p.bag.Eq[slot] = it
		} else if i := slices.IndexFunc(p.bag.Inv, func(i item.Item) bool { return i.UID == uid }); i >= 0 {
			p.bag.Inv[i] = it
		}
		w.sys(p, "upgrade_ok", fmt.Sprintf("Upgrade succeeded: %s is now +%d.", r.Def(it.Base).Name, it.Up))
		if slot != "" {
			w.refreshGear(p)
		}
	} else {
		w.sys(p, "upgrade_fail", "The upgrade failed. The item is unharmed.")
	}
	w.save(p.char.ID, p.progress())
	return nil
}

// applyScroll gives the player a rune's unlock or experience from one scroll (the client's lLe and uLe).
func (w *World) applyScroll(p *Player, base string) (item.ScrollRead, int, bool) {
	rd, ok := item.ReadScroll(w.deps.Rand, base, func(el string) bool { return p.build.Runes.Lv[el] >= 1 })
	if !ok {
		return rd, 0, false
	}
	if rd.IsNew {
		p.build.Runes.Lv[rd.El] = 1
	}
	levels := 0
	if rd.Xp > 0 {
		levels = w.deps.Data.Abilities.GainRuneXp(&p.build, rd.El, rd.Xp)
	}
	return rd, levels, true
}

func elementOK(p *Player, base string) bool {
	el := item.ScrollElement(base)
	return p.char.Level >= item.HighScrollLevel || el != "dark" && el != "light"
}

// scroll reads one rune scroll.
func (w *World) scroll(p *Player, uid string) error {
	it, ok := p.bag.Peek(uid)
	switch {
	case !ok:
		return item.ErrNoItem
	case !item.IsScroll(it.Base):
		return errNotScroll
	case !elementOK(p, it.Base):
		return fmt.Errorf("Requires level %d", item.HighScrollLevel)
	}
	_, _ = p.bag.Take(uid, 1)
	rd, _, _ := w.applyScroll(p, it.Base)
	w.send(p.conn, map[string]any{"t": "rune", "el": rd.El, "isNew": rd.IsNew, "xp": rd.Xp})
	w.sendBuild(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// scrollAll reads every readable scroll in the bag; Dark and Light ones below their level stay (the client's
// runeall summary).
func (w *World) scrollAll(p *Player) error {
	type row struct {
		El     string `json:"el"`
		IsNew  bool   `json:"isNew"`
		Xp     int64  `json:"xp"`
		Lv     int    `json:"lv"`
		Levels int    `json:"levels"`
	}
	list, byEl, n, skipped := []*row{}, map[string]*row{}, 0, 0
	for _, it := range slices.Clone(p.bag.Inv) {
		if !item.IsScroll(it.Base) {
			continue
		}
		if !elementOK(p, it.Base) {
			skipped += it.Qty
			continue
		}
		_, _ = p.bag.Take(it.UID, it.Qty)
		for i := 0; i < it.Qty; i++ {
			rd, levels, _ := w.applyScroll(p, it.Base)
			g := byEl[rd.El]
			if g == nil {
				g = &row{El: rd.El}
				byEl[rd.El] = g
				list = append(list, g)
			}
			g.IsNew, g.Xp, g.Levels = g.IsNew || rd.IsNew, g.Xp+rd.Xp, g.Levels+levels
			g.Lv = p.build.Runes.Lv[rd.El]
			n++
		}
	}
	if n == 0 {
		return errNoScrolls
	}
	w.send(p.conn, map[string]any{"t": "runeall", "n": n, "skipped": skipped, "list": list})
	w.sendBuild(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// dismantle breaks bag equipment into Gear Scrap, all or nothing (the client's g_).
// shortcut: souls (Soul Essence) wait for the soul system.
func (w *World) dismantle(p *Player, uids []string) error {
	r := w.deps.Data.Items
	if len(uids) == 0 || len(uids) > r.BagSize {
		return item.ErrNoItem
	}
	trial, scrap := p.bag.Clone(), 0
	for i, uid := range uids {
		if slices.Contains(uids[:i], uid) {
			continue
		}
		it, ok := trial.Peek(uid)
		if !ok {
			return item.ErrNoItem
		}
		if d := r.Def(it.Base); d == nil || d.Kind != "equip" {
			return errDisOnly
		}
		_, _ = trial.Take(uid, it.Qty)
		scrap += item.Scrap(it)
	}
	if _, lost := r.Add(&trial, []item.Item{{Base: item.ScrapItem, Ilvl: 1, Aff: []item.Affix{}, Qty: scrap}}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	s := ""
	if len(uids) > 1 {
		s = "s"
	}
	w.sys(p, "", fmt.Sprintf("Dismantled %d item%s into %d Gear Scrap.", len(uids), s, scrap))
	w.save(p.char.ID, p.progress())
	return nil
}

// dailyStone gives the free daily upgrade stones, once per UTC day.
func (w *World) dailyStone(p *Player) error {
	d := day(w.nowMs())
	if p.life.RW.SD == d+1 { // stored +1 so a fresh character (0) has not taken it
		return errDailyTaken
	}
	if _, lost := w.deps.Data.Items.Add(&p.bag, []item.Item{{Base: item.StoneItem, Ilvl: 1, Aff: []item.Affix{}, Qty: item.DailyStones}}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.life.RW.SD = d + 1
	w.sys(p, "", fmt.Sprintf("Daily gift: %d Upgrade Stones.", item.DailyStones))
	w.sendLife(p)
	w.sendJournal(p) // journal.s.sd tells the client the stones are taken
	w.save(p.char.ID, p.progress())
	return nil
}

// potUp raises the potion level by one for the next material step; every level adds 1% healing of both
// health and mana (the client's x9, Wde).
func (w *World) potUp(p *Player) error {
	lv := p.life.RW.Pot
	if lv >= len(potionSteps) {
		return errPotMax
	}
	st := potionSteps[lv]
	if p.bag.TakeBase(st.mat, st.qty) != nil {
		return errNoMaterials
	}
	p.life.RW.Pot++
	w.sys(p, "", fmt.Sprintf("Your potions now also restore %d%% of health and mana.", p.life.RW.Pot))
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// potionBonus is the upgraded potion's extra restore: HP potions also give mana and mana potions also give HP.
func (w *World) potionBonus(p *Player, base string) {
	s := float64(p.life.RW.Pot) / 100
	if s == 0 {
		return
	}
	if base == "hp_potion" {
		if j := w.deps.Data.Jobs[p.char.Job]; j == nil || j.Resource != "rage" {
			p.res = min(p.stats.MaxRes, p.res+p.stats.MaxRes*s)
		}
		return
	}
	p.hp, p.hpDirty = min(p.stats.MaxHP, p.hp+p.stats.MaxHP*s), true
}

// giveItems puts drops in the bag and tells the client, like giveLoot without the roll.
func (w *World) giveItems(p *Player, items []item.Item) {
	if len(items) == 0 {
		return
	}
	added, lost := w.deps.Data.Items.Add(&p.bag, items, newUID)
	if added == nil {
		added = []item.Item{}
	}
	w.send(p.conn, map[string]any{"t": "loot", "gold": 0, "items": added})
	if lost > 0 {
		w.refuse(p, item.ErrBagFull)
	}
	w.sendInv(p)
}

// depthScroll is the Depths' element scroll drop on a kill (the client's bBe).
func (w *World) depthScroll(p *Player, elite bool, rate float64) []item.Item {
	if p.zone.def.Depth == nil {
		return nil
	}
	kind := "normal"
	if elite {
		kind = "elite"
	}
	if it, ok := item.RollDepthScroll(w.deps.Rand, kind, rate); ok {
		return []item.Item{it}
	}
	return nil
}

// bossScrolls is what a dungeon boss (kind = its difficulty) or a world boss ("world") adds: its scroll, and
// from level 90 a chance at a Dark or Light one. Dungeon bosses also give stones.
// shortcut: the client lists these drops but not their amounts; the scroll is one per kill, stones follow ece.
func (w *World) bossScrolls(p *Player, kind string, level int) {
	items := []item.Item{{Base: item.BossScroll[kind], Ilvl: 1, Aff: []item.Affix{}, Qty: 1}}
	if level >= item.HighScrollLevel && w.deps.Rand.Float64() < item.HighScrollChance {
		base := "scroll_dark"
		if w.deps.Rand.Float64() < 0.5 {
			base = "scroll_light"
		}
		items = append(items, item.Item{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: 1})
	}
	if kind != "world" {
		items = append(items, item.Item{Base: item.StoneItem, Ilvl: 1, Aff: []item.Affix{}, Qty: item.DungeonStones(level)})
	}
	w.giveItems(p, items)
}

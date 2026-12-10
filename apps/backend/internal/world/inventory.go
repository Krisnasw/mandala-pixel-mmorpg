package world

import (
	"encoding/json"
	"errors"
	"math"
	"slices"

	"github.com/google/uuid"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

const (
	healPotionPct = 0.20 // "Restores 20% maximum HP." (hp_potion description)
	manaPotionPct = 0.30 // "Restores 30% maximum mana (20 rage for Berserkers)." (mana_potion)
	maxBuyQty     = 100
)

var (
	errNoMerchant = errors.New("Find a merchant first")
	errNoGold     = errors.New("Not enough gold")
	errNotSold    = errors.New("The merchant does not sell that")
	errNotReady   = errors.New("Not ready")
	errNotUsable  = errors.New("You can't use that here yet")
	errDead       = errors.New("You are dead")
	errBound      = errors.New("Bound items cannot be sold")
)

// loadBag reads the stored inventory; a broken document starts the character with an empty bag rather
// than locking it out of the game.
func loadBag(ch Character) item.Bag {
	b := item.NewBag()
	if len(ch.Inventory) > 0 {
		_ = json.Unmarshal(ch.Inventory, &b.Inv)
	}
	if len(ch.Equipment) > 0 {
		_ = json.Unmarshal(ch.Equipment, &b.Eq)
	}
	if b.Inv == nil {
		b.Inv = []item.Item{}
	}
	if b.Eq == nil {
		b.Eq = map[string]item.Item{}
	}
	return b
}

func newUID() string { return uuid.NewString() }

func (w *World) sendStats(p *Player) {
	w.send(p.conn, map[string]any{"t": "stats", "level": p.char.Level, "stats": p.stats, "exp": p.char.Exp,
		"next": w.deps.Data.ExpToNext(p.char.Level)})
}

// sendInv sends the whole bag, equipment, gold and potion cooldowns (remaining ms), plus the appearance,
// which follows the equipped weapon.
func (w *World) sendInv(p *Player) {
	now := w.nowMs()
	w.send(p.conn, map[string]any{"t": "inv", "inv": p.bag.Inv, "eq": p.bag.Eq, "gold": p.char.Gold,
		"ap": p.ap, "gear": p.gearView(), "pcd": max(0, p.potionReadyAt-now), "mcd": max(0, p.manaReadyAt-now)})
}

func (w *World) refuse(p *Player, err error) {
	w.send(p.conn, map[string]any{"t": "no", "why": err.Error()})
}

// giveLoot rolls the kill's drop into the killer's bag and tells the client what it got.
func (w *World) giveLoot(p *Player, level int, elite bool, rate, gold float64) {
	r := w.deps.Data.Items
	job := w.deps.Data.Jobs[p.char.Job]
	rate *= 1 + w.blessBonus(p, "drop") + w.terrBonus(p, true)
	drop := r.Loot(w.deps.Rand, level, elite, p.char.Job, job != nil && job.Resource == "rage", rate, gold)
	drop.Items = append(drop.Items, w.depthScroll(p, elite, rate)...)
	if drop.Gold == 0 && len(drop.Items) == 0 {
		return
	}
	drop.Gold = int64(float64(drop.Gold) * (w.guildMul(p, "treasury") + w.blessBonus(p, "gold")) * w.omenMul("golden_dawn", "dayGold"))
	p.char.Gold += drop.Gold
	added, lost := r.Add(&p.bag, drop.Items, newUID)
	if added == nil {
		added = []item.Item{}
	}
	w.send(p.conn, map[string]any{"t": "loot", "gold": drop.Gold, "items": added})
	w.announceFinds(p, added)
	if lost > 0 {
		w.refuse(p, item.ErrBagFull)
	}
	w.sendInv(p)
}

// inventoryOp applies one "inv" message. Every refusal goes back as a "no" with a reason; every change
// resends the bag. Operations of later milestones (upgrade, dismantle, sigils...) are refused.
func (w *World) inventoryOp(p *Player, in Input) {
	r := w.deps.Data.Items
	var err error
	statsChanged := false
	switch in.Op {
	case "equip":
		if err = r.Equip(&p.bag, in.UID, p.char.Job, p.char.Level, w.deps.Data.JobName); err == nil {
			statsChanged = true
			if w.noteLooks(p) {
				w.sendLife(p)
			}
		}
	case "unequip":
		if err = r.Unequip(&p.bag, in.Slot); err == nil {
			statsChanged = true
		}
	case "soul", "unsoul", "soulup", "soulmerge":
		err = w.soulOp(p, in)
	case "use":
		err = w.usePotion(p, in.UID)
	case "tinker":
		err = w.tinker(p, in.Make, in.N)
	case "sell":
		err = w.sell(p, []string{in.UID}, in.Qty)
	case "sellall":
		err = w.sell(p, in.UIDs, 0)
	case "buy":
		err = w.buy(p, in.Base, in.Qty)
	case "buyrune":
		err = w.buyRune(p, deref(in.El))
	case "arm":
		statsChanged, err = w.arm(p, in.Slot)
	case "sigil":
		err = w.sigilEquip(p, in.UID)
		statsChanged = err == nil
	case "unsigil":
		err = w.sigilRemove(p, in.Slot2)
		statsChanged = err == nil
	case "craftsigil":
		err = w.craftSigil(p, in.Sym, in.Shape, in.Tier)
	case "sort":
		r.Sort(&p.bag, in.By)
	case "upgrade":
		err = w.upgrade(p, in.UID)
	case "scroll":
		err = w.scroll(p, in.UID)
	case "scrollall":
		err = w.scrollAll(p)
	case "dismantle":
		err = w.dismantle(p, in.UIDs)
	case "dailystone":
		err = w.dailyStone(p)
	case "potup":
		err = w.potUp(p)
	case "destroy":
		if it, ok := p.bag.Peek(in.UID); ok {
			_, err = p.bag.Take(in.UID, it.Qty)
		} else {
			err = item.ErrNoItem
		}
	default:
		err = errNotUsable
	}
	if err != nil {
		w.refuse(p, err)
		return
	}
	if statsChanged {
		p.syncWeaponLook(r)
		p.syncArmorLook(r)
		p.recalcStats(w.deps.Data)
		p.hpDirty = true
		w.sendStats(p)
	}
	w.sendInv(p)
}

// syncWeaponLook keeps the appearance's weapon index on the equipped weapon, so others see it too.
func (p *Player) syncWeaponLook(r *item.Rules) {
	if p.ap == nil {
		p.ap = map[string]any{}
	}
	if eq, ok := p.bag.Eq["weapon"]; ok {
		if d := r.Def(eq.Base); d != nil && d.WSlot != nil {
			p.ap["weapon"] = float64(*d.WSlot)
		}
	}
	if b, err := json.Marshal(p.ap); err == nil {
		p.char.Appearance = b
	}
}

// syncArmorLook makes the armour and helmet appearance follow the equipped gear: wearing a piece shows its
// look, an empty slot keeps the look you chose (at creation or in the wardrobe), so your pick still means
// something when unarmoured. A transmog still wins the slot; there we only refresh the look it restores to.
func (p *Player) syncArmorLook(r *item.Rules) {
	if p.ap == nil {
		p.ap = map[string]any{}
	}
	for _, slot := range lookSlots {
		eq, ok := p.bag.Eq[slot]
		if !ok {
			continue // nothing worn: keep the chosen look, do not force bare
		}
		armor, color := 0, 0 // a look-less piece (e.g. the cloth robe) shows index 0
		if d := r.Def(eq.Base); d != nil {
			armor, color = d.Look[slot], d.Look["color"]
		}
		if p.life.Tmog[slot] != "" {
			p.life.TmogOrig[slot] = [2]int{armor, color}
		} else {
			p.ap[slot], p.ap[slot+"Color"] = float64(armor), float64(color)
		}
	}
	if b, err := json.Marshal(p.ap); err == nil {
		p.char.Appearance = b
	}
}

// usePotion drinks a potion or, for a dish, eats it ("use" is the client's one verb for both).
func (w *World) usePotion(p *Player, uid string) error {
	if !p.alive() {
		return errDead
	}
	it, ok := p.bag.Peek(uid)
	if !ok {
		return item.ErrNoItem
	}
	if _, _, dish := w.deps.Data.Life.Dish(it.Base); dish {
		return w.eat(p, uid)
	}
	if d := w.deps.Data.Items.Def(it.Base); d != nil && (d.Kind == "pet" || d.Kind == "mount") {
		return w.useCompanion(p, it, d)
	}
	if it.Base == blessScroll {
		return w.readBlessScroll(p, uid)
	}
	if it.Base == w.deps.Data.Guild.Banner.Item {
		return w.raiseBanner(p, uid)
	}
	now := w.nowMs()
	cd := w.deps.Data.Items.PotionCdMs
	if w.driftMod(p, "nopot") && (it.Base == "hp_potion" || it.Base == "mana_potion") {
		return errNoPotions
	}
	switch it.Base {
	case "hp_potion":
		if now < p.potionReadyAt {
			return errNotReady
		}
		p.hp = math.Min(p.stats.MaxHP, p.hp+p.stats.MaxHP*healPotionPct*w.healMul(p))
		p.potionReadyAt, p.hpDirty = now+cd, true
	case "mana_potion":
		if now < p.manaReadyAt {
			return errNotReady
		}
		gain := p.stats.MaxRes * manaPotionPct
		if j := w.deps.Data.Jobs[p.char.Job]; j != nil && j.Resource == "rage" {
			gain = w.deps.Data.Items.RageFromPotion
		}
		p.res = math.Min(p.stats.MaxRes, p.res+gain)
		p.manaReadyAt = now + cd
	default:
		return errNotUsable
	}
	w.potionBonus(p, it.Base)
	_, err := p.bag.Take(uid, 1)
	return err
}

// nearMerchant mirrors the client's shop check (z9 with Dz): a merchant of this zone within range.
func (w *World) nearMerchant(p *Player) bool {
	r := w.deps.Data.Items
	for _, m := range r.Merchants[p.zone.def.ID] {
		if math.Hypot(m.X-p.x, m.Y-p.y) <= r.MerchantRange {
			return true
		}
	}
	return false
}

// sell sells qty of one stack, or (qty 0) every listed stack whole. Bound items stay; all or nothing.
func (w *World) sell(p *Player, uids []string, qty int) error {
	if !w.nearMerchant(p) {
		return errNoMerchant
	}
	r := w.deps.Data.Items
	next := item.Bag{Inv: append([]item.Item(nil), p.bag.Inv...), Eq: p.bag.Eq}
	var gold int64
	for _, uid := range uids {
		it, ok := next.Peek(uid)
		if !ok {
			return item.ErrNoItem
		}
		if it.Bd != 0 {
			return errBound
		}
		n := qty
		if n == 0 {
			n = it.Qty
		}
		sold, err := next.Take(uid, n)
		if err != nil {
			return err
		}
		gold += r.SellPrice(sold) * int64(sold.Qty)
	}
	gold = int64(float64(gold) * w.omenMul("merchants_star", "sell")) // the client's iF
	p.bag.Inv, p.char.Gold = next.Inv, p.char.Gold+gold
	return nil
}

// buy sells the player potions at catalog price, near a merchant.
func (w *World) buy(p *Player, base string, qty int) error {
	if !w.nearMerchant(p) {
		return errNoMerchant
	}
	r := w.deps.Data.Items
	sold := false
	for _, b := range r.Potions {
		sold = sold || b == base
	}
	once := shopCompanions[base]
	if once != "" { // the first pet and mount: Eldoria's quartermaster, once each
		if p.zone.def.ID != "eldoria" {
			return errNotSold
		}
		if slices.Contains(p.life.J.S.B, once) {
			return errBoughtOnce
		}
		sold = true
	}
	if !sold && !w.goldDye(base) {
		return errNotSold
	}
	if qty < 1 || qty > maxBuyQty {
		return item.ErrBadAmount
	}
	cost := int64(r.Def(base).Price) * int64(qty)
	if p.char.Gold < cost {
		return errNoGold
	}
	trial := item.Bag{Inv: append([]item.Item(nil), p.bag.Inv...), Eq: p.bag.Eq}
	if _, lost := r.Add(&trial, []item.Item{{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: qty}}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag.Inv, p.char.Gold = trial.Inv, p.char.Gold-cost
	if once != "" {
		p.life.J.S.B, p.jrDirty = append(p.life.J.S.B, once), true
	}
	return nil
}

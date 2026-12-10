package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
)

// actState is the client's life.act (ade): activity points and the day counters. Only n and bless are
// used here; the rest is kept as stored for the activity feature.
type actState struct {
	N     int64 `json:"n"`
	Day   int64 `json:"day"`
	Today int64 `json:"today"`
	Login int64 `json:"login"`
	Bless int64 `json:"bless"` // when the Blessing of Eldoria ends (ms)
}

// cosState is the client's life.cos (Mz): dyes on the two colour channels, the boss outfit pieces owned
// and the one worn per slot.
type cosState struct {
	D1   string   `json:"d1"`
	D2   string   `json:"d2"`
	Own  []string `json:"own"`
	Head string   `json:"head"`
	Body string   `json:"body"`
	Back string   `json:"back"`
}

var (
	errNoAP       = errors.New("Not enough activity points")
	errNoDye      = errors.New("You have no such dye")
	errBadDye     = errors.New("Unknown dye")
	errSameDye    = errors.New("That colour is already on")
	errBadPiece   = errors.New("You do not have that piece")
	errNoAura     = errors.New("You do not own that aura")
	errAuraOwned  = errors.New("You already own that aura")
	errAuraSale   = errors.New("That aura is not for sale")
	errBlessFull  = errors.New("Your blessing is already at 24 hours, the most it can hold")
	errBlessOver  = errors.New("The blessing holds at most 24 hours: part of this purchase would be lost")
	errBadChannel = errors.New("Choose the primary or secondary colour")
	errRerollGear = errors.New("Only gear can be rerolled")

	// shortcut: the client states no drop chance for outfit pieces; 5% per boss kill, tune with play.
	cosDropChance = 0.05
)

// cleanCos drops anything the client's hle would: unknown dyes, pieces, a worn piece not owned or in the wrong slot.
func cleanCos(c cosState, r *profession.Cosmetics) cosState {
	out := cosState{Own: []string{}}
	dye := func(id string) string {
		if r.DyeIndex(id) > 0 {
			return id
		}
		return ""
	}
	out.D1, out.D2 = dye(c.D1), dye(c.D2)
	for _, id := range c.Own {
		if r.PieceIndex(id) > 0 && !slices.Contains(out.Own, id) {
			out.Own = append(out.Own, id)
		}
	}
	for slot, worn := range map[string]*string{"head": &c.Head, "body": &c.Body, "back": &c.Back} {
		if i := r.PieceIndex(*worn); i > 0 && slices.Contains(out.Own, *worn) && r.Pieces[i-1].Slot == slot {
			*cosSlot(&out, slot) = *worn
		}
	}
	return out
}

func cosSlot(c *cosState, slot string) *string {
	switch slot {
	case "head":
		return &c.Head
	case "body":
		return &c.Body
	case "back":
		return &c.Back
	}
	return nil
}

// loadCosmetics cleans the stored looks, like the client's life loader (tde, hle).
func (p *Player) loadCosmetics(r *profession.Cosmetics) {
	l := &p.life
	l.Act.N = max(0, min(l.Act.N, 1_000_000_000_000))
	l.Act.Bless = max(0, l.Act.Bless)
	l.Cos = cleanCos(l.Cos, r)
	own := []string{}
	for _, id := range l.Auras {
		if _, ok := r.Auras[id]; ok && !slices.Contains(own, id) {
			own = append(own, id)
		}
	}
	l.Auras = own
	if !slices.Contains(own, l.Aura) {
		l.Aura = ""
	}
}

// applyLook puts the dye colours and worn outfit into the appearance everyone sees (d1, d2, ch, cb, ck).
func (p *Player) applyLook(r *profession.Cosmetics) {
	if p.ap == nil {
		p.ap = map[string]any{}
	}
	set := func(k string, i int) {
		if i > 0 {
			p.ap[k] = float64(i)
		} else {
			delete(p.ap, k)
		}
	}
	c := p.life.Cos
	set("d1", r.DyeIndex(c.D1))
	set("d2", r.DyeIndex(c.D2))
	set("ch", r.PieceIndex(c.Head))
	set("cb", r.PieceIndex(c.Body))
	set("ck", r.PieceIndex(c.Back))
	if b, err := json.Marshal(p.ap); err == nil {
		p.char.Appearance = b
	}
}

// lookChanged tells the client and, by sending the player to the others again, everyone who sees them.
func (w *World) lookChanged(p *Player) {
	p.applyLook(&w.deps.Data.Life.Cosmetics)
	if p.zone != nil {
		for _, o := range p.zone.players {
			delete(o.seen, p.char.ID)
		}
	}
	w.sendInv(p)
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
}

// cosOp handles the looks ops of {t:"life"}: dye, undye, buydye, wear, aura, buyaura, bless, reroll.
func (w *World) cosOp(p *Player, in Input) error {
	r := &w.deps.Data.Life.Cosmetics
	switch in.Op {
	case "dye":
		return w.dye(p, r, in.ChN, in.Dye)
	case "undye":
		if in.ChN != 1 && in.ChN != 2 {
			return errBadChannel
		}
		*dyeSlot(&p.life.Cos, in.ChN) = ""
	case "buydye":
		return w.buyDye(p, r, in.Key)
	case "wear":
		i := r.PieceIndex(in.Key)
		if in.Key != "" && (i == 0 || r.Pieces[i-1].Slot != in.Slot || !slices.Contains(p.life.Cos.Own, in.Key)) {
			return errBadPiece
		}
		s := cosSlot(&p.life.Cos, in.Slot)
		if s == nil {
			return errBadPiece
		}
		*s = in.Key
	case "aura":
		if in.Key != "" && !slices.Contains(p.life.Auras, in.Key) {
			return errNoAura
		}
		p.life.Aura = in.Key
	case "buyaura":
		return w.buyAura(p, r, in.Key)
	case "bless":
		return w.bless(p, r, in.OK)
	case "reroll":
		return w.reroll(p, in.UID, in.Locks)
	}
	w.lookChanged(p)
	return nil
}

func dyeSlot(c *cosState, ch int) *string {
	if ch == 1 {
		return &c.D1
	}
	return &c.D2
}

// dye uses one dye from the bag on a colour channel (the client's cosmetics panel).
func (w *World) dye(p *Player, r *profession.Cosmetics, ch int, id string) error {
	if ch != 1 && ch != 2 {
		return errBadChannel
	}
	if r.DyeIndex(id) == 0 {
		return errBadDye
	}
	s := dyeSlot(&p.life.Cos, ch)
	if *s == id {
		return errSameDye
	}
	if p.bag.TakeBase(id, 1) != nil {
		return errNoDye
	}
	*s = id
	w.lookChanged(p)
	return nil
}

// buyDye sells a rare dye for activity points at a merchant; gold dyes go through the shop's "buy".
func (w *World) buyDye(p *Player, r *profession.Cosmetics, id string) error {
	i := r.DyeIndex(id)
	if i == 0 || r.Dyes[i-1].AP == 0 {
		return errBadDye
	}
	if !w.nearMerchant(p) {
		return errNoMerchant
	}
	if p.life.Act.N < r.Dyes[i-1].AP {
		return errNoAP
	}
	trial := p.bag.Clone()
	if _, lost := w.deps.Data.Items.Add(&trial, []item.Item{{Base: id, Ilvl: 1, Aff: []item.Affix{}, Qty: 1}}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	p.life.Act.N -= r.Dyes[i-1].AP
	w.sendInv(p)
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// goldDye is a dye merchants sell for its gold price (through the shop's "buy").
func (w *World) goldDye(base string) bool {
	r := &w.deps.Data.Life.Cosmetics
	i := r.DyeIndex(base)
	return i > 0 && r.Dyes[i-1].Gold > 0
}

func (w *World) buyAura(p *Player, r *profession.Cosmetics, id string) error {
	a, ok := r.Auras[id]
	switch {
	case !ok || a.Price == 0:
		return errAuraSale
	case slices.Contains(p.life.Auras, id):
		return errAuraOwned
	case p.char.Gold < a.Price:
		return errNoGold
	}
	p.char.Gold -= a.Price
	p.life.Auras = append(p.life.Auras, id)
	w.sendInv(p) // carries the gold
	w.lookChanged(p)
	return nil
}

// bless buys three more hours of the Blessing of Eldoria (the client's w8e panel): the time holds at most
// 24 hours, and a purchase that would overflow needs the player's say-so.
func (w *World) bless(p *Player, r *profession.Cosmetics, ok bool) error {
	b := r.Bless
	left := max(0, p.life.Act.Bless-w.nowMs())
	after, lost, full := b.Extend(left)
	switch {
	case full:
		return errBlessFull
	case p.life.Act.N < b.Cost:
		return errNoAP
	case lost > 0 && !ok:
		return errBlessOver
	}
	p.life.Act.N -= b.Cost
	p.life.Act.Bless = w.nowMs() + after
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// blessed is whether the Blessing of Eldoria runs now.
func (w *World) blessed(p *Player) bool { return p.life.Act.Bless > w.nowMs() }

// blessMul is 1 plus the blessing's bonus for one of exp, gold, drop while it runs.
func (w *World) blessBonus(p *Player, kind string) float64 {
	if !w.blessed(p) {
		return 0
	}
	b := w.deps.Data.Life.Cosmetics.Bless
	return map[string]float64{"exp": b.Exp, "gold": b.Gold, "drop": b.Drop}[kind]
}

// reroll rolls the unlocked sub-stats of a bag or worn item again for gold and activity points (the client's
// y8e panel, rde and sde): each reroll of an item costs a quarter more gold, each lock adds activity points.
func (w *World) reroll(p *Player, uid string, locks []int) error {
	items := w.deps.Data.Items
	slot, idx := "", slices.IndexFunc(p.bag.Inv, func(i item.Item) bool { return i.UID == uid })
	var it item.Item
	switch {
	case uid == "":
		return item.ErrNoItem
	case idx >= 0:
		it = p.bag.Inv[idx]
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
	if d := items.Def(it.Base); d == nil || d.Kind != "equip" {
		return errRerollGear
	}
	if why := profession.RerollLocks(it, locks); why != "" {
		return errors.New(why)
	}
	gold, ap := profession.RerollCost(it.Ilvl, it.RR, len(locks))
	switch {
	case p.char.Gold < gold:
		return fmt.Errorf("Requires %d gold", gold)
	case p.life.Act.N < ap:
		return fmt.Errorf("Requires %d activity points", ap)
	}
	it = profession.Reroll(items, it, locks, w.deps.Rand)
	p.char.Gold -= gold
	p.life.Act.N -= ap
	if slot != "" {
		p.bag.Eq[slot] = it
		p.recalcStats(w.deps.Data)
		p.hpDirty = true
		w.sendStats(p)
	} else {
		p.bag.Inv[idx] = it
	}
	w.sendInv(p)
	w.sendLife(p)
	w.track(p, "reroll", 1)
	w.save(p.char.ID, p.progress())
	return nil
}

// cosDrop gives a boss kill's outfit piece now and then: one of the boss's family the player lacks.
func (w *World) cosDrop(p *Player, boss string) {
	r := &w.deps.Data.Life.Cosmetics
	fam, ok := r.Boss[boss]
	if !ok || w.deps.Rand.Float64() >= cosDropChance {
		return
	}
	var lacking []string
	for _, pc := range r.Pieces {
		if pc.Family == fam && !slices.Contains(p.life.Cos.Own, pc.ID) {
			lacking = append(lacking, pc.ID)
		}
	}
	if len(lacking) == 0 {
		return
	}
	id := lacking[int(w.deps.Rand.Float64()*float64(len(lacking)))%len(lacking)]
	p.life.Cos.Own = append(p.life.Cos.Own, id)
	w.sys(p, "", "A rare outfit piece dropped: "+r.Pieces[r.PieceIndex(id)-1].Name)
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
}

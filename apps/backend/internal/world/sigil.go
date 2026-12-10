package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// Sigils: six shaped slots (the client's Sigils tab) holding sigil items from the bag, crafted from Proof
// of Mightiest ({t:"inv"} ops sigil, unsigil, craftsigil) or dropped by Armageddon dungeon bosses. Worn sigils
// are saved in the same character row as the bag, so a move is one write. They give set bonuses to the
// stats (the client's D$) and ranks to learned skills of the class (its ex, used by casts).
// shortcut: the class passives (the client's up(...) passive skills) are not computed by the backend at
// all yet, so a sigil on a passive skill changes nothing server-side; add them with passive skills.

const (
	proofMightiest = "proof_mightiest"
	soulSlots      = 5 // the client's di: gear.soul and gear.soulLv hold one entry per soul
)

var (
	errNotSigil  = errors.New("That is not a sigil")
	errSigilPick = errors.New("Choose a symbol and a shape")
	errSigilTier = errors.New("Choose a tier")
)

func loadSigils(ch Character) (s [6]*item.Item) {
	var raw []*item.Item
	if len(ch.Sigils) > 0 {
		_ = json.Unmarshal(ch.Sigils, &raw)
	}
	for i := 0; i < len(raw) && i < len(s); i++ {
		if raw[i] == nil {
			continue
		}
		if _, shape, ok := item.SigilOf(raw[i].Base); ok && shape == i { // the client's KOe: shape must match the slot
			s[i] = raw[i]
		}
	}
	return s
}

func (p *Player) sigilsJSON() []byte {
	b, _ := json.Marshal(p.sig)
	return b
}

// gearView is the client's hud.gear: the armament view with the worn sigils and souls.
func (p *Player) gearView() map[string]any {
	v := p.gear.view() // armaments and the shape the client reads unguarded
	v["sig"] = p.sig
	v["soul"], v["soulLv"] = p.soulView()
	return v
}

// applySigilSets adds the symbol set bonuses to freshly computed stats (the client's D$, after gear).
func (p *Player) applySigilSets() {
	rnd := math.Round // JS Math.round rounds halves up; stats here are positive
	s := &p.stats
	for _, set := range item.SigilSets(p.sig[:], p.char.Level) {
		if set.Tier == 0 {
			continue
		}
		b := item.SigilBonus(set.Sym, set.Tier, set.St)
		if v := b["dmg"]; v != 0 {
			s.Atk, s.Matk = rnd(s.Atk*(1+v/100)), rnd(s.Matk*(1+v/100))
		}
		if v := b["critDmg"]; v != 0 {
			s.CritDmg = rnd((s.CritDmg+v/100)*100) / 100
		}
		if v := b["maxHp"]; v != 0 {
			s.MaxHP = rnd(s.MaxHP * (1 + v/100))
		}
		if v := b["mdef"]; v != 0 {
			s.Mdef = rnd(s.Mdef * (1 + v/100))
		}
		if v := b["def"]; v != 0 {
			s.Def = rnd(s.Def * (1 + v/100))
		}
		if v := b["atkTime"]; v != 0 {
			s.AtkIntervalMs = rnd(s.AtkIntervalMs * (1 - v/100))
		}
		if v := b["crit"]; v != 0 {
			s.Crit = math.Min(75, rnd((s.Crit+v)*10)/10)
		}
		if v := b["lifesteal"]; v != 0 {
			s.Lifesteal = rnd((s.Lifesteal+v)*100) / 100
		}
	}
}

// sigilExtra is the ranks worn sigils add to learned skills of the player's class.
func (w *World) sigilExtra(p *Player) map[string]int {
	return item.SigilExtra(p.sig[:], p.char.Level, p.char.Job, p.build.Skills, w.deps.Data.Skills.JobOf)
}

// sigilEquip moves a sigil from the bag into the slot of its shape; the one there goes back to the bag.
func (w *World) sigilEquip(p *Player, uid string) error {
	if p.char.Level < item.SigilLevel {
		return fmt.Errorf("Requires level %d", item.SigilLevel)
	}
	it, ok := p.bag.Peek(uid)
	if !ok {
		return item.ErrNoItem
	}
	_, shape, ok := item.SigilOf(it.Base)
	if !ok {
		return errNotSigil
	}
	trial := p.bag.Clone()
	if _, err := trial.Take(uid, 1); err != nil {
		return err
	}
	if old := p.sig[shape]; old != nil {
		if _, lost := w.deps.Data.Items.Add(&trial, []item.Item{*old}, newUID); lost > 0 {
			return item.ErrBagFull
		}
	}
	p.bag, p.sig[shape] = trial, &it
	w.save(p.char.ID, p.progress())
	return nil
}

// sigilRemove returns the sigil in a slot to the bag.
func (w *World) sigilRemove(p *Player, slot int) error {
	if slot < 0 || slot >= len(p.sig) || p.sig[slot] == nil {
		return item.ErrNotWorn
	}
	trial := p.bag.Clone()
	if _, lost := w.deps.Data.Items.Add(&trial, []item.Item{*p.sig[slot]}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag, p.sig[slot] = trial, nil
	w.save(p.char.ID, p.progress())
	return nil
}

// craftSigil carves a sigil of the chosen symbol and shape from Proof of Mightiest (the sigilwright panel,
// which is also in Life > Professions: works anywhere); its skills are rolled like a drop's.
func (w *World) craftSigil(p *Player, sym, shape, tier int) error {
	switch {
	case sym < 0 || sym >= len(item.SigilSymbols) || shape < 0 || shape >= len(item.SigilShapes):
		return errSigilPick
	case tier < 1 || tier > len(item.SigilTiers):
		return errSigilTier
	case p.char.Level < item.SigilTiers[tier-1].Level:
		return fmt.Errorf("Requires level %d", item.SigilTiers[tier-1].Level)
	case p.bag.CountBase(proofMightiest) < item.SigilCosts[tier-1]:
		return fmt.Errorf("Requires %d Proof of Mightiest", item.SigilCosts[tier-1])
	}
	trial := p.bag.Clone()
	if err := trial.TakeBase(proofMightiest, item.SigilCosts[tier-1]); err != nil {
		return err
	}
	made := item.RollSigil(w.deps.Rand, w.deps.Data.Skills.SigilIDs(), tier, sym, shape)
	added, lost := w.deps.Data.Items.Add(&trial, []item.Item{made}, newUID)
	if lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	w.apGain(p, "craft", apPoints["craft"])
	w.send(p.conn, map[string]any{"t": "loot", "gold": 0, "items": added})
	w.save(p.char.ID, p.progress())
	return nil
}

// sigilDrop is an Armageddon boss's chance of a sigil for one player: SIGIL_DROP, tier by the boss's level.
func (w *World) sigilDrop(p *Player, bossLevel int) {
	tier := item.SigilTierFor(bossLevel)
	if tier == 0 || w.deps.Rand.Float64() >= item.SigilDrop {
		return
	}
	made := item.RollSigil(w.deps.Rand, w.deps.Data.Skills.SigilIDs(), tier, -1, -1)
	added, lost := w.deps.Data.Items.Add(&p.bag, []item.Item{made}, newUID)
	w.count(p, "sigil", 1)
	if added == nil {
		added = []item.Item{}
	}
	w.send(p.conn, map[string]any{"t": "loot", "gold": 0, "items": added})
	if lost > 0 {
		w.refuse(p, item.ErrBagFull)
	}
	w.sendInv(p)
}

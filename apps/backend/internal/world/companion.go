package world

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/companion"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// Companions (the client's {t:"comp", op}): pets and mounts come from whistles and reins used from the bag
// ({t:"inv", op:"use"}); summon, dismiss, mount, dismount, feed, rename, regrade and release act on them, and
// expeditions (expedition.go) send idle pets away. The state is the client's hud.comp, kept in
// game.characters.companions and saved in the same write as the bag, so a whistle is never both an item and a pet.
// A summoned pet adds its bonus to the stats (the client's SW) and a ridden mount multiplies movement; a pet
// also gets part of its owner's kill EXP. Others see both through the player's add entry.
// Their skills are cast by petskill.go. Reins drop from dungeon bosses (ground) and world bosses (fliers).
// shortcut: a pet's EXP bar only refreshes on a level-up or the next op.

var (
	errNoPet      = errors.New("No such pet")
	errNoMount    = errors.New("You don't have that mount")
	errPetAway    = errors.New("That pet is away")
	errPetsFull   = errors.New("You cannot keep more pets")
	errHaveMount  = errors.New("You already have that mount")
	errPetName    = errors.New("Pet names are 2 to 14 letters and spaces")
	errNoRide     = errors.New("You cannot ride here")
	errNoRideFite = errors.New("You cannot ride while fighting")
	errNoLand     = errors.New("You cannot land here")
	errFeedSelf   = errors.New("Pick another pet to feed")
	errFeedOut    = errors.New("The summoned pet cannot be eaten")
	errFeedMax    = errors.New("This pet is at its highest tier")
)

// shopCompanions is what Eldoria's quartermaster sells for gold, once each (SHOP_COMPANIONS and SHOP_ONCE): the
// item and the journal.s.b entry that records the purchase.
var shopCompanions = map[string]string{"pet_moss_sprout": "pet", "mount_plains_strider": "mount"}

var errBoughtOnce = errors.New("You have already bought that")

func (w *World) loadComp(p *Player, raw []byte) {
	var s companion.State
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &s) // a corrupt blob starts empty rather than blocking the join
	}
	w.deps.Data.Comp.Clean(&s, w.deps.Rand)
	p.comp = s
}

func (p *Player) compJSON() []byte {
	b, _ := json.Marshal(p.comp)
	return b
}

func (w *World) sendComp(p *Player) {
	w.send(p.conn, map[string]any{"t": "comp", "comp": p.comp.View()})
}

// applyComp adds the summoned pet's bonus and the mount's speed to the stats, after the souls and before the
// ascension path, where the client's pipeline puts them.
func (p *Player) applyComp(d *gamedata.Data) {
	d.Comp.Apply(&p.comp, func(stat string) *float64 { return statField(&p.stats, stat) }, &p.stats.MoveMul)
}

// look is the pet and mount other players draw (the client's companionLook): [kind, name, level, tier] and the mount id.
func (p *Player) look() map[string]any {
	out := map[string]any{}
	if pet := p.comp.Summoned(); pet != nil {
		out["pet"] = []any{pet.Kind, pet.Name, pet.Level, pet.Tier}
	}
	if p.comp.Riding != "" {
		out["mnt"] = p.comp.Riding
	}
	return out
}

// refreshLook makes the others in the zone read this player's add entry again, which carries the look.
func (w *World) refreshLook(p *Player) {
	for _, o := range p.zone.players {
		delete(o.seen, p.char.ID)
	}
}

// flying is whether the player rides a flying mount.
func (p *Player) flying(d *gamedata.Data) bool {
	m := d.Comp.Mounts[p.comp.Riding]
	return m != nil && m.Fly
}

type flier struct{ z *gamedata.Zone }

func (f flier) Blocked(x, y float64) bool { return f.z.BlockedFly(x, y) }

// moveBlocker is what the player's steps collide with: the zone's, or a flying mount's looser one (the client's n3).
func (w *World) moveBlocker(p *Player) movement.Blocker {
	if p.flying(w.deps.Data) {
		return flier{p.zone.def}
	}
	return p.zone.blocker()
}

// statsAgain applies a change that touches the stats and tells the client.
func (w *World) statsAgain(p *Player) {
	p.recalcStats(w.deps.Data)
	p.hpDirty = true
	w.sendStats(p)
}

// compDone ends an op that changed something: stats, the companion list, the look others see, and the save.
func (w *World) compDone(p *Player, stats, look bool) {
	if stats {
		w.statsAgain(p)
	}
	w.sendComp(p)
	if look {
		w.refreshLook(p)
	}
	w.save(p.char.ID, p.progress())
}

// barred is whether mounts are not allowed where the player stands (MOUNT_FORBIDDEN_KINDS, the arena and matches).
func (w *World) barred(p *Player, z *zone) bool {
	return p.arena || slices.Contains(w.deps.Data.Comp.NoMountKinds, z.def.Kind)
}

// afoot puts a rider back on foot (attacking or casting does that; being hit does not). Over ground a walker
// cannot stand on, the flier keeps riding.
func (w *World) afoot(p *Player) {
	if p.comp.Riding == "" || (p.flying(w.deps.Data) && p.zone.def.Blocked(p.x, p.y)) {
		return
	}
	p.comp.Riding = ""
	w.compDone(p, true, true)
}

// compEnters is called as a player is moved into a zone, before its welcome: a mount does not come along
// into the dungeon or the arena.
func (w *World) compEnters(p *Player, z *zone) {
	if p.comp.Riding != "" && w.barred(p, z) {
		p.comp.Riding = ""
		p.recalcStats(w.deps.Data)
		p.hpDirty = true
		w.refreshLook(p)
	}
}

// petExp is a kill's EXP for a player with a summoned pet: the pet's owner gets its EXP bonus (the client's
// petExpMul) and the pet takes PET_EXP_SHARE of it.
func (w *World) petExp(p *Player, exp int64) int64 {
	pet := p.comp.Summoned()
	if pet == nil {
		return exp
	}
	r := w.deps.Data.Comp
	exp = int64(float64(exp) * r.ExpMul(&p.comp))
	if up := r.GainExp(pet, int(math.Round(float64(exp)*r.ExpShare))); up > 0 {
		w.track(p, "pet", up) // the client's pet mission: a level-up counts
		w.statsAgain(p)
		w.sendComp(p)
		w.refreshLook(p)
	}
	return exp
}

func (w *World) compOp(p *Player, in Input) {
	var err error
	stats, look := false, false
	c := &p.comp
	r := w.deps.Data.Comp
	switch in.Op {
	case "summon":
		pet := c.ByUID(in.UID)
		switch {
		case pet == nil:
			err = errNoPet
		case c.AwayAt(pet.UID) >= 0:
			err = errPetAway
		default:
			c.Pet, stats, look = pet.UID, true, true
		}
	case "dismiss":
		c.Pet, stats, look = "", true, true
	case "mount":
		switch {
		case !slices.Contains(c.Mounts, in.Key):
			err = errNoMount
		case !p.alive() || w.barred(p, p.zone):
			err = errNoRide
		case p.attacking:
			err = errNoRideFite
		default:
			c.Riding, stats, look = in.Key, true, true
		}
	case "dismount":
		switch {
		case c.Riding == "":
		case p.flying(w.deps.Data) && p.zone.def.Blocked(p.x, p.y): // would be stuck in the water
			err = errNoLand
		default:
			c.Riding, stats, look = "", true, true
		}
	case "feed":
		err = w.feed(p, in.UID, in.Food)
		stats = err == nil
	case "rename":
		pet, name := c.ByUID(in.UID), strings.TrimSpace(in.Name)
		switch {
		case pet == nil:
			err = errNoPet
		case !r.ValidName(name):
			err = errPetName
		default:
			pet.Name, look = name, true
		}
	case "regrade":
		pet := c.ByUID(in.UID)
		switch {
		case pet == nil:
			err = errNoPet
		case c.AwayAt(pet.UID) >= 0:
			err = errPetAway
		case p.life.Act.N < int64(r.RegradeAP):
			err = errNoAP
		default:
			p.life.Act.N -= int64(r.RegradeAP)
			pet.Gr = r.RollGrade(w.deps.Rand)
			stats = c.Pet == pet.UID
			defer w.sendLife(p)
		}
	case "release":
		pet := c.ByUID(in.UID)
		switch {
		case pet == nil:
			err = errNoPet
		case c.AwayAt(pet.UID) >= 0:
			err = errPetAway
		default:
			stats, look = c.Pet == pet.UID, c.Pet == pet.UID
			if stats {
				c.Pet = ""
			}
			c.Pets = slices.DeleteFunc(c.Pets, func(o companion.Pet) bool { return o.UID == in.UID })
		}
	case "exsend":
		err = w.exSend(p, in)
	case "exrecall":
		err = w.exRecall(p, in.UID)
	case "exclaim":
		err = w.exClaim(p, in.UID)
	default:
		err = errNotUsable
	}
	if err != nil {
		w.refuse(p, err)
		return
	}
	w.compDone(p, stats, look)
	if in.Op == "exclaim" {
		w.sendInv(p) // the finds went to the bag
	}
}

// feed eats pet `food` into `uid`: it is gone, and the target takes tier exp, rising tiers (and gaining the
// extra stats of each) up to its cap.
func (w *World) feed(p *Player, uid, food string) error {
	c, r := &p.comp, w.deps.Data.Comp
	t, f := c.ByUID(uid), c.ByUID(food)
	switch {
	case t == nil || f == nil:
		return errNoPet
	case t == f:
		return errFeedSelf
	case c.Pet == f.UID:
		return errFeedOut
	case c.AwayAt(t.UID) >= 0 || c.AwayAt(f.UID) >= 0:
		return errPetAway
	case t.Tier >= r.Cap(t.Kind):
		return errFeedMax
	}
	t.Tier, t.Tx = r.AddTierExp(t.Tier, t.Tx, r.Fed(t, f), r.Cap(t.Kind))
	r.FillSlots(t, w.deps.Rand)
	c.Pets = slices.DeleteFunc(c.Pets, func(o companion.Pet) bool { return o.UID == food })
	w.track(p, "pet", 1) // feeding counts for the pet mission
	return nil
}

// useCompanion is "use" on a pet whistle or a mount's reins: the item turns into a companion.
func (w *World) useCompanion(p *Player, it item.Item, d *item.Def) error {
	c, r := &p.comp, w.deps.Data.Comp
	switch d.Kind {
	case "pet":
		if r.Pets[d.Ref] == nil {
			return errNotUsable
		}
		if len(c.Pets) >= r.MaxPets {
			return errPetsFull
		}
		c.Pets = append(c.Pets, r.New(newUID(), d.Ref, d.PTier, w.deps.Rand))
	default:
		if r.Mounts[d.Ref] == nil {
			return errNotUsable
		}
		if slices.Contains(c.Mounts, d.Ref) {
			return errHaveMount
		}
		c.Mounts = append(c.Mounts, d.Ref)
	}
	if _, err := p.bag.Take(it.UID, 1); err != nil {
		return err
	}
	w.sendComp(p)
	return nil
}

// reins is the item a mount drop rolled ("" for none): reins a player already owns still drop, as in the client.
// shortcut: the raid drops of the fliers and of the Divine pets are not given, the server has no raid.
func (w *World) reins(base string) []item.Item {
	if base == "" {
		return nil
	}
	return []item.Item{{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: 1}}
}

// wbPets is the pet whistle a world boss of level lv drops for one player, if any (rollWorldBossPet): the
// ones that drop everywhere, plus those whose level band is within WORLD_BOSS_PET_REACH of the boss.
func (w *World) wbPets(lv int) []item.Item {
	r, es := w.deps.Data.Comp, w.deps.Data.Items.Essences
	pool := slices.Clone(es.Always)
	for _, b := range es.Banded {
		if lv >= b.Band[0]-r.WbReach && lv <= b.Band[1]+r.WbReach {
			pool = append(pool, b.ID)
		}
	}
	base, rar := r.RollWorldBossPet(w.deps.Rand, lv, pool)
	if base == "" {
		return nil
	}
	return []item.Item{{Base: base, Rar: rar, Ilvl: 1, Aff: []item.Affix{}, Qty: 1}}
}

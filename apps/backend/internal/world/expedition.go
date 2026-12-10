package world

import (
	"errors"
	"maps"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/companion"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// Expeditions: a pet that is not summoned goes to a map whose waystone the player attuned for 4, 8 or 12 hours
// (real time, also offline) and comes back with that map's materials, sometimes a rarer one, and pet EXP.
// What it finds is rolled when it leaves and kept hidden until it is claimed.
// shortcut: the client shows the slots, hours, quality and story texts but not the amounts, so these are ours:
// about 1.5 materials an hour times the pet's quality, 6% x quality for a rare find, 10 pet EXP an hour x quality.

const (
	exPerHour    = 1.5  // materials an hour at quality 1
	exHourBonus  = 0.02 // each hour past the shortest trip adds this to the yield per hour
	exRareChance = 0.06 // chance of a rare find, times quality
	exPetExp     = 10   // pet EXP an hour at quality 1
	exLogKeep    = 10   // finished trips the client lists
)

var (
	errNoSlot     = errors.New("No free expedition slot")
	errExHours    = errors.New("Pick a trip length")
	errExMap      = errors.New("Attune that map's waystone first")
	errExSummoned = errors.New("Dismiss the pet first")
	errNoTrip     = errors.New("That pet is not on an expedition")
	errNotBack    = errors.New("It is not back yet")
)

// exSlots is how many pets a player of this level can send at once (V8e).
func (w *World) exSlots(level int) int {
	r := w.deps.Data.Comp
	if level >= r.ExSlot3 {
		return r.ExSlots + 1
	}
	return r.ExSlots
}

func (w *World) exSend(p *Player, in Input) error {
	c, d := &p.comp, w.deps.Data
	pet, z := c.ByUID(in.UID), d.Zones[in.Zone]
	switch {
	case pet == nil:
		return errNoPet
	case c.AwayAt(pet.UID) >= 0:
		return errPetAway
	case c.Pet == pet.UID:
		return errExSummoned
	case len(c.Ex) >= w.exSlots(p.char.Level):
		return errNoSlot
	case !slices.Contains(d.Comp.ExHours, in.H):
		return errExHours
	case z == nil || !slices.Contains(d.Travel.Gated, in.Zone) || !slices.Contains(p.disc, waypointID(in.Zone)):
		return errExMap
	}
	now := w.nowMs()
	c.Ex = append(c.Ex, companion.Away{UID: pet.UID, Zone: in.Zone, H: in.H, At: now, End: now + int64(in.H)*3_600_000,
		Find: w.exFind(pet, in.Zone, in.H)})
	return nil
}

// exFind rolls what the trip brings: materials of the map's tier (the client's V2) from a profession, and with
// a little luck one of the next tier.
func (w *World) exFind(pet *companion.Pet, zone string, h int) *companion.Find {
	d, rng := w.deps.Data, w.deps.Rand
	q := d.Comp.Quality(pet)
	tier := min(10, 1+max(0, d.Zones[zone].Level[0])/20)
	profs := slices.Sorted(maps.Keys(d.Life.Mats))
	mat := func(t int) string { return d.Life.Mats[profs[rng.Int64N(int64(len(profs)))]][t-1] }
	n := max(1, int(math.Round(float64(h)*exPerHour*q*(1+exHourBonus*float64(h-d.Comp.ExHours[0])))))
	f := &companion.Find{N: n, F: int(rng.Int64N(2)), Pexp: int(math.Round(float64(h) * exPetExp * q))}
	f.Item = mat(tier)
	f.Items = []companion.Item{{Base: f.Item, Qty: n}}
	switch spawns := d.Spawns[zone]; {
	case rng.Float64() < exRareChance*q:
		f.O, f.S = "rare", int(rng.Int64N(2))
		f.Item = mat(min(10, tier+1))
		f.Items = append(f.Items, companion.Item{Base: f.Item, Qty: 1})
	case len(spawns) > 0 && rng.Float64() < 0.5:
		f.O, f.S, f.Mob = "fight", int(rng.Int64N(3)), spawns[rng.Int64N(int64(len(spawns)))].Type
	default:
		f.O, f.S = "forage", int(rng.Int64N(3))
	}
	return f
}

func (w *World) exRecall(p *Player, uid string) error {
	i := p.comp.AwayAt(uid)
	if i < 0 {
		return errNoTrip
	}
	p.comp.Ex = slices.Delete(p.comp.Ex, i, i+1)
	return nil
}

// exClaim takes the finds of a trip that is over into the bag (all or nothing) and gives the pet its EXP.
func (w *World) exClaim(p *Player, uid string) error {
	c := &p.comp
	i := c.AwayAt(uid)
	if i < 0 {
		return errNoTrip
	}
	a, pet := c.Ex[i], c.ByUID(uid)
	if w.nowMs() < a.End {
		return errNotBack
	}
	f := a.Find
	if f == nil || pet == nil { // an old or damaged entry: let it go
		c.Ex = slices.Delete(c.Ex, i, i+1)
		return nil
	}
	got := make([]item.Item, len(f.Items))
	for k, it := range f.Items {
		got[k] = item.Item{Base: it.Base, Ilvl: 1, Aff: []item.Affix{}, Qty: it.Qty}
	}
	trial := item.Bag{Inv: slices.Clone(p.bag.Inv), Eq: p.bag.Eq}
	if _, lost := w.deps.Data.Items.Add(&trial, got, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag.Inv = trial.Inv
	up := w.deps.Data.Comp.GainExp(pet, f.Pexp)
	w.track(p, "expedition", 1)
	w.track(p, "pet", up)
	c.Ex = slices.Delete(c.Ex, i, i+1)
	c.Exl = slices.Insert(c.Exl, 0, companion.Log{At: w.nowMs(), Name: pet.Name, Zone: a.Zone, Find: *f, Up: up})
	if len(c.Exl) > exLogKeep {
		c.Exl = c.Exl[:exLogKeep]
	}
	return nil
}

package item

import (
	"errors"
	"maps"
	"slices"
	"sort"
	"strings"
)

// Player-facing refusals.
var (
	ErrBagFull   = errors.New("Your bag is full")
	ErrNoItem    = errors.New("Item not found")
	ErrNotWorn   = errors.New("Nothing equipped there")
	ErrBadAmount = errors.New("Invalid amount")
)

// Bag is a character's inventory and equipment.
type Bag struct {
	Inv []Item          `json:"inv"`
	Eq  map[string]Item `json:"eq"`
}

func NewBag() Bag { return Bag{Inv: []Item{}, Eq: map[string]Item{}} }

func (b *Bag) find(uid string) int {
	for i, it := range b.Inv {
		if it.UID == uid {
			return i
		}
	}
	return -1
}

// Add puts items in the bag: onto unfull stacks of the same base and binding first (the client's SBe),
// then into new slots while there is room. It returns what went in (with uids) and how many items did
// not fit.
func (r *Rules) Add(b *Bag, items []Item, newUID func() string) (added []Item, lost int) {
	for _, it := range items {
		d := r.byID[it.Base]
		if d == nil {
			continue
		}
		left := it.Qty
		for i := range b.Inv {
			s := &b.Inv[i]
			if left == 0 || s.Base != it.Base || (s.Bd != 0) != (it.Bd != 0) || s.Qty >= d.StackSize() {
				continue
			}
			n := min(left, d.StackSize()-s.Qty)
			s.Qty += n
			left -= n
		}
		for left > 0 && len(b.Inv) < r.BagSize {
			n := min(left, d.StackSize())
			put := it
			put.UID, put.Qty = newUID(), n
			b.Inv = append(b.Inv, put)
			left -= n
		}
		if moved := it.Qty - left; moved > 0 {
			got := it
			got.Qty = moved
			added = append(added, got)
		}
		lost += left
	}
	return added, lost
}

// Take removes qty of the stack uid and returns what was removed.
func (b *Bag) Take(uid string, qty int) (Item, error) {
	i := b.find(uid)
	if i < 0 {
		return Item{}, ErrNoItem
	}
	if qty < 1 || qty > b.Inv[i].Qty {
		return Item{}, ErrBadAmount
	}
	out := b.Inv[i]
	out.Qty = qty
	if b.Inv[i].Qty -= qty; b.Inv[i].Qty == 0 {
		b.Inv = append(b.Inv[:i], b.Inv[i+1:]...)
	}
	return out, nil
}

// Peek returns the stack uid without removing it.
func (b *Bag) Peek(uid string) (Item, bool) {
	if i := b.find(uid); i >= 0 {
		return b.Inv[i], true
	}
	return Item{}, false
}

// Equip wears the item uid (it becomes bound); whatever was in its slot goes back to the bag in its place.
func (r *Rules) Equip(b *Bag, uid, job string, level int, jobName func(string) string) error {
	i := b.find(uid)
	if i < 0 {
		return ErrNoItem
	}
	it := b.Inv[i]
	if why := r.CanEquip(it, job, level, jobName); why != "" {
		return errors.New(why)
	}
	slot := r.byID[it.Base].Slot
	old, had := b.Eq[slot]
	it.Bd = 1
	b.Eq[slot] = it
	if had {
		b.Inv[i] = old
	} else {
		b.Inv = append(b.Inv[:i], b.Inv[i+1:]...)
	}
	return nil
}

// Unequip moves the item in slot back to the bag.
func (r *Rules) Unequip(b *Bag, slot string) error {
	it, ok := b.Eq[slot]
	if !ok {
		return ErrNotWorn
	}
	if len(b.Inv) >= r.BagSize {
		return ErrBagFull
	}
	delete(b.Eq, slot)
	b.Inv = append(b.Inv, it)
	return nil
}

// Sort orders the bag by one of the client's modes: kind, rarity, level, value, name.
func (r *Rules) Sort(b *Bag, by string) {
	kindOrder := map[string]int{"equip": 0, "soul": 1, "potion": 2, "food": 3, "scroll": 4, "material": 5,
		"sigil": 6, "pet": 7, "mount": 8}
	name := func(it Item) string {
		if d := r.byID[it.Base]; d != nil {
			return d.Name
		}
		return it.Base
	}
	kind := func(it Item) int {
		if d := r.byID[it.Base]; d != nil {
			return kindOrder[d.Kind]
		}
		return len(kindOrder)
	}
	less := func(a, c Item) bool { // the tie-break shared by every mode
		if kind(a) != kind(c) {
			return kind(a) < kind(c)
		}
		if a.Rar != c.Rar {
			return a.Rar > c.Rar
		}
		if a.Ilvl != c.Ilvl {
			return a.Ilvl > c.Ilvl
		}
		return strings.Compare(name(a), name(c)) < 0
	}
	sort.SliceStable(b.Inv, func(i, j int) bool {
		a, c := b.Inv[i], b.Inv[j]
		switch by {
		case "rarity":
			if a.Rar != c.Rar {
				return a.Rar > c.Rar
			}
		case "level":
			if a.Ilvl != c.Ilvl {
				return a.Ilvl > c.Ilvl
			}
		case "value":
			if va, vc := r.SellPrice(a)*int64(a.Qty), r.SellPrice(c)*int64(c.Qty); va != vc {
				return va > vc
			}
		case "name":
			if na, nc := name(a), name(c); na != nc {
				return na < nc
			}
		}
		return less(a, c)
	})
}

// CountBase is how many of a base the bag holds across its stacks.
func (b *Bag) CountBase(base string) int {
	n := 0
	for _, it := range b.Inv {
		if it.Base == base {
			n += it.Qty
		}
	}
	return n
}

// TakeBase removes qty of a base across stacks; it takes nothing unless the bag holds enough.
func (b *Bag) TakeBase(base string, qty int) error {
	if qty < 1 || b.CountBase(base) < qty {
		return ErrBadAmount
	}
	for i := 0; i < len(b.Inv) && qty > 0; {
		it := &b.Inv[i]
		if it.Base != base {
			i++
			continue
		}
		n := min(qty, it.Qty)
		it.Qty -= n
		qty -= n
		if it.Qty == 0 {
			b.Inv = append(b.Inv[:i], b.Inv[i+1:]...)
			continue
		}
		i++
	}
	return nil
}

// Clone copies the bag so a multi-step change can be tried and dropped if any step fails.
func (b *Bag) Clone() Bag {
	return Bag{Inv: slices.Clone(b.Inv), Eq: maps.Clone(b.Eq)}
}

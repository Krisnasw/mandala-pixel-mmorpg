package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// Server Event (the client's Privilege, Level Empowerment, Activity Fiesta and Sigil tabs), activity points
// and the wardrobe. The event runs every week from Monday 00:00 UTC for every character: the track and the
// Fiesta reset each week, the level and sigil milestones are claimed once.
// shortcut: rewards that do not fit the bag are refused (the client says nothing of mail, and Server Event
// rewards cannot be mailed); upgrade to mail them if the client ever shows a mailed reward.

const (
	blessScroll = "bless_scroll" // M_
	apDayCap    = 1000           // K5: activity points a day
)

// apPoints is YU: the activity points of each source (gathering is per energy spent).
var apPoints = map[string]int{"daily": 40, "wboss": 80, "dungeon": 80, "login": 100, "gather": 1, "craft": 50}

var (
	errSeDay      = errors.New("Unknown day")
	errSeNotYet   = errors.New("That day has not come yet")
	errSeEarlier  = errors.New("Claim the earlier days first")
	errSeOneDay   = errors.New("One Privilege day a day: come back tomorrow")
	errSePremOff  = errors.New("Unlock Premium first")
	errSeRegFirst = errors.New("Claim the Regular reward of that day first")
	errSePremHave = errors.New("Premium is already unlocked this week")
	errSeMile     = errors.New("Unknown milestone")
	errSeNone     = errors.New("Nothing to claim yet")
	errSeTab      = errors.New("Unknown Server Event tab")
	errNoLook     = errors.New("You have not collected that look")
	errLookSlot   = errors.New("Unknown slot")
)

// seState is the client's life.se (L$). gs, gl and ls belong to a feature that is not served yet; they are
// kept as they are.
type seState struct {
	W  int64  `json:"w"`  // the week the rest belongs to
	R  int    `json:"r"`  // Privilege days claimed (bits), Regular row
	P  int    `json:"p"`  // the same, Premium row
	PM int    `json:"pm"` // Premium unlocked this week
	RD int64  `json:"rd"` // the day of the last Regular claim
	AE int64  `json:"ae"` // activity points earned this week
	AC int    `json:"ac"` // Fiesta claims this week
	LC int    `json:"lc"` // Level Empowerment milestones claimed (bits)
	SC int    `json:"sc"` // Sigil milestones claimed (bits)
	GS []int  `json:"gs"`
	GL []int  `json:"gl"`
	LS string `json:"ls"`
}

// seClean is the client's tce: anything out of range starts over.
func seClean(s seState) seState {
	in := func(v, hi int64) int64 {
		if v < 0 || v > hi {
			return 0
		}
		return v
	}
	s.W, s.RD, s.AE = in(s.W, 10_000_000), in(s.RD, 100_000_000), in(s.AE, 10_000_000)
	s.R, s.P, s.PM = int(in(int64(s.R), 127)), int(in(int64(s.P), 127)), int(in(int64(s.PM), 1))
	s.AC = int(in(int64(s.AC), item.SEFiestaWeekly))
	s.LC = int(in(int64(s.LC), 1<<len(item.SELevels)-1))
	s.SC = int(in(int64(s.SC), 1<<len(item.SESigilLevels)-1))
	if len(s.GS) != 3 {
		s.GS = []int{0, 0, 0}
	}
	if len(s.GL) != 3 {
		s.GL = []int{-1, -1, -1}
	}
	if len(s.LS) > 40 {
		s.LS = ""
	}
	return s
}

// seSync starts the week's track over when the week changed (the client's G$).
func (w *World) seSync(p *Player) *seState {
	s := &p.life.SE
	if wk := item.SEWeek(day(w.nowMs())); s.W != wk {
		s.W, s.R, s.P, s.PM, s.AE, s.AC = wk, 0, 0, 0, 0, 0
	}
	return s
}

// loadSE cleans the stored event state and the wardrobe like the client's life loader.
func (w *World) loadSE(p *Player) {
	l, r := &p.life, w.deps.Data.Items
	l.SE = seClean(l.SE)
	look := func(base, slot string) bool {
		d := r.Def(base)
		return d != nil && d.Kind == "equip" && d.Slot == slot && slices.Contains(lookSlots, slot)
	}
	l.Looks = slices.DeleteFunc(slices.Clone(l.Looks), func(b string) bool {
		d := r.Def(b)
		return d == nil || !look(b, d.Slot)
	})
	slices.Sort(l.Looks)
	l.Looks = slices.Compact(l.Looks)
	if l.Looks == nil {
		l.Looks = []string{}
	}
	tmog := map[string]string{}
	for slot, base := range l.Tmog {
		if slices.Contains(l.Looks, base) && look(base, slot) {
			tmog[slot] = base
		}
	}
	l.Tmog = tmog
	if l.TmogOrig == nil {
		l.TmogOrig = map[string][2]int{}
	}
	w.noteLooks(p)
}

// ---- activity points ----

// apGain earns activity points from a source, at most apDayCap a day (the cap is not given back by spending),
// and counts them for the week's Fiesta.
func (w *World) apGain(p *Player, src string, n int) {
	a, now := &p.life.Act, w.nowMs()
	if d := day(now); a.Day != d {
		a.Day, a.Today = d, 0
	}
	got := min(int64(n), apDayCap-a.Today)
	if got <= 0 {
		return
	}
	a.N += got
	a.Today += got
	s := w.seSync(p)
	s.AE = min(10_000_000, s.AE+got)
	w.send(p.conn, map[string]any{"t": "act", "n": got, "src": src})
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
}

// apTrack earns the points of what the journal just counted (daily quests, world boss rewards, crafting, gathering).
func (w *World) apTrack(p *Player, kind string, n int) {
	switch kind {
	case "dailyq":
		w.apGain(p, "daily", apPoints["daily"]*n)
	case "wboss":
		w.apGain(p, "wboss", apPoints["wboss"]*n)
	case "craft", "cook", "forge":
		w.apGain(p, "craft", apPoints["craft"]*n)
	case "energy": // spent by gathering and fishing
		w.apGain(p, "gather", apPoints["gather"]*n)
	}
}

// apLogin earns the first login of each UTC day.
func (w *World) apLogin(p *Player) {
	if d := day(w.nowMs()); p.life.Act.Login != d {
		p.life.Act.Login = d
		w.apGain(p, "login", apPoints["login"])
	}
}

// ---- the Server Event ops ----

func (w *World) seOp(p *Player, in Input) error {
	if in.Op == "look" {
		return w.lookOp(p, in)
	}
	w.seSync(p)
	var err error
	switch in.A {
	case "priv":
		err = w.sePrivilege(p, in.D, in.Prem)
	case "prem":
		err = w.sePremium(p)
	case "lvl":
		err = w.seMilestones(p, in.M, item.SELevels, &p.life.SE.LC, w.seGearFor)
	case "sigil":
		err = w.seMilestones(p, in.M, item.SESigilLevels, &p.life.SE.SC, w.seSigilFor)
	case "fiesta":
		err = w.seFiesta(p)
	default:
		err = errSeTab
	}
	if err == nil {
		w.sendLife(p)
		w.save(p.char.ID, p.progress())
	}
	return err
}

// sePrivilege claims one row of one day (the client's F$ and R$).
func (w *World) sePrivilege(p *Player, d int, prem bool) error {
	s, now := &p.life.SE, w.nowMs()
	if d < 1 || d > item.SEDays {
		return errSeDay
	}
	bit := 1 << (d - 1)
	switch {
	case prem && s.PM == 0:
		return errSePremOff
	case prem && s.P&bit != 0, !prem && s.R&bit != 0:
		return errClaimed
	case prem && s.R&bit == 0:
		return errSeRegFirst
	case !prem && d > item.SEDayOf(day(now)):
		return errSeNotYet
	case !prem && d != claimedRun(s.R)+1:
		return errSeEarlier
	case !prem && s.RD == day(now):
		return errSeOneDay
	}
	rw := w.deps.Data.Items.SEPrivilege(p.char.ID, s.W, d, p.char.Level, prem, p.char.Job, p.weapon(w.deps.Data.Items))
	if err := w.seGive(p, rw.Gold, rw.Items); err != nil {
		return err
	}
	if prem {
		s.P |= bit
	} else {
		s.R |= bit
		s.RD = day(now)
	}
	return nil
}

// claimedRun is how many days are claimed in a row from day 1 (the client's D9 minus one).
func claimedRun(mask int) int {
	n := 0
	for n < item.SEDays && mask&(1<<n) != 0 {
		n++
	}
	return n
}

func (w *World) sePremium(p *Player) error {
	s := &p.life.SE
	switch {
	case s.PM != 0:
		return errSePremHave
	case p.life.Act.N < item.SEPremiumCost:
		return fmt.Errorf("Requires %d activity points", item.SEPremiumCost)
	}
	p.life.Act.N -= item.SEPremiumCost
	s.PM = 1
	return nil
}

// seMilestones claims one milestone (m a level) or every ready one (m "all") of a level track.
func (w *World) seMilestones(p *Player, m json.RawMessage, levels []int, claimed *int, reward func(*Player, int) []item.Item) error {
	var pick []int // indexes into levels
	if string(m) == `"all"` {
		for i, l := range levels {
			if p.char.Level >= l && *claimed&(1<<i) == 0 {
				pick = append(pick, i)
			}
		}
	} else {
		lv, err := strconv.Atoi(string(m))
		i := slices.Index(levels, lv)
		switch {
		case err != nil || i < 0:
			return errSeMile
		case *claimed&(1<<i) != 0:
			return errClaimed
		case p.char.Level < lv:
			return errSeNone
		}
		pick = []int{i}
	}
	if len(pick) == 0 {
		return errSeNone
	}
	var items []item.Item
	for _, i := range pick {
		items = append(items, reward(p, levels[i])...)
	}
	if err := w.seGive(p, 0, items); err != nil {
		return err
	}
	for _, i := range pick {
		*claimed |= 1 << i
	}
	return nil
}

// seGearFor is the Level Empowerment bundle of a milestone.
func (w *World) seGearFor(p *Player, level int) []item.Item {
	return w.deps.Data.Items.SEGear(w.deps.Rand, p.char.Job, level)
}

// seSigilFor is the sigil of a milestone: a random one of the milestone's tier, raising skills of the class
// (the ones the player learned, when there are any).
func (w *World) seSigilFor(p *Player, level int) []item.Item {
	sk := w.deps.Data.Skills
	var mine, learned []string
	for _, id := range sk.SigilIDs() {
		if sk.JobOf(id) == p.char.Job {
			mine = append(mine, id)
			if p.build.Skills[id] > 0 {
				learned = append(learned, id)
			}
		}
	}
	if len(learned) > 0 {
		mine = learned
	}
	it := item.RollSigil(w.deps.Rand, mine, max(1, item.SigilTierFor(level)), -1, -1)
	it.Bd = 1
	return []item.Item{it}
}

// seFiesta claims every Fiesta claim the week's earned points allow.
func (w *World) seFiesta(p *Player) error {
	s := &p.life.SE
	earned := min(item.SEFiestaWeekly, int(s.AE/item.SEFiestaPer))
	switch {
	case s.AC >= item.SEFiestaWeekly:
		return fmt.Errorf("At most %d Fiesta claims a week: come back next week", item.SEFiestaWeekly)
	case earned <= s.AC:
		return fmt.Errorf("Earn %d more activity points this week", int64(item.SEFiestaPer*(earned+1))-s.AE)
	}
	n := earned - s.AC
	scrolls := item.Item{Base: blessScroll, Ilvl: 1, Aff: []item.Affix{}, Qty: n * item.SEFiestaScroll, Bd: 1}
	if err := w.seGive(p, 0, []item.Item{scrolls}); err != nil {
		return err
	}
	s.AC = earned
	return nil
}

// seGive puts gold and items in the bag, all or nothing.
func (w *World) seGive(p *Player, gold int64, items []item.Item) error {
	trial := p.bag.Clone()
	added, lost := w.deps.Data.Items.Add(&trial, items, newUID)
	if lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	p.char.Gold += gold
	if added == nil {
		added = []item.Item{}
	}
	w.send(p.conn, map[string]any{"t": "loot", "gold": gold, "items": added})
	w.sendInv(p)
	return nil
}

// readBlessScroll adds the blessing's time like buying it, but is kept when part of it would be lost.
func (w *World) readBlessScroll(p *Player, uid string) error {
	b, now := w.deps.Data.Life.Cosmetics.Bless, w.nowMs()
	left := max(0, p.life.Act.Bless-now)
	after, lost, full := b.Extend(left)
	if lost > 0 || full {
		return fmt.Errorf("Your Blessing of Eldoria has %d minutes left: read the scroll once it is below %d hours, so none of it is lost",
			(left+59_999)/60_000, (b.Cap-b.Ms)/3_600_000)
	}
	if _, err := p.bag.Take(uid, 1); err != nil {
		return err
	}
	p.life.Act.Bless = now + after
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// ---- the wardrobe ----

var lookSlots = []string{"armor", "helmet"}

// noteLooks adds the armour and helmet worn now to the wardrobe.
func (w *World) noteLooks(p *Player) (added bool) {
	for _, slot := range lookSlots {
		if e, ok := p.bag.Eq[slot]; ok && !slices.Contains(p.life.Looks, e.Base) {
			p.life.Looks = append(p.life.Looks, e.Base)
			added = true
		}
	}
	return added
}

// lookOp wears a collected look over the real gear of a slot, or the real gear again (base "").
func (w *World) lookOp(p *Player, in Input) error {
	l := &p.life
	if !slices.Contains(lookSlots, in.Slot) {
		return errLookSlot
	}
	if in.Base != "" {
		if d := w.deps.Data.Items.Def(in.Base); !slices.Contains(l.Looks, in.Base) || d == nil || d.Slot != in.Slot {
			return errNoLook
		}
		l.Tmog[in.Slot] = in.Base
	} else {
		delete(l.Tmog, in.Slot)
	}
	p.applyTmog(w.deps.Data.Items)
	w.lookChanged(p)
	return nil
}

// applyTmog puts the wardrobe looks into the appearance others see (the item's own look; shortcut: a piece
// with no look of its own, like the cloth robe, shows index 0), and restores the real look when cleared.
func (p *Player) applyTmog(r *item.Rules) {
	if p.ap == nil {
		p.ap = map[string]any{}
	}
	num := func(v any) int { f, _ := v.(float64); return int(f) }
	for _, slot := range lookSlots {
		if base := p.life.Tmog[slot]; base != "" {
			if _, hidden := p.life.TmogOrig[slot]; !hidden {
				p.life.TmogOrig[slot] = [2]int{num(p.ap[slot]), num(p.ap[slot+"Color"])}
			}
			look := r.Def(base).Look
			p.ap[slot], p.ap[slot+"Color"] = float64(look[slot]), float64(look["color"])
		} else if o, hidden := p.life.TmogOrig[slot]; hidden {
			p.ap[slot], p.ap[slot+"Color"] = float64(o[0]), float64(o[1])
			delete(p.life.TmogOrig, slot)
		}
	}
	if b, err := json.Marshal(p.ap); err == nil {
		p.char.Appearance = b
	}
}

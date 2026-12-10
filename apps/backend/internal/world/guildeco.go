package world

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/guildbank"
)

// The guild economy: the bank (deposit only), five buildings, tiers and levels, and each member's Guild
// Points (check-in, donation, the weekly shop). Rules and tables are the client's (game.json "guild").
// Gold that leaves a character for the guild is saved with the bank in one transaction (guildbank).
// Weekly goals and daily missions are in journal_guild.go.
// shortcut: no territory income (siege.go gives sieges, but not the market tax share), so Guild Points come from
// check-ins, donations, missions and sieges and guild EXP from kills (flat per kind) and goals.

const (
	guildLogMax  = guildbank.LogKeep
	guildExpSave = 100 // unsaved guild EXP that triggers a write; a crash loses less than this
)

var (
	errBadGold      = errors.New("Invalid amount of gold")
	errCheckedIn    = errors.New("You have already checked in today")
	errDonated      = errors.New("You have already donated today")
	errTierLeader   = errors.New("Only the guild leader can raise the guild tier")
	errShopUnknown  = errors.New("Unknown guild shop item")
	errShopQty      = errors.New("Invalid amount")
	errShopLimit    = errors.New("Weekly limit reached: the shop restocks on Monday (UTC)")
	errShopPoints   = errors.New("Not enough Guild Points")
	errBannerRaised = errors.New("A Guild Banner is already raised")
)

type guildLogLine struct {
	text string
	at   time.Time
}

// gpState is a character's Guild Points in the client's shape (life.gp, AB/OT).
type gpState struct {
	GP  int   `json:"gp"`
	Tot int   `json:"tot"`
	Wk  int64 `json:"wk"` // the week the w counters and b purchases belong to
	W   struct {
		GP int `json:"gp"`
		Ci int `json:"ci"`
		Mi int `json:"mi"`
		Dn int `json:"dn"`
		Ev int `json:"ev"`
	} `json:"w"`
	Dn  int            `json:"dn"`
	Ev  int            `json:"ev"`
	Ci  int64          `json:"ci"` // day of the last check-in
	Dd  int64          `json:"dd"` // day of the last donation
	Ed  int64          `json:"ed"`
	Ek  float64        `json:"ek"`
	En  int            `json:"en"`
	Md  int64          `json:"md"` // day of the missions
	Mg  int64          `json:"mg"` // guild the missions were drawn for
	Mp  [5]int         `json:"mp"`
	Mt  int            `json:"mt"`
	B   map[string]int `json:"b"`   // shop line -> bought this week
	Ban int64          `json:"ban"` // until when the Guild Banner burns (ms)
}

func newGP() gpState { return gpState{Ci: -1, Dd: -1, Ed: -1, Md: -1, B: map[string]int{}} }

func (s *gpState) award(n int) { s.GP, s.Tot, s.W.GP = s.GP+n, s.Tot+n, s.W.GP+n }

// roll starts the week and the day over when they changed (the client's Xz).
func (s *gpState) roll(nowMs, guildID int64) {
	day := profession.Day(nowMs)
	if week := (day + 3) / 7; s.Wk != week { // CT
		s.Wk, s.W, s.B = week, struct {
			GP int `json:"gp"`
			Ci int `json:"ci"`
			Mi int `json:"mi"`
			Dn int `json:"dn"`
			Ev int `json:"ev"`
		}{}, map[string]int{}
	}
	if s.Md != day {
		s.Md, s.Mg, s.Mp, s.Mt = day, guildID, [5]int{}, 0
	} else if s.Mg != guildID {
		s.Mg, s.Mp = guildID, [5]int{}
	}
}

// fitGuild clamps a loaded or new guild to its tier (the client's fitGuildTier and cleanBuildings).
func (w *World) fitGuild(g *guild) {
	r := &w.deps.Data.Guild
	g.loadGoals()
	g.Tier = r.ClampTier(g.Tier)
	g.Level = min(max(g.Level, 1), r.LevelCap(g.Tier), r.MaxLevel)
	raw := map[string]int{}
	_ = json.Unmarshal(g.Buildings, &raw)
	g.buildings = map[string]int{}
	for _, b := range r.Buildings {
		g.buildings[b] = min(max(raw[b], 0), r.LevelCap(g.Tier), r.BuildingMax)
	}
}

func (w *World) guildCap(g *guild) int { return w.deps.Data.Guild.Capacity[g.Level] }

// guildNext is the EXP to the next level, 0 at the level cap of the tier.
func (w *World) guildNext(g *guild) int64 {
	if g.Level >= w.deps.Data.Guild.LevelCap(g.Tier) {
		return 0
	}
	return w.deps.Data.Guild.ExpToNext[g.Level]
}

// guildPoints is the building points left to spend (u0e).
func (w *World) guildPoints(g *guild) int {
	r := &w.deps.Data.Guild
	left := r.PointsPerLevel * g.Level
	for _, b := range r.Buildings {
		left -= g.buildings[b]
	}
	return max(0, left)
}

// econ is the guild's economy columns, as stored.
func (g *guild) econ() *entities.Guild {
	raw, _ := json.Marshal(g.buildings)
	goals, _ := json.Marshal(g.goals)
	return &entities.Guild{ID: g.ID, Tier: g.Tier, Level: g.Level, Exp: g.Exp, Buildings: raw, Goals: goals}
}

// addLog puts a line first in the guild's log and returns it for storing.
func (w *World) addLog(g *guild, text string) string {
	g.log = append([]guildLogLine{{text, w.deps.Now()}}, g.log...)
	if len(g.log) > guildLogMax {
		g.log = g.log[:guildLogMax]
	}
	return text
}

// commitGuild queues a guild economy change. With a character it rides that character's write queue (so it
// lands after their earlier saves); without, the guild's own queue, which keeps guild writes in order.
// Call it under the lock, right after the change is made in memory.
func (w *World) commitGuild(what string, c guildbank.Change) {
	if w.deps.GuildBank == nil {
		if c.Progress != nil {
			w.save(c.Progress.ID, c.Progress.Progress)
		}
		return
	}
	run := func(ctx context.Context) {
		if err := w.deps.GuildBank.Commit(ctx, c); err != nil {
			w.deps.Log.Printf("world: guild %s: %v", what, err)
		}
	}
	if c.Progress != nil {
		w.persistChar(c.Progress.ID, func(ctx context.Context) func() { run(ctx); return nil })
		return
	}
	w.enqueue(what, func(ctx context.Context) error { run(ctx); return nil })
}

func (w *World) progressSide(p *Player) *guildbank.Side {
	return &guildbank.Side{ID: p.char.ID, Progress: p.progress()}
}

// gpDone tells the player what a Guild Points change did and saves it.
func (w *World) gpDone(p *Player, text string) {
	w.sendLife(p)
	w.sys(p, "", text)
}

// guildDeposit puts gold in the bank for good: nobody can take it out (the client's guild.bankRules).
func (w *World) guildDeposit(p *Player, g *guild, me *guildMember, gold int64) error {
	switch {
	case gold < 1:
		return errBadGold
	case gold > p.char.Gold:
		return errNoGold
	}
	p.char.Gold -= gold
	g.Bank += gold
	w.sendInv(p)
	w.commitGuild("deposit", guildbank.Change{Progress: w.progressSide(p), GuildID: g.ID, Bank: gold,
		Log: w.addLog(g, fmt.Sprintf("%s deposited %d gold.", me.name, gold))})
	w.sendGuild(g)
	return nil
}

// buildWhy is why a building can't be raised now, "" when it can (Xq).
func (w *World) buildWhy(g *guild, b string) string {
	r := &w.deps.Data.Guild
	lv, ok := g.buildings[b]
	switch {
	case !ok:
		return "Unknown building"
	case lv >= r.BuildingMax:
		return "That building is at its highest level"
	case lv >= r.LevelCap(g.Tier):
		return fmt.Sprintf("That building is at the highest level of tier %d: raise the guild's tier first", g.Tier)
	case w.guildPoints(g) < 1:
		return "The guild has no points to spend: it earns five with each guild level"
	case g.Bank < r.BuildCost[g.Tier]:
		return fmt.Sprintf("The guild bank needs %d gold for this upgrade", r.BuildCost[g.Tier])
	}
	return ""
}

// guildBuild raises a building one level for the bank's gold and one building point.
func (w *World) guildBuild(p *Player, g *guild, me *guildMember, b string) error {
	if why := w.buildWhy(g, b); why != "" {
		return errors.New(why)
	}
	r := &w.deps.Data.Guild
	cost := r.BuildCost[g.Tier]
	g.Bank -= cost
	g.buildings[b]++
	info := r.BuildingInfo[b]
	w.commitGuild("build", guildbank.Change{GuildID: g.ID, Bank: -cost, Eco: g.econ(),
		Log: w.addLog(g, fmt.Sprintf("%s raised the %s to level %d for %d gold from the guild bank.", me.name, info.Name, g.buildings[b], cost))})
	w.guildStats(g)
	w.sendGuild(g)
	text := fmt.Sprintf("%s raised the %s to level %d: +%g%% %s for every member.", me.name, info.Name, g.buildings[b],
		math.Round(info.Pct*float64(g.buildings[b])*10)/10, info.What)
	w.toGuild(g, text)
	return nil
}

// guildTierUp raises the guild's tier (Jq): every building at the cap, and the bank pays.
func (w *World) guildTierUp(p *Player, g *guild, me *guildMember) error {
	r := &w.deps.Data.Guild
	switch {
	case me.rank != rankLeader:
		return errTierLeader
	case g.Tier >= r.Tiers:
		return errors.New("The guild is at its highest tier")
	}
	cap, cost := r.LevelCap(g.Tier), r.TierCost[g.Tier+1]
	for _, b := range r.Buildings {
		if g.buildings[b] < cap {
			return fmt.Errorf("Every building must reach level %d first", cap)
		}
	}
	if g.Bank < cost {
		return fmt.Errorf("The guild bank needs %d gold to reach tier %d", cost, g.Tier+1)
	}
	g.Bank -= cost
	g.Tier++
	w.commitGuild("tier", guildbank.Change{GuildID: g.ID, Bank: -cost, Eco: g.econ(),
		Log: w.addLog(g, fmt.Sprintf("%s raised the guild to tier %d for %d gold from the guild bank.", me.name, g.Tier, cost))})
	w.sendGuild(g)
	w.toGuild(g, fmt.Sprintf("The guild has reached tier %d! It can now grow to level %d and raise its buildings to level %d.",
		g.Tier, r.LevelCap(g.Tier), r.LevelCap(g.Tier)))
	return nil
}

func (w *World) toGuild(g *guild, text string) {
	for _, m := range g.members {
		if o := w.players[m.id]; o != nil {
			w.sys(o, "", text)
		}
	}
}

// guildCheckin gives the day's Guild Points once (GBe).
func (w *World) guildCheckin(p *Player, g *guild) error {
	s, now := &p.life.GP, w.nowMs()
	s.roll(now, g.ID)
	if s.Ci == profession.Day(now) {
		return errCheckedIn
	}
	n := w.deps.Data.Guild.GP.Checkin
	s.Ci = profession.Day(now)
	s.W.Ci++
	s.award(n)
	w.save(p.char.ID, p.progress())
	w.gpDone(p, fmt.Sprintf("Checked in at the guild hall: +%d Guild Points.", n))
	return nil
}

// guildDonate spends gold as an offering (it is not banked) for Guild Points, once a day (jBe).
func (w *World) guildDonate(p *Player, g *guild, me *guildMember) error {
	s, now, r := &p.life.GP, w.nowMs(), &w.deps.Data.Guild
	s.roll(now, g.ID)
	switch {
	case s.Dd == profession.Day(now):
		return errDonated
	case p.char.Gold < r.DonateGold:
		return fmt.Errorf("Donating takes %d gold", r.DonateGold)
	}
	p.char.Gold -= r.DonateGold
	s.Dd = profession.Day(now)
	s.Dn++
	s.W.Dn++
	s.award(r.GP.Donate)
	w.sendInv(p)
	w.commitGuild("donate", guildbank.Change{Progress: w.progressSide(p), GuildID: g.ID,
		Log: w.addLog(g, fmt.Sprintf("%s donated %d gold for the guild.", me.name, r.DonateGold))})
	w.gpDone(p, fmt.Sprintf("Donated %d gold for the guild: +%d Guild Points.", r.DonateGold, r.GP.Donate))
	w.sendGuild(g)
	return nil
}

// guildShopBuy sells qty of a shop line for Guild Points, up to its weekly limit ($Be). Nothing changes
// unless the whole purchase fits in the bag.
func (w *World) guildShopBuy(p *Player, line string, qty int) error {
	s, r := &p.life.GP, &w.deps.Data.Guild
	s.roll(w.nowMs(), w.guildOfChar[p.char.ID])
	for _, sh := range r.Shop {
		if sh.ID != line {
			continue
		}
		left := max(0, sh.Limit-s.B[sh.ID])
		l := sh.For(p.char.Level)
		switch {
		case qty < 1:
			return errShopQty
		case qty > left && left > 0:
			return fmt.Errorf("You can buy %d more of that this week", left)
		case qty > left:
			return errShopLimit
		case int64(s.GP) < l.Price*int64(qty):
			return errShopPoints
		}
		bag := p.bag.Clone()
		stack := []item.Item{{Base: l.Base, Ilvl: 1, Aff: []item.Affix{}, Qty: l.Qty * qty}}
		if _, lost := w.deps.Data.Items.Add(&bag, stack, newUID); lost > 0 {
			return item.ErrBagFull
		}
		p.bag, s.GP, s.B[sh.ID] = bag, s.GP-int(l.Price)*qty, s.B[sh.ID]+qty
		w.sendInv(p)
		w.sendLife(p)
		w.save(p.char.ID, p.progress())
		return nil
	}
	return errShopUnknown
}

// raiseBanner burns a Guild Banner: +50% EXP for six hours, one at a time (zBe).
func (w *World) raiseBanner(p *Player, uid string) error {
	now, r := w.nowMs(), &w.deps.Data.Guild.Banner
	if p.life.GP.Ban > now {
		return errBannerRaised
	}
	if _, err := p.bag.Take(uid, 1); err != nil {
		return err
	}
	p.life.GP.Ban = now + r.Ms
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	w.sys(p, "", "You raise the Guild Banner: +50% EXP for 6 hours.")
	return nil
}

// guildMul is the multiplier of one of p's guild building bonuses (Z9); 1 outside a guild.
func (w *World) guildMul(p *Player, building string) float64 {
	if g := w.guildOf(p); g != nil {
		return w.deps.Data.Guild.Bonus(g.buildings, building)
	}
	return 1
}

// expBonus applies the Barracks and a burning Guild Banner to a kill's EXP; they add to each other.
func (w *World) expBonus(p *Player, exp int64) int64 {
	mul := w.guildMul(p, "barracks")
	mul += w.mentorBonus(p)
	if p.life.GP.Ban > w.nowMs() {
		mul += w.deps.Data.Guild.Banner.ExpPct
	}
	mul += w.blessBonus(p, "exp")
	mul += w.terrBonus(p, false)
	return int64(float64(exp) * mul * w.omenMul("blood_moon", "nightExp"))
}

// applyGuild adds the Weaponry, Kitchen and Fortress bonuses to freshly computed stats (the client's Qq).
func (p *Player) applyGuild(d *gamedata.Data) {
	if p.zone == nil {
		return
	}
	g := p.zone.w.guildOf(p)
	if g == nil {
		return
	}
	atk, hp, def := d.Guild.Bonus(g.buildings, "weaponry"), d.Guild.Bonus(g.buildings, "kitchen"), d.Guild.Bonus(g.buildings, "fortress")
	s := &p.stats
	s.Atk, s.Matk = math.Round(s.Atk*atk), math.Round(s.Matk*atk)
	s.MaxHP = math.Round(s.MaxHP * hp)
	s.Def, s.Mdef = math.Round(s.Def*def), math.Round(s.Mdef*def)
}

// guildKill gives the guild EXP for a monster a member helped kill, and levels it up (flat per kind).
func (w *World) guildKill(p *Player, m *monster) {
	g := w.guildOf(p)
	if g == nil {
		return
	}
	kind := "normal"
	switch {
	case m.world:
		kind = "world"
	case m.def.Boss != nil:
		kind = "boss"
	case m.def.Elite:
		kind = "elite"
	}
	w.guildGain(g, w.deps.Data.Guild.KillPoints[kind])
}

// guildGain adds guild EXP and levels the guild up.
func (w *World) guildGain(g *guild, gain int64) {
	r := &w.deps.Data.Guild
	if g.Level >= r.LevelCap(g.Tier) {
		return
	}
	g.Exp += gain
	g.unsaved += gain
	leveled := false
	for g.Level < r.LevelCap(g.Tier) && g.Exp >= r.ExpToNext[g.Level] {
		g.Exp -= r.ExpToNext[g.Level]
		g.Level++
		leveled = true
	}
	if g.Level >= r.LevelCap(g.Tier) {
		g.Exp = 0
	}
	switch {
	case leveled:
		g.unsaved = 0
		w.commitGuild("level", guildbank.Change{GuildID: g.ID, Eco: g.econ(), Log: w.addLog(g, fmt.Sprintf("The guild reached level %d.", g.Level))})
		w.sendGuild(g)
	case g.unsaved >= guildExpSave:
		g.unsaved = 0
		e := g.econ()
		w.persist("guild exp", func(ctx context.Context) error { return w.deps.Guilds.SaveGuildEconomy(ctx, *e) })
	}
}

// guildStats recalculates the stats of the online members after a building changed.
func (w *World) guildStats(g *guild) {
	for _, m := range g.members {
		w.refreshStats(m.id)
	}
}

// refreshStats recalculates one online character's stats (their guild bonus changed).
func (w *World) refreshStats(id int64) {
	if o := w.players[id]; o != nil {
		o.recalcStats(w.deps.Data)
		o.hpDirty = true
		w.sendStats(o)
	}
}

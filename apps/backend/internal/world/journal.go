package world

// The journal ({t:"journal", op}): daily, weekly and monthly missions with their chests, the login streak,
// counters and achievements (titles), the codex, plus the omen of the day and the daily dungeon entries.
// Rules and tables are the client's (game.json "journal", domain/journal); the client only reads the state,
// so the counting hooks below are ours.
// shortcut: world events (invasion, meteor shower, treasure goblin) are not built, so the "event" mission is
// never offered; the "gold" counter (no achievement or mission reads it) stays at 0; add each with its feature.
// shortcut: the Blood Moon's night camps do not exist (the client defines NIGHT_CAMPS but never spawns them), so
// only its night EXP bonus is applied.

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/journal"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
)

const jrSendMs = 2000 // journal updates caused by play are batched this long

var (
	errNoMission   = errors.New("No such mission")
	errMissionOpen = errors.New("That mission is not finished yet")
	errClaimed     = errors.New("Already claimed")
	errChestShut   = errors.New("Finish every mission first")
	errLoginDone   = errors.New("You already took today's reward")
	errNoTitle     = errors.New("You have not earned that title")
)

// counted are the mission kinds this server counts (the others are never drawn for a player).
var counted = map[string]bool{"kill": true, "elite": true, "boss": true, "wboss": true, "dungeon": true, "nightmare": true,
	"armageddon": true, "quest": true, "dailyq": true, "gather": true, "energy": true, "upgrade": true, "arm": true,
	"cook": true, "forge": true, "craft": true, "pvpwin": true, "party": true, "rift": true,
	"pet": true, "expedition": true, "rune": true, "reroll": true, "trial": true, "rep": true}

func (w *World) jr() *journal.Rules { return w.deps.Data.Journal }

// offered says which mission kinds may be drawn for p: the client's Sde (level, plus the rune, pet and trial
// flags of its context, which we fill from the player), limited to what is counted.
func (w *World) offered(p *Player) func(journal.Kind) bool {
	has := map[string]bool{"rune": w.knowsRune(p), "pet": len(p.comp.Pets) > 0, "trial": w.trialOpen(p)}
	return func(k journal.Kind) bool {
		return counted[k.Kind] && p.char.Level >= max(1, k.Lv) && (k.Need == "" || has[k.Need])
	}
}

// knowsRune is the context's rune flag: the player owns a rune (class-rune jobs always cast their own).
func (w *World) knowsRune(p *Player) bool {
	if !w.deps.Data.Abilities.SharedRunes(p.char.Job) {
		return true
	}
	for _, lv := range p.build.Runes.Lv {
		if lv >= 1 {
			return true
		}
	}
	return false
}

// trialOpen is the context's trial flag: the class trial of the next stage is within level and not done.
func (w *World) trialOpen(p *Player) bool {
	q := w.deps.Data.Quests.Def("prog_" + p.char.Job + "_" + strconv.Itoa(p.char.Stage+1))
	if q == nil || p.char.Level < q.Level {
		return false
	}
	_, done := p.quests.Done[q.ID]
	return !done
}

// loadJournal cleans the stored state and starts today's missions.
func (w *World) loadJournal(p *Player) {
	r := w.jr()
	s := r.Clean(p.life.J)
	r.Roll(&s, w.nowMs(), w.offered(p))
	s.Max("level", int64(p.char.Level))
	s.Max("codex", r.Completed(&s, w.codexNeed))
	r.Unlock(&s) // quietly: the player is not yet in the world to be told
	p.life.J = s
}

// journalRoll starts new periods (and a login day) when time moved on; true when something changed.
func (w *World) journalRoll(p *Player) bool {
	if !w.jr().Roll(&p.life.J, w.nowMs(), w.offered(p)) {
		return false
	}
	w.unlocked(p)
	p.jrDirty = true
	return true
}

// sendJournal sends the whole journal. s.sd is the day the daily upgrade stones were taken (life.rw.sd).
func (w *World) sendJournal(p *Player) {
	w.journalRoll(p)
	j := p.life.J
	j.S.SD = -1
	if p.life.RW.SD > 0 {
		j.S.SD = p.life.RW.SD - 1
	}
	p.jrDirty, p.jrAt = false, w.nowMs()
	w.send(p.conn, map[string]any{"t": "journal", "j": j})
}

// sendJournalAll is what a joining player gets: the journal and the omen.
func (w *World) sendJournalAll(p *Player) {
	w.sendJournal(p)
	w.sendOmen(p)
}

func (w *World) journalOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "claim":
		err = w.claimMission(p, in.Kind, in.I)
	case "chest":
		err = w.openChest(p, in.Kind)
	case "login":
		err = w.claimLogin(p)
	case "title":
		err = w.setTitle(p, in.Key)
	default:
		err = errNotUsable
	}
	if err != nil {
		w.refuse(p, err)
		return
	}
	w.sendJournal(p)
	w.save(p.char.ID, p.progress())
}

// pay gives gold, experience and items; a bag too full for the items refuses the whole thing.
func (w *World) pay(p *Player, rw journal.Reward) error {
	trial := p.bag.Clone()
	added, lost := w.deps.Data.Items.Add(&trial, rw.Items, newUID)
	if lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	p.char.Gold += rw.Gold
	if added == nil {
		added = []item.Item{}
	}
	w.send(p.conn, map[string]any{"t": "loot", "gold": rw.Gold, "items": added})
	w.sendInv(p)
	if rw.Exp > 0 {
		w.gainExp(p, rw.Exp)
	}
	return nil
}

func period(kind string) (string, bool) {
	for _, k := range journal.Periods {
		if k == kind {
			return k, true
		}
	}
	return "", false
}

func (w *World) claimMission(p *Player, kind string, i int) error {
	r := w.jr()
	kind, ok := period(kind)
	w.journalRoll(p)
	per := p.life.J.Of(kind)
	if !ok || i < 0 || i >= len(per.M) {
		return errNoMission
	}
	m := &per.M[i]
	def, _ := r.Mission(m.ID)
	switch {
	case m.Done:
		return errClaimed
	case m.P < def.N:
		return errMissionOpen
	}
	if err := w.pay(p, r.MissionReward(kind, p.char.Level, def.Kind)); err != nil {
		return err
	}
	m.Done = true
	w.count(p, "mission", 1)
	return nil
}

func (w *World) openChest(p *Player, kind string) error {
	r := w.jr()
	kind, ok := period(kind)
	w.journalRoll(p)
	if !ok {
		return errNoMission
	}
	per := p.life.J.Of(kind)
	switch {
	case per.C:
		return errClaimed
	case !r.Finished(per):
		return errChestShut
	}
	if err := w.pay(p, r.ChestReward(kind, p.char.Level)); err != nil {
		return err
	}
	per.C = true
	return nil
}

func (w *World) claimLogin(p *Player) error {
	r, s := w.jr(), &p.life.J
	w.journalRoll(p)
	if s.L.Claimed || s.L.Streak < 1 {
		return errLoginDone
	}
	i := min(s.L.Streak, len(r.Login)) - 1
	rw := journal.Reward{Gold: r.LoginGold(i, p.char.Level)}
	for _, it := range r.Login[i].Items {
		rw.Items = append(rw.Items, item.Item{Base: it.Base, Ilvl: 1, Aff: []item.Affix{}, Qty: it.Qty})
	}
	if err := w.pay(p, rw); err != nil {
		return err
	}
	s.L.Claimed = true
	return nil
}

// setTitle wears an earned title (or none) and refreshes the stats it changes.
func (w *World) setTitle(p *Player, id string) error {
	s := &p.life.J
	if a := w.jr().Achievement(id); id != "" && (a == nil || a.Bonus == nil || !slicesHas(s.A, id)) {
		return errNoTitle
	}
	s.Ti = id
	w.refreshStats(p.char.ID)
	return nil
}

func slicesHas(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// codexNeed is Y5 for a monster id.
func (w *World) codexNeed(id string) int {
	m := w.deps.Data.Monsters[id]
	if m == nil {
		return 1 << 30
	}
	return journal.CodexNeed(m.Boss != nil, m.Elite)
}

// applyJournal adds the worn title and the finished codex regions to the stats (the client's m$).
func (p *Player) applyJournal() {
	if p.zone == nil {
		return
	}
	w := p.zone.w
	b := w.jr().Bonus(&p.life.J, w.codexNeed)
	s := &p.stats
	pct := func(v *float64, k string) {
		if b[k] != 0 {
			*v = math.Round(*v * (1 + b[k]/100))
		}
	}
	pct(&s.Atk, "atk")
	pct(&s.Matk, "matk")
	pct(&s.MaxHP, "maxHp")
	pct(&s.Def, "def")
	pct(&s.Mdef, "mdef")
	if b["healPower"] != 0 {
		s.HealPower = math.Round(s.HealPower*(1+b["healPower"]/100)*100) / 100
	}
	if b["moveMul"] != 0 {
		s.MoveMul = math.Round(s.MoveMul*(1+b["moveMul"]/100)*1000) / 1000
	}
	if b["critDmg"] != 0 {
		s.CritDmg = math.Round((s.CritDmg+b["critDmg"]/100)*100) / 100
	}
	if m := w.omenMul("wanderers_day", "move"); m != 1 { // the client moves by stats.moveMul, so the bonus is predicted
		s.MoveMul = math.Round(s.MoveMul*m*1000) / 1000
	}
	if b["crit"] != 0 {
		s.Crit = math.Min(75, math.Round((s.Crit+b["crit"])*10)/10)
	}
	if b["dodge"] != 0 {
		s.Dodge = math.Min(40, math.Round((s.Dodge+b["dodge"])*10)/10)
	}
	if b["lifesteal"] != 0 {
		s.Lifesteal = math.Round((s.Lifesteal+b["lifesteal"])*100) / 100
	}
}

// ---- counting ----

// track credits something p just did: the missions of that kind, the counter of the same name, the guild's
// daily missions and weekly goals. The journal is sent a moment later (tickJournal).
func (w *World) track(p *Player, kind string, n int) {
	if n <= 0 {
		return
	}
	r := w.jr()
	w.apTrack(p, kind, n)
	w.journalRoll(p)
	if r.Progress(&p.life.J, kind, n) {
		p.jrDirty = true
	}
	for _, c := range r.Counters {
		if c == kind && !slicesHas(r.MaxCounters, c) {
			w.count(p, c, int64(n))
		}
	}
	w.guildTrack(p, kind, n)
}

// count adds to a counter and tells of the achievements it unlocks.
func (w *World) count(p *Player, counter string, n int64) {
	p.life.J.Count(counter, n)
	p.jrDirty = true
	w.unlocked(p)
}

// trackMax raises a counter that keeps the highest value (level, arm, codex).
func (w *World) trackMax(p *Player, counter string, v int64) {
	if p.life.J.Max(counter, v) {
		p.jrDirty = true
		w.unlocked(p)
	}
}

func (w *World) unlocked(p *Player) {
	for _, a := range w.jr().Unlock(&p.life.J) {
		w.sys(p, "questdone", "Achievement unlocked: "+a.Name)
		if a.Bonus != nil {
			w.sys(p, "", "A new title is waiting in your journal.")
		}
	}
}

// trackCodex recounts the finished codex regions.
func (w *World) trackCodex(p *Player) {
	w.trackMax(p, "codex", w.jr().Completed(&p.life.J, w.codexNeed))
}

// trackKill credits a monster p helped kill: the kill, its kind, a party and the codex card.
func (w *World) trackKill(p *Player, m *monster, share []*Player) {
	s, r := &p.life.J, w.jr()
	need := w.codexNeed(m.def.ID)
	if before := s.K[m.def.ID]; before < need {
		for zone, set := range r.CodexSets {
			if slicesHas(set, m.def.ID) {
				s.K[m.def.ID] = before + 1
				if before+1 == need && r.CodexDone(s, zone, w.codexNeed) {
					w.trackCodex(p)
					w.refreshStats(p.char.ID) // the region's bonus
					w.sys(p, "questdone", "Codex complete for a region: a permanent bonus is yours.")
				}
				break
			}
		}
	}
	w.track(p, "kill", 1)
	switch {
	case m.world: // credited by worldBossDown to everyone who dealt damage
	case m.def.Boss != nil:
		w.track(p, "boss", 1)
	case m.def.Elite:
		w.track(p, "elite", 1)
	}
	if len(share) > 1 {
		w.track(p, "party", 1)
		for _, o := range share {
			if o != p && w.guildOf(o) != nil && w.guildOf(o) == w.guildOf(p) {
				w.guildTrack(p, "gparty", 1)
				break
			}
		}
	}
}

// trackClear credits a dungeon clear.
func (w *World) trackClear(p *Player, diff string) {
	w.track(p, "dungeon", 1)
	if diff == "nightmare" || diff == "armageddon" {
		w.track(p, diff, 1)
	}
}

// trackQuest credits a turned-in quest.
func (w *World) trackQuest(p *Player, q *quest.Def) {
	w.track(p, "quest", 1)
	if q.Type == "daily" {
		w.track(p, "dailyq", 1)
	}
}

// tickJournal sends batched journal updates, saves guild goals and announces a new omen.
func (w *World) tickJournal(now int64) {
	for _, p := range w.players {
		if p.jrDirty && now-p.jrAt >= jrSendMs {
			w.sendJournal(p)
		}
	}
	for _, g := range w.guilds {
		if g.goalsDirty && now-g.goalsAt >= 30_000 {
			w.flushGoals(g, now)
		}
	}
	if d := day(now); d != w.omenDay {
		w.omenDay = d
		for _, p := range w.players {
			w.sendOmen(p)
			w.refreshStats(p.char.ID) // Wanderer's Day moves the stats
		}
	}
}

// ---- omens ----

func (w *World) sendOmen(p *Player) {
	now := w.nowMs()
	w.send(p.conn, map[string]any{"t": "omen", "id": w.jr().OmenAt(now).ID, "end": journal.NextOmen(now)})
}

// omenMul is the day's factor for an effect (the client's e8e table) when that omen is in force, else 1.
func (w *World) omenMul(omen, fx string) float64 {
	now := w.nowMs()
	if o := w.jr().OmenAt(now); o.ID == omen && o.Active(now) {
		return w.jr().OmenFx[fx]
	}
	return 1
}

// darkMarks pick the undead and dark monsters Restless Dead favours out of their ids.
// shortcut: the client names no undead or dark family (darkDrop is a bare number), so this list is ours; replace it
// with a tag in game.json if the client ever gives one.
var darkMarks = []string{"wraith", "specter", "grave", "crypt", "barrow", "tomb", "lich", "drowned", "hollow_knight",
	"hollow_king", "fallen_squire", "oathless", "crownless", "oath_", "banner_", "shadow", "cultist", "demon", "gallows",
	"sunken", "mudbound", "marsh_horror", "mire_horror", "dusk_moth", "pallid_moth", "candle_moth", "gloam"}

func isDark(id string) bool {
	for _, m := range darkMarks {
		if strings.Contains(id, m) {
			return true
		}
	}
	return false
}

// omenQty scales a haul by an omen: the fraction is rounded up at random, so +10% is 10% more on average.
func (w *World) omenQty(qty int, omen, fx string) int {
	f := float64(qty) * w.omenMul(omen, fx)
	whole := math.Floor(f)
	if w.deps.Rand.Float64() < f-whole {
		whole++
	}
	return int(whole)
}

// upgradeChance is the chance of an upgrade in percent with Lucky Forge's bonus (the client's Hne).
func (w *World) upgradeChance(base float64) float64 {
	if m := w.omenMul("lucky_forge", "upgrade"); m > 1 {
		return math.Min(100, base+m)
	}
	return base
}

// ---- daily dungeon entries ----

// rwRoll starts the day's counters over (the client's Np).
func (w *World) rwRoll(p *Player) {
	if d := day(w.nowMs()); p.life.RW.Day != d {
		p.life.RW.Day, p.life.RW.WB, p.life.RW.DG, p.life.RW.RD = d, 0, 0, 0
	}
}

// rwFill puts the dungeon entry fields into the life object's rw.
func (w *World) rwFill(p *Player, rw map[string]any) {
	first := p.life.RW.First
	if first == nil {
		first = []string{}
	}
	rw["dg"], rw["claim"], rw["first"] = p.life.RW.DG, !p.life.RW.NoClaim, first
}

func (w *World) dgClaim(p *Player, on bool) {
	p.life.RW.NoClaim = !on
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
}

// dungeonEntry decides what a run gives p as they step in: the first clear of a dungeon is free; after that
// an entry is spent when the player uses them and has one left. Without one the run gives no EXP, gold or loot.
func (w *World) dungeonEntry(r *dungeonRun, p *Player) {
	w.rwRoll(p)
	rw := &p.life.RW
	free := !slicesHas(rw.First, r.def.ID)
	switch {
	case free:
	case rw.NoClaim:
		r.dry[p.char.ID] = true
		w.sys(p, "", "Dungeon entries are switched off: this run gives no EXP, gold or loot.")
	case rw.DG >= w.jr().Entries:
		r.dry[p.char.ID] = true
		w.sys(p, "", "No dungeon entries left today: this run gives no EXP, gold or loot.")
	default:
		rw.DG++
		w.apGain(p, "dungeon", apPoints["dungeon"])
	}
	w.sendLife(p)
}

// dungeonCleared marks the dungeon as cleared once, so the next run of it costs an entry.
func (w *World) dungeonCleared(r *dungeonRun, p *Player) {
	if rw := &p.life.RW; !r.dry[p.char.ID] && !slicesHas(rw.First, r.def.ID) {
		rw.First = append(rw.First, r.def.ID)
		w.sendLife(p)
	}
}

// rewardsOff is whether p's current run gives nothing (no entry left or used).
func (w *World) rewardsOff(z *zone, p *Player) bool {
	return z.pro != nil || z.run != nil && (z.run.dry[p.char.ID] || z.run.inst != nil) // rift monsters pay nothing: the floors do
}

package world

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/companion"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/progression"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/pvp"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/staff"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

const (
	chatMaxRunes   = 200
	autoReviveMs   = 10_000
	regenDelayMs   = 5_000 // out-of-combat time before HP regenerates
	regenPctPerSec = 0.02
	approachSpeed  = 160 // px/s while attacking walks you into range (run speed)
)

// Player is a character inside the world. Only the world goroutines touch it, under World.mu.
type Player struct {
	conn  Conn
	char  Character
	bank  bank
	sig   [6]*item.Item // worn sigils by shape
	ap    map[string]any
	zone  *zone
	stats gamedata.Stats
	x, y  float64
	dir   int
	ack   int64
	moved bool

	moveAt     int64 // last time the move budget was updated (ms)
	moveBudget int64 // accrued real time (ms) a step may spend; one step costs movement.TickMs

	suspAt int64 // start of the current cheat-signal window (ms)
	susp   int   // impossible-client signals counted in this window
	flagAt int64 // last time this player was flagged for staff; throttles repeats

	hp, res    float64
	deadUntil  int64 // ms timestamp of the auto-revive; 0 while alive
	target     int64
	attacking  bool
	nextSwing  int64
	lastCombat int64
	xpGain     int64 // EXP shown as a float on the next snapshot
	hpDirty    bool
	seen       map[int64]bool

	bag           item.Bag
	potionReadyAt int64 // health potion cooldown end (ms)
	manaReadyAt   int64 // mana potion cooldown end (ms)

	build         skill.Build
	cdReady       map[string]int64 // skill cooldown ends (ms)
	nodeCd        map[string]int64 // gathered node regrowth ends (ms)
	petAt         int64            // the summoned pet may cast its skill again at this time (ms)
	crystalSent   bool             // the client holds a crystal regrowth list
	fishReadyAt   int64            // next cast allowed (ms), the client's FISH_COOLDOWN_MS; in memory only
	gcdUntil      int64
	cast          *pendingCast
	fx            effects
	shield        float64 // barrier pool left
	auraAt        int64   // next aura tick
	cleanseAt     int64   // next purity cleanse
	party         int64   // party id, 0 when solo
	allyTarget    int64   // the party member an "ally" skill was aimed at
	run           *dungeonRun
	pr            *proRun      // the prologue being played, nil outside it
	homeFrom      *returnPoint // where the trip into a home began
	duel          *duelState
	lastChallenge int64
	trade         *trade
	friends       []int64         // accepted friends, from the last list
	mail          []entities.Mail // the last mailbox page
	combo         int             // combo steps done
	comboAt       int64           // when the last combo step was cast
	quests        quest.State
	rep           map[string]int // faction reputation
	asc           ascState
	life          lifeState
	jrDirty       bool      // the journal changed and is due to be sent
	jrAt          int64     // when it was last sent
	gear          gearState // armaments (and later sigils, souls)
	souls         soulState
	shop          shopState
	comp          companion.State   // pets, mounts, expeditions
	buffs         []profession.Buff // stat effects of the dishes being eaten
	ult           float64           // ultimate gauge, 0..UltMax; not saved
	disc          []string          // attuned waypoints
	onPortal      bool              // standing on a portal tile (it fires once per step onto it)
	autoCfg       json.RawMessage   // auto-hunt settings the client last sent; nil until then
	autoOn        bool              // the client is auto hunting (its "auto" message)
	mentor        mentorState       // mentor bonds and points, from the last list
	acct          int64             // the account; moderation state belongs to it
	role          staff.Role
	muted, frozen bool
	dbg           bool  // staff: the monster debug overlay is on
	dbgAt         int64 // when it was last sent
	annHide       bool  // the client asked not to announce this player's own drops to others

	pvp      pvpState         // kills, deaths and honour (saved); the rest of the PvP state lives in memory
	pvpMode  pvp.Mode         // how this player meets others; the client resends it on every welcome
	tagUntil int64            // PvP tag: hit or hit by a player until then (ms)
	streak   int              // kills in a row since the last death
	bounty   bool             // a bounty is on this player (streak reached pvp.BountyStreak)
	lastKill map[int64]int64  // victim id -> when this player last killed it (ms)
	depthTo  *gamedata.Portal // the Depths portal the player was asked about, until "depth enter"

	arena       bool         // in the arena or one of its matches (the welcome's arena flag)
	match       *match       // the match being played, nil outside one
	side        int          // the team in that match
	shieldUntil int64        // protected from other players until then (ms); a fall in the arena sets it
	from        *returnPoint // where the arena trip began
}

func (p *Player) alive() bool { return p.deadUntil == 0 }

func (p *Player) progress() entities.CharacterProgress {
	inv, _ := json.Marshal(p.bag.Inv) // plain structs: cannot fail
	eq, _ := json.Marshal(p.bag.Eq)
	disc, _ := json.Marshal(p.disc)
	build, _ := json.Marshal(p.build)
	quests, _ := json.Marshal(p.quests)
	rep, _ := json.Marshal(p.rep)
	asc, _ := json.Marshal(p.asc)
	life, _ := json.Marshal(p.life)
	souls, _ := json.Marshal(p.souls)
	shop, _ := json.Marshal(p.shop)
	gear := p.gear.marshal()
	return entities.CharacterProgress{Level: int32(p.char.Level), Exp: p.char.Exp, Gold: p.char.Gold,
		Zone: p.zone.def.ID, PosX: p.x, PosY: p.y, Inventory: inv, Equipment: eq, Discovered: disc, Build: build,
		Quests: quests, Rep: rep, Stage: int16(p.char.Stage), Asc: asc, Life: life, Gear: gear, Souls: souls, Shop: shop,
		PvpKills: p.pvp.Kills, PvpDeaths: p.pvp.Deaths, Honor: p.pvp.Honor, HonorSpent: p.pvp.HonorSpent,
		PvpRating: int32(p.pvp.Rating), DuelsWon: p.pvp.DuelsWon, DuelsLost: p.pvp.DuelsLost, ArenaKills: p.pvp.ArenaKills, BgWon: p.pvp.BgWon, BgLost: p.pvp.BgLost, Sigils: p.sigilsJSON(), Companions: p.compJSON()}
}

// weapon is the weapon index whose class stat row applies: the equipped weapon's, else the choice stored
// in the appearance ("weapon": index), as the client reads it.
func (p *Player) weapon(rules *item.Rules) int {
	if w, ok := p.bag.Eq["weapon"]; ok {
		if d := rules.Def(w.Base); d != nil && d.WSlot != nil {
			return *d.WSlot
		}
	}
	switch v := p.ap["weapon"].(type) {
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

// recalcStats is the class row for level and weapon plus every equipped item (the client's Tz over Sle).
func (p *Player) recalcStats(d *gamedata.Data) {
	p.stats, _ = d.StatsFor(p.char.Job, p.weapon(d.Items), p.char.Level)
	r := d.Items
	for stat, v := range r.GearStatsMul(p.bag.Eq, p.armMultipliers(d)) {
		if f := statField(&p.stats, stat); f != nil {
			*f = r.Round(stat, *f+v)
		}
	}
	p.applyGearSets(d)
	p.applySigilSets()
	p.applySouls(d)
	p.applyComp(d)
	p.applyJournal()
	p.applyAsc(d)
	p.applyFood() // after the path bonus: dishes add flat amounts on top
	p.applyGuild(d)
	p.applyPro()
	p.hp, p.res = math.Min(p.hp, p.stats.MaxHP), math.Min(p.res, p.stats.MaxRes)
}

// statField maps an item stat name to the stat block field it adds to.
func statField(s *gamedata.Stats, stat string) *float64 {
	switch stat {
	case "maxHp":
		return &s.MaxHP
	case "maxRes":
		return &s.MaxRes
	case "atk":
		return &s.Atk
	case "matk":
		return &s.Matk
	case "def":
		return &s.Def
	case "mdef":
		return &s.Mdef
	case "crit":
		return &s.Crit
	case "critDmg":
		return &s.CritDmg
	case "lifesteal":
		return &s.Lifesteal
	case "dodge":
		return &s.Dodge
	case "healPower":
		return &s.HealPower
	}
	return nil
}

// Join puts a character into the world (taking over an existing session of it) and sends "welcome".
func (w *World) Join(c Conn, ch Character) *Player {
	w.mu.Lock()
	defer w.mu.Unlock()
	if old := w.players[ch.ID]; old != nil {
		old.conn.Close("Signed in from another window.")
		w.leaveLocked(old)
	}
	z, x, y := w.entryPoint(ch)
	p := &Player{conn: c, char: ch, zone: z, x: x, y: y, seen: map[int64]bool{}, bag: loadBag(ch), bank: loadBank(ch),
		disc: loadDiscovered(ch), build: loadBuild(ch), cdReady: map[string]int64{}, nodeCd: map[string]int64{},
		fx: effects{}, pvp: pvpState{Kills: ch.PvpKills, Deaths: ch.PvpDeaths, Honor: ch.Honor, HonorSpent: ch.HonorSpent,
			Rating: cmp.Or(ch.PvpRating, startRating), DuelsWon: ch.DuelsWon, DuelsLost: ch.DuelsLost,
			ArenaKills: ch.ArenaKills, BgWon: ch.BgWon, BgLost: ch.BgLost}, lastKill: map[int64]int64{},
		acct: ch.AccountID, role: ch.Role, muted: ch.Muted, frozen: ch.Frozen}
	p.sig = loadSigils(ch)
	p.run = z.run // set when the character comes back into a dungeon run (runEntry)
	w.loadQuests(p)
	w.loadAsc(p, ch.Asc)
	w.loadLife(p, ch.Life)
	p.gear = loadGear(ch.Gear, w.deps.Data.Items)
	w.loadSouls(p, ch.Souls)
	w.loadShop(p, ch.Shop)
	w.loadComp(p, ch.Companions)
	w.loadJournal(p) // after the build, quests and companions: they decide which missions are offered
	p.onPortal = z.def.PortalAt(x, y) != nil
	_ = json.Unmarshal(ch.Appearance, &p.ap)
	p.applyLook(&w.deps.Data.Life.Cosmetics)
	p.syncArmorLook(w.deps.Data.Items) // base look is bare; the equipped armour and helmet drive it
	p.applyTmog(w.deps.Data.Items)
	p.hp, p.res = math.Inf(1), math.Inf(1) // recalcStats clamps to the maxima: join at full
	p.recalcStats(w.deps.Data)
	w.players[ch.ID] = p
	z.players[ch.ID] = p
	w.proAttach(p) // before the welcome: the client builds the prologue zone's people from it
	w.send(c, w.welcome(p))
	if p.run != nil {
		w.sendRun(p.run)
	}
	w.sendBountyTo(p)
	w.refreshFriends(p.char.ID, true)
	w.refreshMail(p.char.ID)
	if g := w.guildOf(p); g != nil {
		w.sendGuild(g)
		w.guildPresence(p, true)
	}
	w.partyLogin(p)
	w.sendQuests(p)
	w.sendAsc(p)
	w.sendLife(p)
	w.seasonLogin(p)
	w.apLogin(p)
	w.sendJournalAll(p)
	w.refreshMentor(p.char.ID)
	w.afkSettle(p)
	w.sendWorldBosses(p)
	w.sendWorldEvent(p)
	w.sendTerritory(p)
	if w.siege != nil {
		w.send(p.conn, w.siegeMsg())
	}
	w.proJoinReward(p)
	return p
}

// Leave removes the player and saves it.
func (w *World) Leave(p *Player) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.players[p.char.ID] == p {
		w.leaveLocked(p)
	}
}

func (w *World) leaveLocked(p *Player) {
	delete(w.invites, p.char.ID)
	delete(w.fq, p.char.ID)
	delete(w.wbl, p.char.ID)
	delete(w.merges, p.char.ID)
	delete(w.tradeInvites, p.char.ID)
	w.leaveDuel(p)
	w.leaveArena(p)
	w.raidLeave(p)
	w.instLeft(p)
	w.presence(p, false)
	w.guildPresence(p, false)
	delete(w.guildInvites, p.char.ID)
	if p.trade != nil {
		w.endTrade(p.trade)
	}
	delete(w.players, p.char.ID)
	if pt := w.partyOf(p); pt != nil { // stays listed as offline; the party ends when nobody is online
		online := slices.DeleteFunc(slices.Clone(pt.members), func(id int64) bool { return w.players[id] == nil })
		if len(online) == 0 {
			pt.emptyAt = w.nowMs() // kept for the members' return, until the grace runs out
		} else {
			if pt.leader == p.char.ID {
				pt.leader = online[0]
			}
			w.sendParty(pt)
		}
	}
	delete(p.zone.players, p.char.ID)
	p.zone.forget(p.char.ID)
	w.homeClose(p)
	w.homeEmpty(p.zone)
	if p.bounty {
		p.zone.sendBounty() // the bounty ends with the session
	}
	w.proClose(p)
	w.commitBank(p) // the logout save writes the bank too, so a failed bank move is not lost
}

// Handle applies one client message.
func (w *World) Handle(p *Player, in Input) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.players[p.char.ID] != p {
		return
	}
	if w.modGate(p, in) {
		return
	}
	if p.pr != nil && w.proGuard(p, in) {
		return
	}
	switch in.T {
	case "mod":
		w.modOp(p, in)
	case "annpref":
		w.annPref(p, in)
	case "dbg":
		w.debugOp(p, in)
	case "bye":
		w.bye(p)
	case "in":
		w.move(p, in)
	case "tgt":
		if in.ID == 0 {
			p.target, p.attacking = 0, false
		} else if p.seen[in.ID] || in.ID == p.char.ID {
			p.target = in.ID
		} else {
			// The client is only ever sent entities near it (interest management); targeting one it was
			// never told about means a modified client reading state it should not have. Ignore it and flag.
			p.target = 0
			w.flagCheat(p, "targeted an entity it was never sent (possible maphack/bot)")
		}
	case "act":
		if in.K == 0 && p.alive() {
			p.zone.startAttack(p, w.nowMs())
			if p.attacking {
				w.afoot(p)
			}
		}
	case "auto":
		p.autoOn = in.On
		if autoCfgValid(in.Cfg) {
			p.autoCfg = in.Cfg
		}
	case "respawn":
		if !p.alive() && !(p.arena && w.nowMs() < p.deadUntil) { // the arena sets its own delay
			p.zone.revive(p)
		}
	case "ping":
		w.send(p.conn, map[string]any{"t": "pong", "c": in.C})
	case "chat":
		if in.Ch == "party" {
			w.partyChat(p, chatText(in.Text))
		} else if in.Ch == "guild" {
			w.guildChat(p, chatText(in.Text))
		} else {
			w.chat(p, in.Text)
		}
	case "finder":
		w.finderOp(p, in)
	case "party":
		w.partyOp(p, in)
	case "trade":
		w.tradeOp(p, in)
	case "mentor":
		w.mentorOp(p, in)
	case "pro":
		w.proOp(p, in)
	case "afk":
		w.afkOp(p, in)
	case "friends":
		w.friendOp(p, in)
	case "mail":
		w.mailOp(p, in)
	case "guild":
		w.guildOp(p, in)
	case "eco":
		if bankOps[in.Op] {
			w.bankOp(p, in)
		} else {
			w.marketOp(p, in)
		}
	case "dng":
		w.dungeonOp(p, in)
	case "raid":
		w.raidOp(p, in)
	case "rift":
		w.riftOp(p, in)
	case "drift":
		w.driftOp(p, in)
	case "inv":
		w.inventoryOp(p, in)
	case "obj":
		w.objectOp(p, in)
	case "learn":
		w.learn(p, in.Key)
	case "respec":
		w.respec(p)
	case "quest":
		w.questOp(p, in)
	case "asc":
		w.ascOp(p, in)
	case "life":
		w.lifeOp(p, in)
	case "comp":
		w.compOp(p, in)
	case "journal":
		w.journalOp(p, in)
	case "aura":
		w.setAura(p, in.Key)
	case "shop":
		w.shopOp(p, in)
	case "pvp":
		w.pvpOp(p, in)
	case "rank":
		w.rankOp(p, in)
	case "season":
		w.seasonOp(p, in)
	case "depth":
		w.depthOp(p, in)
	case "use":
		w.useSkill(p, in)
	case "rune":
		w.slotRune(p, in)
	}
}

func (w *World) move(p *Player, in Input) {
	if in.S > p.ack {
		p.ack = in.S
	}
	if !p.alive() {
		return
	}
	dx, dy := sign(in.X), sign(in.Y)
	if dx == 0 && dy == 0 {
		return
	}
	p.dir = movement.Facing(float64(dx), float64(dy))
	p.attacking = false // walking away cancels the attack and its approach
	if p.fx.stunned() {
		return
	}
	if !w.earnedStep(p) { // one step per client tick of real time, so a flood of "in" messages can't speedhack
		return
	}
	// The client predicts with stats.moveMul × its status moveMul (its h3 call): match it.
	if x, y := movement.Step(w.moveBlocker(p), p.x, p.y, dx, dy, in.R == 1, p.stats.MoveMul*p.fx.moveMul()); x != p.x || y != p.y {
		p.x, p.y, p.moved = x, y, true
	}
}

// moveBurstMs is the most real time a player may bank for moving, so brief client or network jitter never
// drops a legitimate step while a sustained flood still cannot move faster than the client's tick rate.
const moveBurstMs = 3 * movement.TickMs

// earnedStep reports whether the player has banked enough real time for one movement step and, if so, spends
// it. A step costs one client tick; time accrues since the last step up to moveBurstMs. The world broadcasts
// the real position, so a client whose extra steps are dropped is reconciled on the next snapshot.
func (w *World) earnedStep(p *Player) bool {
	now := w.nowMs()
	if p.moveAt != 0 {
		p.moveBudget = min(p.moveBudget+now-p.moveAt, moveBurstMs)
	} else {
		p.moveBudget = moveBurstMs // first step after joining or standing still
	}
	p.moveAt = now
	if p.moveBudget < movement.TickMs {
		return false
	}
	p.moveBudget -= movement.TickMs
	return true
}

// Cheat-signal thresholds. A rare timing race (a target leaving view in the same tick the client clicks it)
// must not trip a flag, but a maphack or bot that systematically acts on entities it was never sent will.
// shortcut: in memory, reset on restart and not tuned against real traffic; move to config once we have data.
const (
	suspWindowMs   = 60_000     // signals are counted over this rolling window
	suspThreshold  = 10         // this many in one window flags the player
	flagCooldownMs = 5 * 60_000 // at most one flag per player per this long
)

// flagCheat counts an impossible-client signal and, when a player trips the threshold, records one flag for
// staff to review (never an auto-ban: lag and bugs can look odd, so a human decides). Called under w.mu.
func (w *World) flagCheat(p *Player, reason string) {
	now := w.nowMs()
	if now-p.suspAt > suspWindowMs {
		p.suspAt, p.susp = now, 0
	}
	p.susp++
	if p.susp < suspThreshold || now-p.flagAt < flagCooldownMs || w.deps.Mod == nil {
		return
	}
	p.flagAt = now
	w.deps.Log.Printf("cheat flag: %s (account %d): %s", p.char.Name, p.acct, reason)
	name, acct, why := p.char.Name, p.acct, reason
	w.saves.Add(1)
	go func() { // the DB write stays off the world lock, like modOp
		defer w.saves.Done()
		ctx, cancel := context.WithTimeout(context.Background(), saveTimout)
		defer cancel()
		if err := w.deps.Mod.Flag(ctx, name, why); err != nil {
			w.storeFailed(acct, "flag", err)
		}
	}()
}

// chatText trims a chat line to the limit.
func chatText(text string) string {
	r := []rune(text)
	if len(r) > chatMaxRunes {
		r = r[:chatMaxRunes]
	}
	return string(r)
}

func (w *World) chat(p *Player, text string) {
	text = chatText(text)
	if text == "" {
		return
	}
	msg := map[string]any{"t": "chat", "ch": "zone", "from": p.char.Name, "id": p.char.ID, "text": text}
	for _, o := range p.zone.players {
		w.send(o.conn, msg)
	}
}

// gainExp applies EXP; on a level-up it refreshes stats, heals, tells the client and saves.
func (w *World) gainExp(p *Player, amount int64) {
	r := progression.Gain(p.char.Level, p.char.Exp, amount, w.deps.Data)
	p.char.Level, p.char.Exp = r.Level, r.Exp
	p.xpGain += amount
	if r.Leveled == 0 {
		return
	}
	w.trackMax(p, "level", int64(r.Level))
	w.mentorLevelled(p, r.Level-r.Leveled, r.Level)
	p.recalcStats(w.deps.Data)
	p.hp, p.res, p.hpDirty = p.stats.MaxHP, p.stats.MaxRes, true
	w.sendStats(p)
	p.zone.event(p.char.ID, evLevelUp, p.char.Level)
	w.save(p.char.ID, p.progress())
}

func (p *Player) regen(now int64, dt float64) {
	if now-p.lastCombat > regenDelayMs && p.hp < p.stats.MaxHP {
		p.hp = math.Min(p.stats.MaxHP, p.hp+p.stats.MaxHP*regenPctPerSec*dt)
		p.hpDirty = true
	}
}

func sign(v float64) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}

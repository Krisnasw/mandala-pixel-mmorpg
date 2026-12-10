package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// The prologue ({t:"pro", op}): "The Dragon's Fall", a scripted solo story in a private copy of the zone
// p_dragonfall (Emberwatch Ruins). A new character plays it once (the creation screen can skip it on an account
// that already has a character); a finished one can replay it from the journal. The server owns the script:
// it walks the player through the client's stages (proStages, the client's KU), spawns the fights, never lets
// the player die until the scripted fall, and on the end wakes the character in Eldoria (or back where a replay
// began). Progress is life.pro {st, cp, rw, sk}, the client's Qme shape: st "play"|"skip"|"done", cp the stage
// to resume at, rw 1 once the reward was given, sk 1 once the first skill was granted.
// shortcut: the dragon is the generic boss AI (no cone/ground-strike shapes), Dragonbane's Blessing is a stat
// boost (its signature ability is named but not castable), and a replay interrupted by a disconnect resumes
// in Eldoria; port the boss shapes and the blessing's skills if the fight needs to match the real one.

const (
	proZoneID = "p_dragonfall" // the client's Cd
	proQuest  = "main_prologue"

	proReach  = 96.0  // the client's Oce: how close to the sword to take it
	proTalk   = 128.0 // the client's bq: how close to Ser Kael or Mirelle to talk
	proArrive = 64.0  // how close to the courtyard marker counts as arrived

	proTalkMs   = 4_000  // the say text stays this long, then the story moves on
	proHoldMs   = 60_000 // how long the player holds on against the dragon before the finale
	proFinaleMs = 4_500  // the Dragonfall gathers this long, then strikes the player down
	proFallMs   = 7_000  // the player lies fallen this long before waking
	proAllyMs   = 20_000 // Ser Kael's heals are this far apart
	proFirstPct = 0.4    // health the player is left with when told to drink
	proFinalPct = 0.3    // the dragon's health fraction at which the finale starts (its last phase)

	// Dragonbane's Blessing: the class's full power for the dragon fight, as stat multipliers.
	proBlessAtk = 4.0
	proBlessHP  = 3.0
	proBlessDef = 2.0
)

// proStages are the client's KU, in order: the client keys its texts by these names.
const (
	stOpen = iota
	stWalk
	stLoot
	stEquip
	stBasic
	stSkill
	stLock
	stDodge
	stKnight
	stPotion
	stPack
	stBless
	stDragon
	stFinale
	stEnd
)

var proStages = [...]string{"open", "walk", "loot", "equip", "basic", "skill", "lock", "dodge", "knight", "potion",
	"pack", "bless", "dragon", "finale", "end"}

// proSpot is the client's xc: named tile positions of the zone.
var proSpot = map[string][2]int{
	"spawn": {8, 22}, "court": {16, 22}, "sword": {21, 15}, "gate": {28, 22}, "basic": {37, 22}, "dodge": {49, 22},
	"knight": {57, 18}, "pack": {60, 25}, "mage": {67, 22}, "arenaIn": {71, 22}, "dragon": {86, 18}, "ally": {73, 18},
}

// proMark is where the glowing marker stands in each stage; proAt is where a resumed stage puts the player.
var (
	proMark = map[int]string{stWalk: "court", stLoot: "sword", stBasic: "basic", stSkill: "basic", stLock: "basic",
		stDodge: "dodge", stKnight: "knight", stPack: "pack", stBless: "mage", stDragon: "arenaIn"}
	proAt = map[int]string{stOpen: "spawn", stWalk: "spawn", stLoot: "sword", stEquip: "sword", stBasic: "basic",
		stSkill: "basic", stLock: "basic", stDodge: "dodge", stKnight: "knight", stPotion: "knight", stPack: "pack",
		stBless: "mage", stDragon: "arenaIn", stFinale: "arenaIn"}
)

// proFights are the hunts of the early stages. The monsters are the real ones shrunk to what a level 1
// can handle; they give no EXP, gold or loot (the prologue pays in its own rewards).
var proFights = map[int]struct {
	mob string
	n   int
}{stBasic: {"ember_hound", 3}, stSkill: {"ember_hound", 1}, stLock: {"ember_hound", 3}, stDodge: {"ember_hound", 3},
	stPack: {"dragon_whelp", 4}}

var proShrink = map[string][2]float64{"ember_hound": {0.12, 0.1}, "dragon_whelp": {0.1, 0.06}} // health, attack

var (
	errProOut    = errors.New("You are not in the prologue")
	errProNot    = errors.New("Not during the prologue")
	errProFrozen = errors.New("You cannot move")
	errProSword  = errors.New("Walk up to the sword first")
	errProNobody = errors.New("There is nobody here to talk to")
	errProSkip   = errors.New("The prologue can be skipped only by an account that already has another character")
	errProIn     = errors.New("You are already in the prologue")
	errProFinish = errors.New("Finish the prologue first")
	errProWhere  = errors.New("Replay the prologue from the open world, outside a party")
)

// proSave is the saved part, life.pro (the client's Qme).
type proSave struct {
	St string `json:"st"` // play, skip or done
	CP int    `json:"cp"` // stage to resume at
	RW int    `json:"rw"` // 1 once the reward was given
	SK int    `json:"sk,omitempty"`
}

// proRun is one player's private copy of the zone and where the story stands. It lives in memory only.
type proRun struct {
	z       *zone
	p       *Player
	key     string
	stage   int
	at      int64 // when the stage began
	replay  bool
	ret     returnPoint // replay: where to go back to
	of      int         // monsters of the stage's fight
	boss    *monster
	nextID  int64
	sent    string // the last view sent, to send changes only
	talkEnd int64  // the say text is on until then
	holdEnd int64  // the dragon fight: the finale starts then (0 until the dragon wakes)
	allyAt  int64
	kael    bool // Ser Kael has spoken
	fallAt  int64
	endAt   int64
	down    bool
	blessed bool
}

func (pr *proRun) frozen() bool { return pr.stage == stOpen || pr.down }

// left counts the living monsters of the zone.
func (pr *proRun) left() int {
	n := 0
	for _, m := range pr.z.monsters {
		if m.alive() {
			n++
		}
	}
	return n
}

// kill is called when a monster of the zone dies: it stays dead, and gives nothing.
func (pr *proRun) kill(m *monster) { m.respawnAt = math.MaxInt64 }

func proPos(key string) (float64, float64) {
	t := proSpot[key]
	return gamedata.TileCenter(t[0]), gamedata.TileCenter(t[1])
}

func (pr *proRun) near(p *Player, key string, r float64) bool {
	x, y := proPos(key)
	return math.Hypot(p.x-x, p.y-y) <= r
}

// proEntry puts a character whose saved prologue is under way back into its private zone.
func (w *World) proEntry(ch Character) (*zone, float64, float64, bool) {
	var l struct {
		Pro *proSave `json:"pro"`
	}
	if len(ch.Life) == 0 || json.Unmarshal(ch.Life, &l) != nil || l.Pro == nil || l.Pro.St != "play" {
		return nil, 0, 0, false
	}
	stage := min(max(l.Pro.CP, 0), stDragon) // the finale replays from the dragon's start
	pr := w.newPro(ch.ID, stage)
	x, y := proPos(proAt[stage])
	return pr.z, x, y, true
}

func (w *World) newPro(id int64, stage int) *proRun {
	pr := &proRun{stage: stage, key: fmt.Sprintf("%s#%d", proZoneID, id), nextID: monsterIDBase}
	pr.z = newZone(w, w.deps.Data.Zones[proZoneID])
	pr.z.pro = pr
	w.zones[pr.key] = pr.z
	return pr
}

// proAttach is called in Join: a character that entered its private zone starts the story at its stage.
func (w *World) proAttach(p *Player) {
	if pr := p.zone.pro; pr != nil {
		pr.p, p.pr = p, pr
		w.proEnter(pr, pr.stage)
	}
}

// proClose drops a leaving player's private zone; a saved prologue resumes at its stage on the next entry.
func (w *World) proClose(p *Player) {
	if pr := p.pr; pr != nil {
		delete(w.zones, pr.key)
		p.pr = nil
	}
}

// proEnter begins a stage: its monsters, its effects, the saved checkpoint and the new view.
func (w *World) proEnter(pr *proRun, stage int) {
	p, now := pr.p, w.nowMs()
	pr.stage, pr.at, pr.talkEnd = stage, now, 0
	switch stage {
	case stSkill:
		w.proGrantSkill(p)
	case stPotion:
		p.hp, p.hpDirty, p.lastCombat = math.Min(p.hp, p.stats.MaxHP*proFirstPct), true, now
	case stDragon:
		pr.blessed = true
		p.recalcStats(w.deps.Data)
		p.hp, p.res, p.hpDirty = p.stats.MaxHP, p.stats.MaxRes, true
		w.sendStats(p)
		x, y := proPos("dragon")
		pr.boss = pr.spawn(w.deps.Data.Monsters["prologue_dragon"], x, y)
	case stFinale:
		pr.fallAt = now + proFinaleMs
	}
	if f, ok := proFights[stage]; ok {
		x, y := proPos(proMark[stage])
		for range f.n {
			pr.spawn(w.proMob(f.mob), x, y)
		}
		pr.of = pr.left()
	}
	if s := p.life.Pro; s != nil && !pr.replay && s.St == "play" {
		s.CP = stage
		w.save(p.char.ID, p.progress())
	}
	w.proSend(p, "")
}

func (w *World) proMob(id string) *gamedata.Monster {
	s := proShrink[id]
	return w.deps.Data.Monsters[id].Scaled(s[0], s[1], 0, 0, 0)
}

// spawn puts a monster into the zone at a point (nil when the monster is unknown).
func (pr *proRun) spawn(def *gamedata.Monster, x, y float64) *monster {
	if def == nil {
		return nil
	}
	pr.nextID++
	m := &monster{id: pr.nextID, def: def, area: gamedata.SpawnArea{Type: def.ID, Count: 1, TX: int(x) / gamedata.TileSize, TY: int(y) / gamedata.TileSize, R: 2}}
	pr.z.spawn(m)
	pr.z.monsters[m.id] = m
	return m
}

// skillOf is the first skill of the player's class (what "You learned ..." names).
func (w *World) skillOf(p *Player) string {
	for _, d := range w.deps.Data.Skills.Classes[p.char.Job] {
		if d.Type == "active" {
			return d.ID
		}
	}
	return ""
}

func (w *World) proGrantSkill(p *Player) {
	id := w.skillOf(p)
	if id == "" || p.build.Skills[id] > 0 {
		return
	}
	skill.Learn(&p.build, id)
	if s := p.life.Pro; s != nil {
		s.SK = 1
	}
	w.sendBuild(p)
}

// proView is the client's hud.pro.
func (w *World) proView(pr *proRun, now int64) map[string]any {
	p := pr.p
	v := map[string]any{"i": pr.stage, "n": len(proStages), "s": proStages[pr.stage], "sk": w.skillOf(p)}
	if path := w.pathOf(p.char.Job); path != "" {
		v["sig"] = path
	}
	if pr.talkEnd != 0 {
		v["talk"] = true
	}
	if _, ok := proFights[pr.stage]; ok {
		v["of"], v["k"] = pr.of, pr.of-pr.left()
	}
	if key, ok := proMark[pr.stage]; ok {
		v["mx"], v["my"] = proPos(key)
	}
	if pr.blessed {
		v["b"] = true
	}
	if pr.stage == stDragon && pr.holdEnd != 0 {
		v["f"] = max(0, (pr.holdEnd-now+999)/1000)
	}
	if pr.replay {
		v["rp"] = true
	}
	if pr.down {
		v["down"] = true
	}
	return v
}

// pathOf is the signature (ultimate) ability of the class's first ascension path.
func (w *World) pathOf(job string) string {
	for _, a := range w.deps.Data.Abilities.Asc.Paths {
		if a.Job == job {
			return a.Ult
		}
	}
	return ""
}

// proSend sends the view when it changed (or always with an event).
func (w *World) proSend(p *Player, ev string) {
	pr := p.pr
	v := w.proView(pr, w.nowMs())
	if s := fmt.Sprint(v); ev == "" && s == pr.sent {
		return
	} else {
		pr.sent = s
	}
	msg := map[string]any{"t": "pro", "v": v}
	if ev != "" {
		msg["ev"] = ev
	}
	w.send(p.conn, msg)
}

// advance moves the story to the next stage.
func (w *World) proNext(pr *proRun) { w.proEnter(pr, pr.stage+1) }

// proOp handles {t:"pro", op}: replay, seen, take, talk.
func (w *World) proOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "replay":
		err = w.proReplay(p)
	case "seen":
		if p.pr == nil {
			err = errProOut
		} else if p.pr.stage == stOpen {
			w.proNext(p.pr)
		}
	case "take":
		err = w.proTake(p)
	case "talk":
		err = w.proTalkTo(p)
	}
	if err != nil {
		w.refuse(p, err)
	}
}

func (w *World) proTake(p *Player) error {
	pr := p.pr
	switch {
	case pr == nil:
		return errProOut
	case pr.stage != stLoot:
		return nil
	case !pr.near(p, "sword", proReach):
		return errProSword
	}
	if _, worn := p.bag.Eq["weapon"]; !worn && !pr.replay { // a replay gives nothing
		wp, ok, _ := w.deps.Data.Items.StarterKit(p.char.Job, p.weapon(w.deps.Data.Items))
		if ok {
			wp.UID = newUID()
			if _, lost := w.deps.Data.Items.Add(&p.bag, []item.Item{wp}, newUID); lost > 0 {
				return item.ErrBagFull
			}
			w.sendInv(p)
		}
	}
	w.proNext(pr)
	return nil
}

func (w *World) proTalkTo(p *Player) error {
	pr := p.pr
	if pr == nil {
		return errProOut
	}
	who := map[int]string{stKnight: "knight", stBless: "mage"}[pr.stage]
	if who == "" || !pr.near(p, who, proTalk) {
		return errProNobody
	}
	if pr.talkEnd != 0 {
		return nil
	}
	if pr.stage == stKnight && !pr.replay {
		_, _, pots := w.deps.Data.Items.StarterKit(p.char.Job, 0)
		pots.UID = newUID()
		if _, lost := w.deps.Data.Items.Add(&p.bag, []item.Item{pots}, newUID); lost > 0 {
			return item.ErrBagFull
		}
		w.sendInv(p)
	}
	pr.talkEnd = w.nowMs() + proTalkMs
	w.proSend(p, "")
	return nil
}

// proReplay starts the story again for a character in the open world.
func (w *World) proReplay(p *Player) error {
	switch {
	case p.pr != nil:
		return errProIn
	case !p.alive():
		return errDead
	case w.partyOf(p) != nil || p.run != nil || p.arena || p.duel != nil || p.trade != nil || p.zone.home != 0 ||
		p.zone.def.Depth != nil || p.zone.def.Kind == "dungeon":
		return errProWhere
	case p.inCombat(w.nowMs()):
		return errInCombat
	}
	pr := w.newPro(p.char.ID, stOpen)
	pr.replay, pr.ret, pr.p, p.pr = true, returnPoint{zone: p.zone.def.ID, x: p.x, y: p.y}, p, pr
	w.proEnter(pr, stOpen) // the view goes first: the client builds the zone's people from it on arrival
	x, y := proPos("spawn")
	w.transferTo(p, pr.z, x, y)
	return nil
}

// proGuard refuses what the story does not allow; true when it did.
func (w *World) proGuard(p *Player, in Input) bool {
	var err error
	switch in.T {
	case "in":
		if p.pr.frozen() {
			p.ack = max(p.ack, in.S)
			err = errProFrozen
		}
	case "party", "trade", "eco", "dng", "guild", "pvp", "rank", "depth", "mentor", "afk", "mail", "shop", "raid", "rift", "drift", "finder", "comp":
		err = errProNot
	case "obj":
		if in.Op == "tp" || in.Op == "recall" {
			err = errProFinish
		}
	}
	if err != nil {
		w.refuse(p, err)
	}
	return err != nil
}

// tickPro runs the stages of every player in the prologue.
func (w *World) tickPro(now int64) {
	for _, p := range w.players {
		if pr := p.pr; pr != nil {
			w.proTick(p, pr, now)
		}
	}
}

func (w *World) proTick(p *Player, pr *proRun, now int64) {
	switch pr.stage {
	case stWalk:
		if pr.near(p, "court", proArrive) {
			w.proNext(pr)
		}
	case stEquip:
		if _, ok := p.bag.Eq["weapon"]; ok {
			w.proNext(pr)
		}
	case stBasic, stLock, stDodge, stPack:
		if pr.left() == 0 {
			w.proNext(pr)
		}
	case stSkill: // any cast puts a skill on cooldown
		for _, t := range p.cdReady {
			if t > pr.at {
				w.proNext(pr)
				break
			}
		}
	case stPotion:
		if p.potionReadyAt > pr.at {
			w.proNext(pr)
		}
	case stKnight, stBless:
		if pr.talkEnd != 0 && now >= pr.talkEnd {
			w.proNext(pr)
		}
	case stDragon:
		w.proDragon(p, pr, now)
	case stFinale:
		switch {
		case !pr.down && now >= pr.fallAt:
			pr.down, pr.endAt = true, now+proFallMs
			p.attacking, p.target = false, 0
			w.proSend(p, "fall")
		case pr.down && now >= pr.endAt:
			w.proFinish(p)
			return
		}
	}
	if p.pr == pr {
		w.proSend(p, "")
	}
}

func (w *World) proDragon(p *Player, pr *proRun, now int64) {
	b := pr.boss
	if b != nil && pr.holdEnd == 0 && b.state == chase {
		pr.holdEnd = now + proHoldMs
	}
	if b == nil || !b.alive() || float64(b.hp) <= float64(b.def.HP)*proFinalPct || (pr.holdEnd != 0 && now >= pr.holdEnd) {
		w.proEnter(pr, stFinale)
		return
	}
	if p.hp < p.stats.MaxHP*0.3 && now >= pr.allyAt { // Ser Kael keeps the player standing
		pr.allyAt = now + proAllyMs
		p.hp, p.hpDirty = p.stats.MaxHP*0.7, true
		if !pr.kael {
			pr.kael = true
			w.sys(p, "", `Ser Kael: "Stay out of the red! I will keep you standing!"`)
		}
		w.proSend(p, "ally")
	}
}

// proFinish ends the story: the reward (once), then the wake in Eldoria, or back where a replay began.
func (w *World) proFinish(p *Player) {
	pr := p.pr
	pr.blessed = false
	to, x, y := StartZone, 0.0, 0.0
	if pr.replay {
		to, x, y = pr.ret.zone, pr.ret.x, pr.ret.y
	} else {
		z := w.deps.Data.Zones[StartZone]
		x, y = gamedata.TileCenter(z.Spawn.TX), gamedata.TileCenter(z.Spawn.TY)
	}
	if s := p.life.Pro; s != nil && !pr.replay {
		s.St, s.CP = "done", stEnd
	}
	rewarded := false
	if s := p.life.Pro; s == nil || s.RW == 0 {
		w.proRewards(p)
		rewarded = true
		if s == nil {
			p.life.Pro = &proSave{St: "done", CP: stEnd}
		}
		p.life.Pro.RW = 1
	}
	p.recalcStats(w.deps.Data)
	p.hp, p.res, p.hpDirty = p.stats.MaxHP, p.stats.MaxRes, true
	p.pr, p.zone.pro = nil, nil
	w.transfer(p, to, x, y)
	delete(w.zones, pr.key)
	msg := map[string]any{"t": "pro", "v": nil, "ev": "wake"}
	w.send(p.conn, msg)
	if rewarded {
		w.sendLife(p)
	}
	w.save(p.char.ID, p.progress())
}

// proRewards is the Dragon's Fall: the Dragon Witness counter and the main quest that follows.
func (w *World) proRewards(p *Player) {
	w.track(p, "prologue", 1)
	w.sys(p, "questdone", "Reward: the Dragon's Fall")
	r, now := w.deps.Data.Quests, w.nowMs()
	if q := r.Def(proQuest); q != nil && r.CanAccept(q, p.quests, p.char.Level, p.rep, now, p.char.Job) == "" {
		r.Accept(&p.quests, q, now)
		w.sys(p, "quest", "New main quest: "+q.Name+".")
		w.sendQuests(p)
	}
}

// proJoinReward gives a skipped prologue's reward the first time the character enters the world.
func (w *World) proJoinReward(p *Player) {
	if s := p.life.Pro; s != nil && s.St == "skip" && s.RW == 0 {
		s.RW = 1
		w.proRewards(p)
		w.sendLife(p)
		w.save(p.char.ID, p.progress())
	}
}

// applyPro adds Dragonbane's Blessing to freshly computed stats.
func (p *Player) applyPro() {
	if p.pr == nil || !p.pr.blessed {
		return
	}
	p.stats.Atk *= proBlessAtk
	p.stats.Matk *= proBlessAtk
	p.stats.MaxHP *= proBlessHP
	p.stats.Def *= proBlessDef
	p.stats.Mdef *= proBlessDef
}

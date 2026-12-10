package world

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// Raids ({t:"raid", op: list | open | join | leave | start}). At the Raid Herald a player opens a raid group
// (or joins one, up to RAID_MAX) and its leader starts it: everyone goes into a private copy of the raid zone,
// which is a dungeon run (dungeon.go) with two waves of guards and then the raid boss of the week. The group
// lives in memory only (a started raid is saved: persist.go). Each raider's first win of a UTC day pays (rw.rd, the client's q0); later wins give nothing.
// shortcut: the raid is not tied to the Herald's spot, wave guards are our pick (the client names none), a
// boss without the 15 min enrage mechanic just ends the run when the time is up, flying mounts, Divine pets,
// the raid ladder and the guild raid ladder (graid) are not given or counted; add with those systems.

var (
	errRaidGroup  = errors.New("You are already in a raid group")
	errRaidNone   = errors.New("No such raid group")
	errRaidFull   = errors.New("The raid group is full")
	errRaidLeader = errors.New("Only the group leader starts the raid")
	errRaidBusy   = errors.New("Finish what you are doing first")
	errRaidNoGrp  = errors.New("You have no raid group")
)

const (
	raidWeekMs   = 7 * 86_400_000 // the client's Lp: the boss changes every Thursday 00:00 UTC
	raidLimitMs  = 15 * 60_000    // the raid bosses' enrageMs: a raid not won by then is lost
	raidDailyMax = 1              // the client's q0: rewarded clears per UTC day
)

// raidGuards are the wave monsters of each raid, of about the boss's level (the client does not name them).
var raidGuards = map[string]string{"raid_shadow": "astral_stalker", "raid_briar": "briar_hornet",
	"raid_tyrant": "banner_wraith", "raid_unmaker": "void_reaver"}

// raidRooms are where the waves and the boss stand in the raid zone: two halls and the throne room.
var raidRooms = []gamedata.Room{
	{X: 22, Y: 13, W: 22, H: 22, CX: 33, CY: 24},
	{X: 82, Y: 13, W: 22, H: 22, CX: 93, CY: 24},
	{X: 120, Y: 9, W: 26, H: 26, CX: 133, CY: 22},
}

type raidLobby struct {
	id      int64
	leader  int64
	members []int64
}

type raidState struct {
	boss  string
	level int // the raid's level: loot and the Divine roll follow it
	won   bool
}

// raidHPScale is the client's raidHpScale: the boss's health for n raiders.
func raidHPScale(n int) float64 { return 0.4 + 0.12*float64(max(1, n)) }

// raidWaveSize is the client's raidWave: guards in wave i (1-based) for n raiders.
func raidWaveSize(i, n int) int { return 3 + i*2 + n/3 }

// raidBossOfWeek is the client's Lp: the boss of the week, by UTC weeks since the epoch.
func (w *World) raidBossOfWeek(now int64) string {
	b := w.deps.Data.Raid.Bosses
	if len(b) == 0 {
		return ""
	}
	return b[int(now/raidWeekMs)%len(b)].Boss
}

func (w *World) raidOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "list":
		w.sendRaidLobbies(p)
	case "open":
		err = w.raidOpen(p)
	case "join":
		err = w.raidJoin(p, in.ID)
	case "leave":
		if p.run != nil && p.run.raid != nil {
			w.leaveRun(p)
		} else if w.raidLeave(p) {
			w.sendRaidLobbies(p)
		}
	case "start":
		err = w.raidStart(p)
	default:
		err = errNotYet
	}
	if err != nil {
		w.refuse(p, err)
	}
}

func (w *World) raidLobbyOf(p *Player) *raidLobby {
	for _, l := range w.raids {
		if slices.Contains(l.members, p.char.ID) {
			return l
		}
	}
	return nil
}

func (w *World) raidCanJoin(p *Player) error {
	switch {
	case p.char.Level < w.deps.Data.Raid.Level:
		return fmt.Errorf("Requires level %d", w.deps.Data.Raid.Level)
	case w.raidLobbyOf(p) != nil:
		return errRaidGroup
	case p.run != nil:
		return errInDungeon
	case p.arena || p.duel != nil || p.zone.home != 0:
		return errRaidBusy
	}
	return nil
}

func (w *World) raidOpen(p *Player) error {
	if err := w.raidCanJoin(p); err != nil {
		return err
	}
	w.raidSeq++
	l := &raidLobby{id: w.raidSeq, leader: p.char.ID, members: []int64{p.char.ID}}
	w.raids[l.id] = l
	w.raidShow(l, p)
	return nil
}

func (w *World) raidJoin(p *Player, id int64) error {
	l := w.raids[id]
	if l == nil {
		return errRaidNone
	}
	if err := w.raidCanJoin(p); err != nil {
		return err
	}
	if len(l.members) >= w.deps.Data.Raid.Max {
		return errRaidFull
	}
	l.members = append(l.members, p.char.ID)
	w.raidShow(l, p)
	return nil
}

// raidLeave takes a player out of its group (the next member leads; an empty group is gone) and reports whether
// it was in one.
func (w *World) raidLeave(p *Player) bool {
	l := w.raidLobbyOf(p)
	if l == nil {
		return false
	}
	l.members = slices.DeleteFunc(l.members, func(id int64) bool { return id == p.char.ID })
	if len(l.members) == 0 {
		delete(w.raids, l.id)
		return true
	}
	if l.leader == p.char.ID {
		l.leader = l.members[0]
	}
	w.raidShow(l)
	return true
}

// raidShow sends the group list to the group's members and to extra.
func (w *World) raidShow(l *raidLobby, extra ...*Player) {
	for _, id := range l.members {
		if o := w.players[id]; o != nil && !slices.Contains(extra, o) {
			extra = append(extra, o)
		}
	}
	for _, o := range extra {
		w.sendRaidLobbies(o)
	}
}

// sendRaidLobbies is the client's hud.raidLobbies: every open group, its leader, members and average level.
func (w *World) sendRaidLobbies(p *Player) {
	list := []map[string]any{}
	for _, id := range sortedKeys(w.raids) {
		l := w.raids[id]
		names, sum := []string{}, 0
		for _, mid := range l.members {
			if o := w.players[mid]; o != nil {
				names, sum = append(names, o.char.Name), sum+o.char.Level
			}
		}
		if len(names) == 0 {
			continue
		}
		leader := ""
		if o := w.players[l.leader]; o != nil {
			leader = o.char.Name
		}
		list = append(list, map[string]any{"id": l.id, "leader": leader, "members": names, "avg": sum / len(names)})
	}
	w.send(p.conn, map[string]any{"t": "raidlobby", "list": list})
}

func sortedKeys[V any](m map[int64]V) []int64 {
	keys := make([]int64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func (w *World) raidStart(p *Player) error {
	l := w.raidLobbyOf(p)
	switch {
	case l == nil:
		return errRaidNoGrp
	case l.leader != p.char.ID:
		return errRaidLeader
	}
	var going []*Player
	for _, id := range l.members {
		if o := w.players[id]; o != nil && o.run == nil && !o.arena && o.duel == nil {
			going = append(going, o)
		}
	}
	if len(going) < max(1, w.deps.Data.Raid.Min) {
		return errRaidBusy
	}
	boss := w.raidBossOfWeek(w.nowMs())
	def, zdef := w.raidDef(boss, len(going))
	if def == nil {
		return errNotYet
	}
	delete(w.raids, l.id)
	r := w.newRun(def, &gamedata.DungeonMap{Rooms: raidRooms}, zdef, "normal", len(going), 0)
	r.raid = &raidState{boss: boss, level: def.Level}
	w.spawnStage(r, 0)
	for _, o := range going {
		w.enterRun(r, o)
	}
	for _, id := range l.members { // those who could not go are told the group is gone
		if o := w.players[id]; o != nil && o.run == nil {
			w.sendRaidLobbies(o)
		}
	}
	return nil
}

// raidDef is the run definition of a raid against boss for n raiders (also used to reopen a saved one); nil
// when the data lacks the boss, its guards or the zone.
func (w *World) raidDef(boss string, n int) (*gamedata.Dungeon, *gamedata.Zone) {
	rd, bm := &w.deps.Data.Raid, w.deps.Data.Monsters[boss]
	guard, zdef := w.deps.Data.Monsters[raidGuards[boss]], w.deps.Data.Zones[rd.Zone]
	if bm == nil || guard == nil || zdef == nil {
		return nil, nil
	}
	stage := func(name string, room int, mob string, count int) gamedata.Stage {
		return gamedata.Stage{Name: name, Room: room, Spawns: []gamedata.StageSpawn{{Type: mob, Count: count}}}
	}
	return &gamedata.Dungeon{ID: "raid", Name: zdef.Name, Zone: rd.Zone, Level: max(bm.Level, zdef.Level[0]), MinLevel: rd.Level, Boss: boss,
		Stages: []gamedata.Stage{stage("Wave 1", 0, guard.ID, raidWaveSize(1, n)), stage("Wave 2", 1, guard.ID, raidWaveSize(2, n)),
			stage(bm.Name, 2, boss, 1)}}, zdef
}

// raidKill moves the raid on when a stage is clear: the second wave, then the boss at once, then the win.
func (w *World) raidKill(r *dungeonRun) {
	if r.state != "active" || r.left() > 0 {
		return
	}
	switch {
	case r.stage < r.last()-1:
		r.stage++
		w.spawnStage(r, r.stage)
	case r.stage == r.last()-1:
		r.stage, r.final = r.stage+1, true
		w.spawnStage(r, r.stage)
	case r.final:
		r.state, r.clearedAt, r.raid.won = "cleared", w.nowMs(), true
		for _, p := range r.z.players {
			w.raidReward(r, p)
		}
	}
	w.sendRun(r)
}

// raidTick ends a raid nobody won within the limit.
func (w *World) raidTick(r *dungeonRun, now int64) {
	if r.state == "active" && now-r.startedAt >= raidLimitMs {
		r.state, r.clearedAt = "cleared", now
		for _, p := range r.z.players {
			w.sys(p, "", "The raid has fallen")
		}
		w.sendRun(r)
	}
}

// raidReward pays one raider of a won raid, once per UTC day: two boss drops, scrolls, armament materials, a
// chance of a sigil and the Divine piece of the raider's class.
func (w *World) raidReward(r *dungeonRun, p *Player) {
	w.rwRoll(p)
	if p.life.RW.RD >= raidDailyMax {
		w.sys(p, "", "No raid reward left today")
		return
	}
	p.life.RW.RD++
	boss := w.deps.Data.Monsters[r.raid.boss]
	lv, gold, drop := r.raid.level, 1.0, 1.0
	if boss != nil {
		gold, drop = boss.Rates()
	}
	w.giveLoot(p, lv, true, drop, gold)
	w.giveLoot(p, lv, true, drop, 0) // "two boss items"; the gold is paid once
	w.bossScrolls(p, "world", lv)
	w.cosDrop(p, r.raid.boss)
	w.giveDrops(p, item.ArmDrops(w.deps.Rand, "armageddon", lv))
	w.sigilDrop(p, lv)
	if w.deps.Rand.Float64() < w.deps.Data.Items.DivineChance { // DIVINE_RAID_CHANCE
		if it, ok := w.deps.Data.Items.RollDivine(w.deps.Rand, p.char.Job, lv); ok {
			w.giveDrops(p, []item.Item{it})
			w.sys(p, "", "A Divine piece dropped from the raid")
		}
	}
	w.ladderScore(p.char.ID, "raid", 1)
	w.seasonGain(p, "raid") // saves the progress and resends the life object with the new rd
}

// sendRaid is the client's hud.raid: raiders, stage (0 starting, 1-2 waves, 3 boss), state and guards left.
func (w *World) sendRaid(r *dungeonRun) {
	state := "active"
	switch {
	case r.raid.won:
		state = "won"
	case r.state == "cleared":
		state = "over"
	}
	msg := map[string]any{"t": "raid", "run": map[string]any{"players": len(r.z.players), "stage": r.stage + 1,
		"state": state, "left": r.left()}}
	for _, p := range r.z.players {
		w.send(p.conn, msg)
	}
}

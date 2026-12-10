package world

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// The party finder ({t:"finder"}): a dungeon queue, a list of parties forming for world bosses and
// activities, and party merging (partyOp "merge"). The queue and the listings live in memory.
// shortcut: queues, listings and merge asks are lost on a restart; upgrade with parties themselves.

const (
	finderSize   = 4      // the client's finder.help n: a full group
	finderWaitMs = 20_000 // the client's finder.help s: two or more go after this long
	finderMinLvl = 10     // the client's finder panel locks every dungeon below level 10
	actPrefix    = "act:" // the client's xse: an activity listing's boss key
	mergeAskMs   = inviteMs
)

var (
	errFinderParty = errors.New("You are in a party: go to the gate together instead")
	errFinderRun   = errors.New("Leave your dungeon first")
	errNoBossList  = errors.New("No such boss")
	errNoListing   = errors.New("That party is no longer forming")
	errLeaveFirst  = errors.New("Leave your party first")
	errOtherGuild  = errors.New("Only members of the leader's guild can join")
	errNeedGuild   = errors.New("Join a guild to list for a Guild Siege")
	errNoMerge     = errors.New("That player has no party")
	errMergeGone   = errors.New("Nobody is asking to merge")
)

// finderAct is a Party Finder activity (the client's h8).
type finderAct struct {
	id    string
	level int
	guild bool
}

// finderActs lists the activities in the client's order; the levels are its constants (Sp, Jb, Y0, ek);
// the world boss and Depths levels come from the data (see actLevel).
var finderActs = []finderAct{{"daily_rift", 15, false}, {"endless_rift", 20, false}, {"world_boss", 0, false},
	{"guild_siege", 30, true}, {"depths", 0, false}, {"raid", 60, false}}

func (w *World) actLevel(a finderAct) int {
	switch a.id {
	case "world_boss":
		lv := math.MaxInt
		for _, b := range w.deps.Data.WorldBosses.List {
			if m := w.deps.Data.Monsters[b.Type]; m != nil {
				lv = min(lv, m.Level)
			}
		}
		return lv
	case "depths": // the lowest host zone of a Depths map
		lv := math.MaxInt
		for _, z := range w.deps.Data.Zones {
			if z.Depth != nil {
				if h := w.deps.Data.Zones[z.Depth.Host]; h != nil && len(h.Level) > 0 {
					lv = min(lv, h.Level[0])
				}
			}
		}
		return lv
	}
	return a.level
}

func (w *World) actOf(boss string) *finderAct {
	id, ok := strings.CutPrefix(boss, actPrefix)
	if !ok {
		return nil
	}
	for i := range finderActs {
		if finderActs[i].id == id {
			return &finderActs[i]
		}
	}
	return nil
}

type finderEntry struct {
	dungeon, diff string
	since         int64
}

type mergeAsk struct {
	from  int64 // the asking party's leader (or a lone player)
	until int64
}

// finderOp handles {t:"finder", op, dungeon, diff, boss, id}.
func (w *World) finderOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "state":
		w.sendFinder(p)
	case "join":
		err = w.finderJoin(p, in.Dungeon, in.Diff)
	case "leave":
		w.finderLeave(p)
	case "wbstate":
		w.sendWbFind(p)
	case "wblist":
		err = w.wbList(p, in.Boss)
	case "wbunlist":
		if _, ok := w.wbl[p.char.ID]; ok {
			delete(w.wbl, p.char.ID)
			w.sendWbFind(p)
		}
	case "wbjoin":
		err = w.wbJoin(p, in.ID)
	default:
		err = errNotYet
	}
	if err != nil {
		w.refuse(p, err)
	}
}

// finderCounts is how many wait for each "dungeon:diff".
func (w *World) finderCounts() map[string]int {
	c := map[string]int{}
	for _, e := range w.fq {
		c[e.dungeon+":"+e.diff]++
	}
	return c
}

func (w *World) sendFinder(p *Player) {
	var q any
	if e, ok := w.fq[p.char.ID]; ok {
		q = map[string]any{"dungeon": e.dungeon, "diff": e.diff, "since": e.since}
	}
	w.send(p.conn, map[string]any{"t": "finder", "q": q, "counts": w.finderCounts()})
}

// sendFinderAll refreshes the counts of everyone waiting, and of p.
func (w *World) sendFinderAll(p *Player) {
	w.sendFinder(p)
	for id := range w.fq {
		if o := w.players[id]; o != nil && o != p {
			w.sendFinder(o)
		}
	}
}

func (w *World) finderJoin(p *Player, dungeon, diff string) error {
	ds := w.deps.Data.Dungeons
	var dg *gamedata.Dungeon
	if ds != nil {
		dg = ds.List[dungeon]
	}
	if diff == "" {
		diff = "normal"
	}
	switch {
	case dg == nil:
		return errNoDungeon
	case p.party != 0:
		return errFinderParty
	case p.run != nil:
		return errFinderRun
	case p.char.Level < max(finderMinLvl, dg.MinLevel):
		return fmt.Errorf("Requires level %d", max(finderMinLvl, dg.MinLevel))
	case !slices.Contains(ds.Difficulties(dg), diff):
		return errDungeonDiff
	case diff == "armageddon" && p.char.Level < ds.ArmageddonLevel:
		return fmt.Errorf("Armageddon requires level %d", ds.ArmageddonLevel)
	}
	if _, _, ok := w.deps.Data.GateOf(dg.ID); !ok { // the client queues only dungeons that have a gate
		return errNoDungeon
	}
	delete(w.wbl, p.char.ID)
	w.fq[p.char.ID] = finderEntry{dungeon: dg.ID, diff: diff, since: w.nowMs()}
	w.sendFinderAll(p)
	return nil
}

func (w *World) finderLeave(p *Player) {
	if _, ok := w.fq[p.char.ID]; ok {
		delete(w.fq, p.char.ID)
		w.sendFinderAll(p)
	}
}

// tickFinder forms groups: finderSize waiting for one dungeon and difficulty go at once; two or more go
// once the oldest has waited finderWaitMs. Entries that stopped being valid (a party, a run) are dropped.
func (w *World) tickFinder(now int64) {
	if len(w.fq) == 0 {
		return
	}
	waiting := map[string][]*Player{}
	for id, e := range w.fq {
		p := w.players[id]
		if p == nil || p.party != 0 || p.run != nil {
			delete(w.fq, id)
			continue
		}
		k := e.dungeon + ":" + e.diff
		waiting[k] = append(waiting[k], p)
	}
	for _, list := range waiting {
		slices.SortFunc(list, func(a, b *Player) int { return int(w.fq[a.char.ID].since - w.fq[b.char.ID].since) })
		size := min(finderSize, w.deps.Data.Dungeons.MaxPlayers)
		for len(list) >= 2 && (len(list) >= size || now-w.fq[list[0].char.ID].since >= finderWaitMs) {
			group := list[:min(size, len(list))]
			list = list[len(group):]
			e := w.fq[group[0].char.ID]
			for _, p := range group {
				delete(w.fq, p.char.ID)
			}
			pt := w.newParty(group...)
			w.startRun(w.deps.Data.Dungeons.List[e.dungeon], e.diff, group, pt.id)
			for _, p := range group {
				w.sendFinder(p)
			}
		}
	}
}

// newParty founds a party from players with no party; the first leads.
func (w *World) newParty(players ...*Player) *party {
	w.partySeq++
	pt := &party{id: w.partySeq, leader: players[0].char.ID, loot: partyLootModes[0]}
	for _, p := range players {
		pt.members = append(pt.members, p.char.ID)
		p.party = pt.id
	}
	w.parties[pt.id] = pt
	w.sendParty(pt)
	return pt
}

// ---- world boss and activity listings ----

// wbParty is a listing leader's party size (1 when they have none).
func (w *World) partySize(p *Player) int {
	if pt := w.partyOf(p); pt != nil {
		return len(pt.members)
	}
	return 1
}

func (w *World) wbList(p *Player, boss string) error {
	pt := w.partyOf(p)
	act := w.actOf(boss)
	switch {
	case pt != nil && pt.leader != p.char.ID:
		return errNotLeader
	case pt != nil && len(pt.members) >= partyMax:
		return errPartyFull
	case act != nil && p.char.Level < w.actLevel(*act):
		return fmt.Errorf("Requires level %d", w.actLevel(*act))
	case act != nil && act.guild && w.guildOf(p) == nil:
		return errNeedGuild
	case act == nil && !w.isWorldBoss(boss):
		return errNoBossList
	}
	delete(w.fq, p.char.ID)
	w.wbl[p.char.ID] = boss
	w.sendWbFind(p)
	return nil
}

func (w *World) isWorldBoss(t string) bool {
	for _, b := range w.deps.Data.WorldBosses.List {
		if b.Type == t {
			return true
		}
	}
	return false
}

// wbListings drops listings whose leader left or no longer leads, and returns the rest as the client's
// wbfind rows.
func (w *World) wbListings() []map[string]any {
	ids := make([]int64, 0, len(w.wbl))
	for id := range w.wbl {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := []map[string]any{}
	for _, id := range ids {
		ld := w.players[id]
		pt := (*party)(nil)
		if ld != nil {
			pt = w.partyOf(ld)
		}
		if ld == nil || (pt != nil && pt.leader != id) {
			delete(w.wbl, id)
			continue
		}
		members := []*Player{ld}
		if pt != nil {
			members = members[:0]
			for _, mid := range pt.members {
				if o := w.players[mid]; o != nil {
					members = append(members, o)
				}
			}
		}
		rows := make([]map[string]any, 0, len(members))
		for _, o := range members {
			rows = append(rows, map[string]any{"id": o.char.ID, "name": o.char.Name, "level": o.char.Level,
				"job": o.char.Job, "stage": max(1, o.char.Stage), "path": o.asc.Path})
		}
		out = append(out, map[string]any{"id": id, "leader": ld.char.Name, "boss": w.wbl[id], "members": rows})
	}
	return out
}

func (w *World) sendWbFind(p *Player) {
	list := w.wbListings()
	var mine any
	for _, l := range list {
		id := l["id"].(int64)
		if o := w.players[id]; id == p.char.ID || (o != nil && o.party != 0 && o.party == p.party) {
			mine = l["boss"]
		}
	}
	w.send(p.conn, map[string]any{"t": "wbfind", "list": list, "mine": mine})
}

func (w *World) wbJoin(p *Player, id int64) error {
	boss, ok := w.wbl[id]
	ld := w.players[id]
	if !ok || ld == nil {
		return errNoListing
	}
	act := w.actOf(boss)
	switch {
	case p.party != 0:
		return errLeaveFirst
	case ld == p:
		return errNoListing
	case act != nil && p.char.Level < w.actLevel(*act):
		return fmt.Errorf("Requires level %d", w.actLevel(*act))
	case act != nil && act.guild && (w.guildOf(p) == nil || w.guildOf(p) != w.guildOf(ld)):
		return errOtherGuild
	}
	pt := w.partyOf(ld)
	switch {
	case pt != nil && pt.leader != id:
		delete(w.wbl, id)
		return errNoListing
	case w.partySize(ld) >= partyMax:
		return errPartyFull
	}
	if pt == nil {
		pt = w.newParty(ld)
	}
	delete(w.fq, p.char.ID)
	delete(w.invites, p.char.ID)
	pt.members = append(pt.members, p.char.ID)
	p.party = pt.id
	w.sendParty(pt)
	w.sendWbFind(p)
	w.sendWbFind(ld)
	return nil
}

// ---- merging ----

// partyMerge asks the leader of o's party to take p's party in (p leads it, or is alone).
func (w *World) partyMerge(p *Player, target int64) error {
	o := w.players[target]
	pt, ot := w.partyOf(p), (*party)(nil)
	if o != nil {
		ot = w.partyOf(o)
	}
	switch {
	case o == nil:
		return errNoPlayer
	case ot == nil:
		return errNoMerge
	case pt != nil && pt == ot:
		return errInParty
	case pt != nil && pt.leader != p.char.ID:
		return errNotLeader
	case w.partySize(p)+len(ot.members) > partyMax:
		return fmt.Errorf("Together you would be %d; a party holds at most %d", w.partySize(p)+len(ot.members), partyMax)
	case p.hostile() || o.hostile():
		return errors.New("Not while one of you is fighting another player")
	}
	ld := w.players[ot.leader]
	if ld == nil {
		return errNoPlayer
	}
	w.merges[ld.char.ID] = mergeAsk{from: p.char.ID, until: w.nowMs() + mergeAskMs}
	w.send(ld.conn, map[string]any{"t": "pmerge", "from": p.char.Name, "id": p.char.ID, "n": w.partySize(p), "ms": mergeAskMs})
	w.sys(p, "", "Asked "+ld.char.Name+" to merge parties")
	return nil
}

// partyMergeAnswer is the target leader's answer ("mergeyes" or "mergeno"): on yes everyone of the
// asking party joins this one and the leader stays.
func (w *World) partyMergeAnswer(p *Player, yes bool) error {
	ask, ok := w.merges[p.char.ID]
	delete(w.merges, p.char.ID)
	if !ok || w.nowMs() > ask.until {
		return errMergeGone
	}
	from := w.players[ask.from]
	if !yes {
		if from != nil {
			w.sys(from, "", p.char.Name+" declined to merge parties")
		}
		return nil
	}
	pt := w.partyOf(p)
	switch {
	case from == nil:
		return errNoPlayer
	case pt == nil || pt.leader != p.char.ID:
		return errNotLeader
	}
	ft := w.partyOf(from)
	if ft != nil && ft.leader != from.char.ID {
		return errNoMerge
	}
	n := w.partySize(from)
	if len(pt.members)+n > partyMax {
		return fmt.Errorf("Together you would be %d; a party holds at most %d", len(pt.members)+n, partyMax)
	}
	moving := []int64{from.char.ID}
	if ft != nil {
		moving = slices.Clone(ft.members)
		delete(w.parties, ft.id)
		delete(w.ready, ft.id)
		if pt.names == nil {
			pt.names = map[int64]string{}
		}
		maps.Copy(pt.names, ft.names)
	}
	for _, id := range moving {
		pt.members = append(pt.members, id)
		if o := w.players[id]; o != nil {
			o.party = pt.id
			delete(w.fq, id)
		}
	}
	delete(w.wbl, from.char.ID)
	w.sendParty(pt)
	return nil
}

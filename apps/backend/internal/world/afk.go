package world

import (
	"errors"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/progression"
)

// Auto AFK ({t:"afk", op:"info"|"start"}): the player leaves while the character keeps hunting where it stands,
// for a daily budget of time (resets 00:00 UTC). The server does not simulate a hunter. It settles the time
// away when the character is next entered: kills at a fixed pace from the zone's own spawn table, with their
// EXP, gold and drops rolled by the normal loot rules, then reports it as {t:"afk", sum}.
// shortcut: the budget, the pace and the settling at login are the backend's own (the real rules are
// server-side and unknown); nobody else sees the character as away and it cannot be attacked, and
// "Stop" on the character screen does nothing (the next login ends it).

const (
	afkCapSecs  = 4 * 3600 // time away per UTC day
	afkKillSecs = 10       // one kill per this many seconds
	afkLootMax  = 8        // notable drops listed in the summary (the client's aOe)
	afkTagSecs  = 10       // wait after a player fight
)

var errProOut = errors.New("You are not in the prologue")

// afkState is the client's life.afk (its Xme): the day's used seconds and, while away, where from.
type afkState struct {
	Day  int64   `json:"day"`
	Used float64 `json:"used"`
	On   bool    `json:"on"`
	AX   float64 `json:"ax"`
	AY   float64 `json:"ay"`
	Zone string  `json:"zone"`
	At   int64   `json:"at"`
	Seen bool    `json:"seen"`
}

type afkLoot struct {
	Base string `json:"base"`
	Rar  int    `json:"rar"`
	Qty  int    `json:"qty"`
}

type afkSum struct {
	Secs  int64     `json:"secs"`
	Exp   int64     `json:"exp"`
	Gold  int64     `json:"gold"`
	Kills int       `json:"kills"`
	Items int       `json:"items"`
	Loot  []afkLoot `json:"loot"`
	Why   string    `json:"why"`
}

// afkLeft is the seconds of today's budget not yet used; a new UTC day starts it over.
func (p *Player) afkLeft(now int64) int64 {
	a := &p.life.AFK
	if a.Day != day(now) {
		a.Day, a.Used = day(now), 0
	}
	return max(0, afkCapSecs-int64(math.Ceil(a.Used)))
}

// afkWhy is why this character cannot go AFK now (the client's afk.no.*), "" when it can.
func (w *World) afkWhy(p *Player, now int64) (why string, sec int64) {
	switch {
	case !p.alive():
		return "dead", 0
	case p.run != nil || p.arena:
		return "instance", 0
	case p.tagUntil > now:
		return "tagged", (p.tagUntil - now + 999) / 1000
	case !p.autoOn:
		return "hunting", 0
	case p.afkLeft(now) == 0:
		return "budget", 0
	}
	return "", 0
}

func (w *World) afkMsg(p *Player, now int64) map[string]any {
	m := map[string]any{"t": "afk", "left": p.afkLeft(now), "cap": afkCapSecs}
	if why, sec := w.afkWhy(p, now); why != "" {
		m["no"], m["sec"] = why, sec
	}
	return m
}

func (w *World) afkOp(p *Player, in Input) {
	now := w.nowMs()
	switch in.Op {
	case "info":
		w.send(p.conn, w.afkMsg(p, now))
	case "start":
		m := w.afkMsg(p, now)
		if m["no"] == nil {
			p.life.AFK = afkState{Day: day(now), Used: p.life.AFK.Used, On: true, AX: p.x, AY: p.y, Zone: p.zone.def.ID, At: now, Seen: true}
			m["ok"] = true
			w.save(p.char.ID, p.progress()) // the client closes the socket next; the state must be on disk
		}
		w.send(p.conn, m)
	default:
		w.refuse(p, errNotYet)
	}
}

// afkSettle ends an AFK that was on when the character left: it pays the time away (at most what was left of
// that day's budget), and tells the client in a summary. Called at join, under the lock.
func (w *World) afkSettle(p *Player) {
	a := &p.life.AFK
	if !a.On {
		return
	}
	now := w.nowMs()
	a.On = false
	left := max(0, afkCapSecs-int64(math.Ceil(a.Used)))
	elapsed := max(0, (now-a.At)/1000)
	why := "login"
	if elapsed >= left {
		elapsed, why = left, "budget"
	}
	sum := afkSum{Secs: elapsed, Loot: []afkLoot{}, Why: why}
	areas := w.deps.Data.Spawns[a.Zone]
	pool, total := []int{}, 0
	for _, ar := range areas {
		for range max(1, ar.Count) { // an area with more monsters is hunted more
			pool = append(pool, total)
		}
		total++
	}
	var exp int64
	r := w.deps.Data.Items
	job := w.deps.Data.Jobs[p.char.Job]
	for k := int64(0); k < elapsed/afkKillSecs && len(areas) > 0; k++ {
		m := w.deps.Data.Monsters[areas[pool[int(w.deps.Rand.Int64N(int64(len(pool))))]].Type]
		gm, dr := m.Rates()
		drop := r.Loot(w.deps.Rand, m.Level, m.Elite, p.char.Job, job != nil && job.Resource == "rage", dr, gm)
		drop.Gold = int64(float64(drop.Gold) * w.guildMul(p, "treasury"))
		added, lost := r.Add(&p.bag, drop.Items, newUID)
		if lost > 0 { // a full bag ends it, like the client's "bag stays full" rule
			sum.Why, sum.Secs = "full", k*afkKillSecs
			break
		}
		sum.Kills++
		exp += w.expBonus(p, progression.KillExp(p.char.Level, m.Level, int64(m.Exp)))
		p.char.Gold += drop.Gold
		sum.Gold += drop.Gold
		for _, it := range added {
			sum.Items += it.Qty
			if it.Rar > 0 || it.Qty == 1 && r.Def(it.Base) != nil && r.Def(it.Base).Kind == "equip" {
				sum.Loot = append(sum.Loot, afkLoot{it.Base, it.Rar, max(1, it.Qty)})
			}
		}
	}
	slices.SortStableFunc(sum.Loot, func(x, y afkLoot) int { return y.Rar - x.Rar })
	sum.Loot = sum.Loot[:min(len(sum.Loot), afkLootMax)]
	sum.Exp = exp
	a.Used += float64(sum.Secs)
	a.Seen = false
	w.sendInv(p)
	if exp > 0 {
		w.gainExp(p, exp)
	}
	msg := w.afkMsg(p, now)
	msg["sum"] = sum
	w.send(p.conn, msg)
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
}

// proOp handles {t:"pro", op}: the prologue is a private scripted zone that is not built yet, so nobody is
// ever in it and its steps are refused as the client words it.
// shortcut: no prologue, new characters start in Eldoria; build the Emberwatch instance to enable these.
func (w *World) proOp(p *Player, in Input) {
	switch in.Op {
	case "seen", "take", "talk":
		w.refuse(p, errProOut)
	default: // replay
		w.refuse(p, errNotYet)
	}
}

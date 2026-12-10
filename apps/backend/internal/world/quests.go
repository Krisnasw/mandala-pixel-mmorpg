package world

import (
	"encoding/json"
	"errors"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
)

// npcReach is how close a player must stand to an NPC to talk, take or hand in a quest.
// shortcut: generous like waykeeperReach (the client opens dialogue at sw=64 after walking up), tighten
// if players abuse it.
const npcReach = 128

var (
	errUnknownQuest = errors.New("Unknown quest")
	errNotHere      = errors.New("Talk to the quest giver to do that")
	errQuestNotDone = errors.New("The quest is not finished yet")
	errNoQuest      = errors.New("You do not have this quest")
)

func (w *World) loadQuests(p *Player) {
	r := w.deps.Data.Quests
	p.quests, p.rep = quest.NewState(), map[string]int{}
	if len(p.char.Quests) > 0 {
		_ = json.Unmarshal(p.char.Quests, &p.quests) // a corrupt log starts empty rather than blocking the join
	}
	if len(p.char.Rep) > 0 {
		_ = json.Unmarshal(p.char.Rep, &p.rep)
	}
	r.Normalize(&p.quests)
	p.char.Stage = quest.Stage(p.char.Job, p.quests, len(w.deps.Data.Skills.Points))
}

// sendQuests sends the whole log, each active quest's progress and reputation (the client's "quests").
func (w *World) sendQuests(p *Player) {
	prog := make(map[string][]int, len(p.quests.Active))
	for id, a := range p.quests.Active {
		prog[id] = a.P
	}
	w.send(p.conn, map[string]any{"t": "quests", "q": p.quests, "prog": prog, "rep": p.rep})
}

func (w *World) sys(p *Player, cue, text string) {
	w.send(p.conn, map[string]any{"t": "sys", "cue": cue, "text": text})
}

// nearNPC reports whether the player stands by the NPC with this id in its own zone.
func (w *World) nearNPC(p *Player, id string) bool {
	o := w.deps.Data.ObjectByID(p.zone.def.ID, id)
	return o != nil && math.Hypot(p.x-o.X, p.y-o.Y) <= npcReach
}

func (w *World) questOp(p *Player, in Input) {
	if in.Op == "talk" {
		w.questTalk(p, in.NPC)
		return
	}
	if in.Op == "shop" {
		if err := w.factionShop(p, in); err != nil {
			w.refuse(p, err)
		}
		return
	}
	r := w.deps.Data.Quests
	q := r.Def(in.Key)
	if q == nil {
		w.refuse(p, errUnknownQuest)
		return
	}
	now := w.nowMs()
	switch in.Op {
	case "accept":
		if !w.nearNPC(p, q.GiverID()) {
			w.refuse(p, errNotHere)
			return
		}
		if why := r.CanAccept(q, p.quests, p.char.Level, p.rep, now, p.char.Job); why != "" {
			w.refuse(p, errors.New(why))
			return
		}
		r.Accept(&p.quests, q, now)
		w.sys(p, "quest", "Quest accepted: "+q.Name)
	case "abandon":
		if p.quests.Active[q.ID] == nil {
			w.refuse(p, errNoQuest)
			return
		}
		delete(p.quests.Active, q.ID)
	case "turnin":
		if err := w.turnIn(p, q, now); err != nil {
			w.refuse(p, err)
			return
		}
	default:
		return
	}
	w.sendQuests(p)
	w.save(p.char.ID, p.progress())
}

func (w *World) turnIn(p *Player, q *quest.Def, now int64) error {
	r := w.deps.Data.Quests
	switch {
	case p.quests.Active[q.ID] == nil:
		return errNoQuest
	case !r.Ready(p.quests, q):
		return errQuestNotDone
	case !w.nearNPC(p, q.GiverID()):
		return errNotHere
	}
	// Items first, on a copy: a full bag refuses the turn-in instead of losing the reward.
	items := w.deps.Data.Items
	trial := item.Bag{Inv: append([]item.Item(nil), p.bag.Inv...), Eq: p.bag.Eq}
	reward := q.Reward
	if q.Repeat == "always" {
		reward.Items = nil
	}
	for _, it := range reward.Items {
		if _, lost := items.Add(&trial, []item.Item{{Base: it.Key, Ilvl: 1, Aff: []item.Affix{}, Qty: it.N}}, newUID); lost > 0 {
			return item.ErrBagFull
		}
	}
	rises, err := w.repGifts(p, &trial, reward.Rep)
	if err != nil {
		return err
	}
	rw := r.TurnIn(&p.quests, q, now)
	p.bag.Inv = trial.Inv
	p.char.Gold += rw.Gold
	repBefore := 0
	for _, v := range p.rep {
		repBefore += v
	}
	r.AddRep(p.rep, rw.Rep)
	for _, v := range p.rep {
		repBefore -= v
	}
	w.track(p, "rep", -repBefore) // the "rep" mission counts reputation actually gained (the cap eats the rest)
	for _, text := range rises {
		w.sys(p, "", text)
	}
	if quest.IsTrial(q.ID) {
		w.track(p, "trial", 1)
		p.char.Stage = quest.Stage(p.char.Job, p.quests, len(w.deps.Data.Skills.Points))
		w.sendBuild(p) // more skill points and tiers
	}
	w.sys(p, "questdone", "Quest complete: "+q.Name)
	if q.Repeat == "once" {
		w.seasonGain(p, "quest")
	}
	w.trackQuest(p, q)
	if len(rw.Items) > 0 || rw.Gold > 0 {
		w.sendInv(p)
	}
	if rw.Exp > 0 {
		w.gainExp(p, rw.Exp)
	}
	return nil
}

// questTalk credits "talk" objectives for an NPC the player stands next to.
func (w *World) questTalk(p *Player, npc string) {
	if npc == "" || !w.nearNPC(p, npc) {
		return
	}
	w.advance(p, func(o *quest.Objective) int {
		if o.Kind == "talk" && o.NPC == npc {
			return o.N
		}
		return 0
	})
}

// questKill credits kill, boss and loot objectives for a monster the player killed.
func (w *World) questKill(p *Player, mob string) {
	w.advance(p, func(o *quest.Objective) int {
		switch {
		case o.Mob != mob:
			return 0
		case o.Kind == "kill" || o.Kind == "boss":
			return 1
		case o.Kind == "loot" && w.deps.Rand.Float64() < o.Chance:
			return 1
		}
		return 0
	})
}

// questVisit credits "visit" objectives the player stands inside. Called every tick: cheap when there
// is nothing to visit.
func (w *World) questVisit(p *Player) {
	if len(p.quests.Active) == 0 {
		return
	}
	zone := p.zone.def.ID
	w.advance(p, func(o *quest.Objective) int {
		if o.Kind == "visit" && o.Zone == zone && math.Hypot(p.x-o.X, p.y-o.Y) <= o.R {
			return o.N
		}
		return 0
	})
}

func (w *World) advance(p *Player, gain func(o *quest.Objective) int) {
	if len(w.deps.Data.Quests.Advance(&p.quests, gain)) > 0 {
		w.sendQuests(p)
		w.save(p.char.ID, p.progress())
	}
}

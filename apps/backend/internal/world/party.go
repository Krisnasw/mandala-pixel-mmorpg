package world

import (
	"errors"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
	"math"
	"slices"
	"strings"
)

// Parties are saved (persist.go): members who log off stay listed as offline and are back in the party
// when they log in; a party nobody has been online in for partyGraceMs ends.

const (
	partyMax      = 5      // the client's party frames and finder cap
	inviteMs      = 30_000 // how long an invite stays open
	nearbyRange   = 640.0  // party finder radius
	partyShareRng = 640.0  // kill credit reaches members this close to the kill
)

var partyLootModes = []string{"personal", "roundrobin", "contribution"} // the client's aoe

var (
	errNoPlayer    = errors.New("No such player online")
	errInParty     = errors.New("Already in a party")
	errPartyFull   = errors.New("The party is full")
	errNotLeader   = errors.New("Only the party leader can do this.")
	errNoInvite    = errors.New("The invite has expired")
	errNotInParty  = errors.New("You are not in a party")
	errInviteSelf  = errors.New("You can't invite yourself")
	errBadLootMode = errors.New("Unknown loot mode")
)

type party struct {
	id      int64
	leader  int64
	loot    string
	members []int64 // join order
	rr      int     // round-robin cursor

	emptyAt int64            // since when nobody has been online (0: somebody is); the party ends after partyGraceMs
	names   map[int64]string // member names, so an offline member still shows in the party list
}

type invite struct {
	party int64 // 0: a new party with the inviter
	from  int64
	until int64
}

func (w *World) partyOf(p *Player) *party {
	if p.party == 0 {
		return nil
	}
	return w.parties[p.party]
}

// partyOp handles {t:"party", op, id, name}.
func (w *World) partyOp(p *Player, in Input) {
	err := func() error {
		switch in.Op {
		case "invite":
			return w.partyInvite(p, in.ID, in.Name)
		case "accept":
			return w.partyAccept(p)
		case "decline":
			delete(w.invites, p.char.ID)
			return nil
		case "leave":
			if p.party == 0 {
				return errNotInParty
			}
			w.partyLeave(p)
			return nil
		case "kick", "promote":
			pt := w.partyOf(p)
			switch {
			case pt == nil:
				return errNotInParty
			case pt.leader != p.char.ID:
				return errNotLeader
			case !slices.Contains(pt.members, in.ID) || in.ID == p.char.ID:
				return errNoPlayer
			}
			if in.Op == "promote" {
				pt.leader = in.ID
			} else if o := w.players[in.ID]; o != nil {
				w.partyLeave(o)
				return nil
			} else { // an offline member
				pt.members = slices.DeleteFunc(pt.members, func(id int64) bool { return id == in.ID })
				delete(pt.names, in.ID)
				if len(pt.members) < 2 {
					w.disbandParty(pt)
					return nil
				}
			}
			w.sendParty(pt)
			return nil
		case "loot":
			pt := w.partyOf(p)
			switch {
			case pt == nil:
				return errNotInParty
			case pt.leader != p.char.ID:
				return errNotLeader
			case !slices.Contains(partyLootModes, in.Mode):
				return errBadLootMode
			}
			pt.loot = in.Mode
			w.sendParty(pt)
			return nil
		case "nearby":
			w.sendNearby(p)
			return nil
		case "merge":
			return w.partyMerge(p, in.ID)
		case "mergeyes", "mergeno":
			return w.partyMergeAnswer(p, in.Op == "mergeyes")
		}
		return errNotYet
	}()
	if err != nil {
		w.refuse(p, err)
	}
}

func (w *World) partyInvite(p *Player, id int64, name string) error {
	o := w.players[id]
	if o == nil && name != "" {
		for _, c := range w.players {
			if strings.EqualFold(c.char.Name, name) {
				o = c
				break
			}
		}
	}
	pt := w.partyOf(p)
	switch {
	case o == nil:
		return errNoPlayer
	case o == p:
		return errInviteSelf
	case o.party != 0:
		return errInParty
	case pt != nil && pt.leader != p.char.ID:
		return errNotLeader
	case pt != nil && len(pt.members) >= partyMax:
		return errPartyFull
	}
	now := w.nowMs()
	inv := invite{from: p.char.ID, until: now + inviteMs}
	if pt != nil {
		inv.party = pt.id
	}
	w.invites[o.char.ID] = inv
	w.send(o.conn, map[string]any{"t": "pinv", "from": p.char.Name, "id": p.char.ID, "ms": inviteMs})
	w.sys(p, "", "Invited "+o.char.Name)
	return nil
}

func (w *World) partyAccept(p *Player) error {
	inv, ok := w.invites[p.char.ID]
	delete(w.invites, p.char.ID)
	if !ok || w.nowMs() > inv.until {
		return errNoInvite
	}
	if p.party != 0 {
		return errInParty
	}
	from := w.players[inv.from]
	var pt *party
	if inv.party != 0 {
		pt = w.parties[inv.party]
	} else if from != nil && from.party == 0 { // the inviter had no party yet: found one
		w.partySeq++
		pt = &party{id: w.partySeq, leader: from.char.ID, loot: partyLootModes[0], members: []int64{from.char.ID}}
		w.parties[pt.id] = pt
		from.party = pt.id
	} else if from != nil {
		pt = w.partyOf(from)
	}
	switch {
	case pt == nil:
		return errNoInvite
	case len(pt.members) >= partyMax:
		return errPartyFull
	}
	pt.members = append(pt.members, p.char.ID)
	p.party = pt.id
	w.sendParty(pt)
	return nil
}

// partyLeave takes a player out of their party; the next member leads, and a party of one ends.
func (w *World) partyLeave(p *Player) {
	pt := w.partyOf(p)
	p.party = 0
	w.send(p.conn, map[string]any{"t": "party", "party": nil})
	if pt == nil {
		return
	}
	pt.members = slices.DeleteFunc(pt.members, func(id int64) bool { return id == p.char.ID })
	delete(pt.names, p.char.ID)
	if len(pt.members) < 2 {
		w.disbandParty(pt)
		return
	}
	if pt.leader == p.char.ID {
		pt.leader = w.nextLeader(pt)
	}
	w.sendParty(pt)
}

// nextLeader is the first member online, or the first one when nobody is.
func (w *World) nextLeader(pt *party) int64 {
	for _, id := range pt.members {
		if w.players[id] != nil {
			return id
		}
	}
	return pt.members[0]
}

// disbandParty ends a party and tells its online members.
func (w *World) disbandParty(pt *party) {
	for _, id := range pt.members {
		if o := w.players[id]; o != nil {
			o.party = 0
			w.send(o.conn, map[string]any{"t": "party", "party": nil})
		}
	}
	delete(w.parties, pt.id)
}

// partyLogin puts a character back in the party it was in when it logged off.
func (w *World) partyLogin(p *Player) {
	for _, pt := range w.parties {
		if !slices.Contains(pt.members, p.char.ID) {
			continue
		}
		p.party, pt.emptyAt = pt.id, 0
		if w.players[pt.leader] == nil { // the leader is still away: whoever is back leads
			pt.leader = p.char.ID
		}
		w.sendParty(pt)
		return
	}
}

// partyView is the client's hud.party: {leader, loot, members: [{id, name, level, job, stage, hp, mhp,
// on, zone, fx}]}.
func (w *World) partyView(pt *party) map[string]any {
	members := make([]map[string]any, 0, len(pt.members))
	for _, id := range pt.members {
		o := w.players[id]
		if o == nil {
			members = append(members, map[string]any{"id": id, "name": pt.names[id], "on": false, "hp": 0, "mhp": 1})
			continue
		}
		if pt.names == nil {
			pt.names = map[int64]string{}
		}
		pt.names[id] = o.char.Name
		members = append(members, map[string]any{"id": id, "name": o.char.Name, "level": o.char.Level,
			"job": o.char.Job, "stage": max(1, o.char.Stage), "hp": math.Round(o.hp), "mhp": o.stats.MaxHP,
			"on": true, "zone": o.zone.def.ID, "fx": o.fx.bits()})
	}
	return map[string]any{"leader": pt.leader, "loot": pt.loot, "members": members}
}

func (w *World) sendParty(pt *party) {
	v := w.partyView(pt)
	for _, id := range pt.members {
		if o := w.players[id]; o != nil {
			w.send(o.conn, map[string]any{"t": "party", "party": v})
		}
	}
}

// sendNearby is the party finder (the client's pnear): players in the zone within range.
func (w *World) sendNearby(p *Player) {
	list := []map[string]any{}
	for _, o := range p.zone.players {
		if o == p {
			continue
		}
		d := math.Hypot(o.x-p.x, o.y-p.y)
		if d > nearbyRange {
			continue
		}
		n, lead := 0, false
		if pt := w.partyOf(o); pt != nil {
			n, lead = len(pt.members), pt.leader == o.char.ID
		}
		list = append(list, map[string]any{"id": o.char.ID, "name": o.char.Name, "level": o.char.Level,
			"job": o.char.Job, "stage": max(1, o.char.Stage), "dist": math.Round(d), "party": n, "leader": lead, "hostile": o.hostile() || p.hostile()})
	}
	w.send(p.conn, map[string]any{"t": "pnear", "list": list})
}

// partyNear lists the online party members in p's zone within r of (x, y), p included.
func (w *World) partyNear(p *Player, x, y, r float64) []*Player {
	pt := w.partyOf(p)
	if pt == nil {
		return []*Player{p}
	}
	out := []*Player{}
	for _, id := range pt.members {
		if o := w.players[id]; o != nil && o.zone == p.zone && o.alive() && math.Hypot(o.x-x, o.y-y) <= r {
			out = append(out, o)
		}
	}
	if !slices.Contains(out, p) {
		out = append(out, p)
	}
	return out
}

// partyChat sends a party-channel message to every online member.
func (w *World) partyChat(p *Player, text string) {
	pt := w.partyOf(p)
	if pt == nil {
		w.refuse(p, errNotInParty)
		return
	}
	msg := map[string]any{"t": "chat", "ch": "party", "from": p.char.Name, "id": p.char.ID, "text": text}
	for _, id := range pt.members {
		if o := w.players[id]; o != nil {
			w.send(o.conn, msg)
		}
	}
}

const allyRadius = 200.0 // the client's default reach for "allies" effects (radius ?? 200)

// allies is who an ally-side effect lands on: the caster for "self"; for "ally" the selected party
// member (the caster's target ally) or the caster; for "allies" every party member within the
// ability's radius.
func (w *World) allies(p *Player, a *skill.Ability, on string) []*Player {
	switch on {
	case "allies":
		r := a.Radius
		if r == 0 {
			r = allyRadius
		}
		return w.partyNear(p, p.x, p.y, r)
	case "ally":
		if o := w.players[p.allyTarget]; o != nil && o != p && o.party == p.party && p.party != 0 &&
			o.zone == p.zone && o.alive() && math.Hypot(o.x-p.x, o.y-p.y) <= max(a.Range, allyRadius) {
			return []*Player{o}
		}
	}
	return []*Player{p}
}

// partyExp splits a kill's EXP among n members with a 10% bonus per extra member (the backend's own:
// the real game's split is server-side and unknown).
func partyExp(exp int64, n int) int64 {
	if n <= 1 {
		return exp
	}
	return int64(math.Round(float64(exp) * (1 + 0.1*float64(n-1)) / float64(n)))
}

// looter picks who gets a kill's drop: the killer ("personal"), or the members in turn ("roundrobin").
// shortcut: "contribution" gives the drop to the killer; damage per member is not tracked yet.
func (w *World) looter(killer *Player, share []*Player) *Player {
	pt := w.partyOf(killer)
	if pt == nil || pt.loot != "roundrobin" || len(share) < 2 {
		return killer
	}
	pt.rr = (pt.rr + 1) % len(share)
	return share[pt.rr]
}

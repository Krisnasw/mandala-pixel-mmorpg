package world

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/pvp"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// The arena and matches ({t:"pvp", op:"arena"|"leave"|"queue"|"unqueue"|"maccept"|"mdecline"}).
// The arena is one shared free-for-all map (the client's ARENA_ZONE): everyone fights everyone but their
// party, no tags, no death cost, a kill pays honour, gold and rating. Matches are private copies of that
// map: the rated duel (1v1), the rated 2v2 and the Shrine Clash (teams of up to three, a shrine to hold).
// Players wait in a line (the client's pairing functions, ported in domain/pvp), a found match must be
// accepted within READY_MS, then the teams are moved into the copy. Everything lives in memory: a match
// ends when its player leaves or logs off, and a restart drops the lines.
// shortcut: no MATCH_DROP_MS handling (it is unknown what the client means by it), a party that changes
// while in line stays queued as it was, and an arena or match player who is logged off returns to the start zone.

const (
	arenaZone     = "d_arena" // the client's ARENA_ZONE
	arenaMaster   = "arenamaster:eldoria"
	arenaHonor    = 6    // ARENA_HONOR: honour for an arena kill
	arenaGold     = 25   // ARENA_GOLD
	holdPoints    = 1    // shortcut: points per BG_HOLD_EVERY_MS the shrine holder scores; the client names none
	arenaDownMs   = 5000 // shortcut: the arena respawn delay; the client says "a moment later" (BG uses its respawnMs)
	arenaShieldMs = 3000 // shortcut: protection after returning to the fight (the client's justBack)
)

var (
	errInArena   = errors.New("You are already in the arena")
	errNotArena  = errors.New("You are not in the arena") // the client's notArena
	errInMatch   = errors.New("You are already in a match")
	errNotInLine = errors.New("You are not in line")
	errInLine    = errors.New("You are already in line")
	errNoMatchQ  = errors.New("No match is waiting for your answer")
	errNoMode    = errors.New("Unknown match mode")
	errPartyOn   = errors.New("Every party member must be online")
	errPartyIn   = errors.New("A party member is already in a match")
	errPartyDng  = errors.New("A party member is in a dungeon")
	errR2Party   = errors.New("Only a party of two can join the rated 2v2 together")
	errBGParty   = fmt.Errorf("A party of at most %d can join the Shrine Clash together", pvp.BGMaxPerTeam)
)

// qEntry is one player in a line.
type qEntry struct {
	id, since, group int64
	mode             string
}

// proposal is a found match waiting for every player's answer.
type proposal struct {
	mode  string
	teams [2][]int64
	ents  map[int64]qEntry
	ok    map[int64]bool
	until int64
}

// match is one running (or just finished) match, played in a private copy of the arena.
type match struct {
	id                       int64
	mode                     string
	z                        *zone
	key                      string
	ids                      [2][]int64
	names                    [2][]string
	kills, deaths            [2][]int
	rating                   [2]int // each team's average rating at the start
	score                    [2]int
	startsAt, endsAt, overAt int64
	shrine                   int // the team holding the shrine, -1 when free
	holdAt                   int64
	over, theyLeft           bool
	winner                   int // -1 for a draw
	left                     map[int64]bool
	at                       map[int64][2]int // character id -> side, index
}

func (w *World) arenaOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "arena":
		err = w.arenaEnter(p)
	case "leave":
		switch {
		case p.match != nil:
			w.matchLeave(p)
		case p.arena:
			w.outOfArena(p)
		default:
			err = errNotArena
		}
	case "queue":
		err = w.queueJoin(p, in.Mode)
	case "unqueue":
		err = w.unqueue(p)
	case "maccept", "mdecline":
		err = w.answer(p, in.Op == "maccept")
	}
	if err != nil {
		w.refuse(p, err)
	}
}

// intoArena moves a player into an arena map, remembering where they stood before (once).
func (w *World) intoArena(p *Player, z *zone, x, y float64) {
	if p.from == nil {
		p.from = &returnPoint{zone: p.zone.def.ID, x: p.x, y: p.y}
	}
	p.arena = true
	p.hp, p.res = p.stats.MaxHP, p.stats.MaxRes
	w.transferTo(p, z, x, y)
}

// outOfArena brings a player back to where they came from (the start zone's spawn after a reconnect).
func (w *World) outOfArena(p *Player) {
	rp := p.from
	p.from, p.arena, p.match, p.shieldUntil = nil, false, nil, 0
	z := w.zone(StartZone)
	x, y := gamedata.TileCenter(z.def.Spawn.TX), gamedata.TileCenter(z.def.Spawn.TY)
	if rp != nil {
		if o := w.zone(rp.zone); o != nil {
			z, x, y = o, rp.x, rp.y
		}
	}
	if !p.alive() {
		p.deadUntil, p.hp, p.res = 0, p.stats.MaxHP, p.stats.MaxRes
	}
	w.transferTo(p, z, x, y)
	w.send(p.conn, map[string]any{"t": "match", "v": nil})
}

func (w *World) arenaEnter(p *Player) error {
	switch {
	case p.match != nil:
		return errInMatch
	case p.arena:
		return errInArena
	case !p.alive():
		return errDead
	case p.run != nil:
		return errInDungeon
	case p.duel != nil:
		return errDuelBusy
	case !w.nearNPC(p, arenaMaster):
		return errNotThere
	}
	z := w.zone(arenaZone)
	if z == nil {
		return errNotThere
	}
	w.intoArena(p, z, gamedata.TileCenter(z.def.Spawn.TX), gamedata.TileCenter(z.def.Spawn.TY))
	w.sys(p, "", "You enter the Arena. Every fighter is your enemy (party members fight together). Defeat costs nothing.")
	return nil
}

// arenaBlock is the client's oz in the arena: your team (party, or match side) and the just returned are safe.
func (w *World) arenaBlock(a, v *Player, now int64) string {
	switch m := a.match; {
	case m != nil && (v.match != m || m.over):
		return errNotThere.Error()
	case m != nil && now < m.startsAt:
		return "The match has not begun"
	case m != nil && a.side == v.side, m == nil && a.party != 0 && a.party == v.party:
		return "That player is on your team"
	case now < v.shieldUntil:
		return "That player has just returned to the fight"
	}
	return ""
}

// arenaKill pays a free-for-all kill: honour, gold and rating for the killer (once per victim in
// PVP_REPEAT_MS), nothing lost by the victim, who returns after a moment.
func (w *World) arenaKill(killer, victim *Player, now int64) {
	victim.deadUntil = now + arenaDownMs
	killer.pvp.ArenaKills++
	last := killer.lastKill[victim.char.ID]
	killer.lastKill[victim.char.ID] = now
	w.sys(victim, "", "You were defeated by "+killer.char.Name+".")
	if last != 0 && now-last < pvp.RepeatMs {
		w.sys(killer, "", fmt.Sprintf("You defeated %s again. Repeated victories over the same player give no honour for ten minutes.", victim.char.Name))
	} else {
		d := pvp.RatingDelta(killer.pvp.Rating, victim.pvp.Rating)
		w.addHonor(killer, arenaHonor)
		killer.pvp.Rating += d
		killer.char.Gold += arenaGold
		w.sys(killer, "", fmt.Sprintf("You defeated %s: +%d honour, rating +%d, +%d gold.", victim.char.Name, arenaHonor, d, arenaGold))
		w.sendInv(killer)
	}
	w.gainUlt(killer, w.deps.Data.Abilities.Asc.UltPerKill)
	w.save(killer.char.ID, killer.progress())
	w.save(victim.char.ID, victim.progress())
}

// ---- lines ----

func (w *World) inLine(id int64) bool { return w.queue[id] != nil || w.proposed[id] != nil }

func (w *World) queueJoin(p *Player, mode string) error {
	if mode != pvp.Ranked && mode != pvp.Ranked2 && mode != pvp.BG {
		return errNoMode
	}
	switch {
	case p.match != nil || p.arena:
		return errInMatch
	case p.run != nil:
		return errInDungeon
	case w.inLine(p.char.ID):
		return errInLine
	}
	members := []*Player{p}
	if pt := w.partyOf(p); pt != nil && mode != pvp.Ranked {
		switch {
		case mode == pvp.BG && len(pt.members) > pvp.BGMaxPerTeam:
			return errBGParty
		case mode == pvp.Ranked2 && len(pt.members) != 2:
			return errR2Party
		}
		members = nil
		for _, id := range pt.members {
			o := w.players[id]
			switch {
			case o == nil:
				return errPartyOn
			case o.match != nil || o.arena || w.inLine(id):
				return errPartyIn
			case o.run != nil:
				return errPartyDng
			}
			members = append(members, o)
		}
	}
	var group int64
	if len(members) > 1 {
		group = p.party
	}
	now := w.nowMs()
	for _, o := range members {
		w.queue[o.char.ID] = &qEntry{id: o.char.ID, since: now, group: group, mode: mode}
		switch {
		case o == p && group == 0 && mode == pvp.Ranked2:
			w.sys(o, "", "You are in line for a rated 2v2. A partner and opponents are found for you; you may go about your business meanwhile.")
		case o == p && group == 0 && mode == pvp.Ranked:
			w.sys(o, "", "You are in line for a rated duel. You may go about your business until it is found.")
		case o == p && group == 0:
			w.sys(o, "", "You are in line for the Shrine Clash. You may go about your business until it is found.")
		case o != p && mode == pvp.Ranked2:
			w.sys(o, "", p.char.Name+" put your party in line for the rated 2v2. You will fight on the same team.")
		case o != p:
			w.sys(o, "", p.char.Name+" put your party in line for the Shrine Clash. You will fight on the same team.")
		}
	}
	w.sendLine(mode)
	return nil
}

// sendLine tells everyone waiting in a mode how many are in line.
func (w *World) sendLine(mode string) {
	now := w.nowMs()
	n := 0
	for _, e := range w.queue {
		if e.mode == mode {
			n++
		}
	}
	for _, e := range w.queue {
		if o := w.players[e.id]; o != nil && e.mode == mode {
			w.send(o.conn, map[string]any{"t": "mq", "mode": mode, "n": n, "waited": now - e.since})
		}
	}
}

// dropLine takes a player (and their party's line-mates) out of the line or a pending proposal. why, when
// set, is told to the others of the party.
func (w *World) dropLine(p *Player, why string) bool {
	if pr := w.proposed[p.char.ID]; pr != nil {
		w.failProposal(pr, map[int64]bool{p.char.ID: true}, "")
		return true
	}
	e := w.queue[p.char.ID]
	if e == nil {
		return false
	}
	for id, o := range w.queue {
		if id == p.char.ID || (e.group != 0 && o.group == e.group) {
			delete(w.queue, id)
			if q := w.players[id]; q != nil {
				w.send(q.conn, map[string]any{"t": "mq", "mode": ""})
				if id != p.char.ID && why != "" {
					w.sys(q, "", why)
				}
			}
		}
	}
	w.sendLine(e.mode)
	return true
}

func (w *World) unqueue(p *Player) error {
	if !w.dropLine(p, p.char.Name+" took your party out of the line.") {
		return errNotInLine
	}
	return nil
}

func (w *World) answer(p *Player, yes bool) error {
	pr := w.proposed[p.char.ID]
	if pr == nil {
		return errNoMatchQ
	}
	if !yes {
		w.failProposal(pr, map[int64]bool{p.char.ID: true}, "")
		return nil
	}
	pr.ok[p.char.ID] = true
	w.send(p.conn, map[string]any{"t": "mfound", "mode": pr.mode, "ms": max(0, pr.until-w.nowMs()), "ok": true})
	if len(pr.ok) == len(pr.ents) {
		w.startProposal(pr)
	}
	return nil
}

func (pr *proposal) all() []int64 { return append(slices.Clone(pr.teams[0]), pr.teams[1]...) }

// failProposal ends a proposal nobody wins: the players in bad (and their party-mates) leave the line, the
// others go back into it with their old place. timeout says why in the dropped players' chat.
func (w *World) failProposal(pr *proposal, bad map[int64]bool, why string) {
	for _, id := range pr.all() {
		delete(w.proposed, id)
	}
	for id := range bad {
		for oid, e := range pr.ents {
			if g := pr.ents[id].group; g != 0 && e.group == g {
				bad[oid] = true
			}
		}
	}
	for _, id := range pr.all() {
		o := w.players[id]
		if o == nil {
			continue
		}
		w.send(o.conn, map[string]any{"t": "mfound", "mode": ""})
		if bad[id] {
			w.send(o.conn, map[string]any{"t": "mq", "mode": ""})
			if why != "" {
				w.sys(o, "", why)
			}
			continue
		}
		e := pr.ents[id]
		w.queue[id] = &e
		w.sys(o, "", "Someone did not accept the match: you are back in line, in your place.")
	}
	w.sendLine(pr.mode)
}

// entries lists a mode's line for the pairing functions, oldest first.
func (w *World) entries(mode string) []pvp.Entry {
	var out []pvp.Entry
	for _, e := range w.queue {
		if o := w.players[e.id]; o != nil && e.mode == mode && o.run == nil && o.match == nil {
			out = append(out, pvp.Entry{ID: e.id, Group: e.group, Rating: o.pvp.Rating, Level: o.char.Level, Since: e.since})
		}
	}
	slices.SortFunc(out, func(a, b pvp.Entry) int {
		if a.Since != b.Since {
			return int(a.Since - b.Since)
		}
		return int(a.ID - b.ID)
	})
	return out
}

func (w *World) propose(mode string, teams [2][]int64) {
	pr := &proposal{mode: mode, teams: teams, ents: map[int64]qEntry{}, ok: map[int64]bool{}, until: w.nowMs() + pvp.ReadyMs}
	for _, id := range pr.all() {
		pr.ents[id] = *w.queue[id]
		delete(w.queue, id)
		w.proposed[id] = pr
		if o := w.players[id]; o != nil {
			w.send(o.conn, map[string]any{"t": "mfound", "mode": mode, "ms": pvp.ReadyMs, "ok": false})
		}
	}
	w.sendLine(mode)
}

// tickMatches pairs the lines, expires answers and runs the matches.
func (w *World) tickMatches(now int64) {
	for _, pr := range w.proposals() {
		if now < pr.until {
			continue
		}
		late := map[int64]bool{}
		for _, id := range pr.all() {
			if !pr.ok[id] {
				late[id] = true
			}
		}
		w.failProposal(pr, late, "The match was not accepted in time: you have left the line.")
	}
	if len(w.queue) > 0 {
		for _, pair := range pvp.PairRanked(w.entries(pvp.Ranked), now) {
			w.propose(pvp.Ranked, [2][]int64{{pair[0]}, {pair[1]}})
		}
		for {
			teams, ok := pvp.PickRanked2(w.entries(pvp.Ranked2), now)
			if !ok {
				break
			}
			w.propose(pvp.Ranked2, teams)
		}
		for {
			teams, ok := pvp.PickBattleground(w.entries(pvp.BG), now)
			if !ok {
				break
			}
			w.propose(pvp.BG, teams)
		}
	}
	for _, m := range w.matches {
		w.tickMatch(m, now)
	}
}

// proposals lists the pending proposals once each, oldest first.
func (w *World) proposals() []*proposal {
	var out []*proposal
	for _, pr := range w.proposed {
		if !slices.Contains(out, pr) {
			out = append(out, pr)
		}
	}
	slices.SortFunc(out, func(a, b *proposal) int { return int(a.until - b.until) })
	return out
}

// ---- matches ----

func (w *World) startProposal(pr *proposal) {
	var teams [2][]*Player
	for s := range teams {
		for _, id := range pr.teams[s] {
			delete(w.proposed, id)
			if o := w.players[id]; o != nil && o.run == nil && o.match == nil {
				teams[s] = append(teams[s], o)
			}
			if o := w.players[id]; o != nil {
				w.send(o.conn, map[string]any{"t": "mfound", "mode": ""})
			}
		}
	}
	if len(teams[0]) != len(pr.teams[0]) || len(teams[1]) != len(pr.teams[1]) { // someone cannot go
		for _, id := range pr.all() {
			if o := w.players[id]; o != nil && o.run == nil && o.match == nil {
				e := pr.ents[id]
				w.queue[id] = &e
			}
		}
		w.sendLine(pr.mode)
		return
	}
	w.startMatch(pr.mode, teams)
}

func (w *World) startMatch(mode string, teams [2][]*Player) {
	def := w.deps.Data.Zones[arenaZone]
	if def == nil {
		return
	}
	now := w.nowMs()
	w.matchSeq++
	m := &match{id: w.matchSeq, mode: mode, shrine: -1, left: map[int64]bool{}, at: map[int64][2]int{}}
	m.key = fmt.Sprintf("%s#m%d", arenaZone, m.id)
	m.z = newZone(w, def)
	w.zones[m.key], w.matches[m.id] = m.z, m
	count, dur := pvp.RankedCountdownMs, pvp.RankedMaxMs
	if mode == pvp.BG {
		count, dur = pvp.BGCountdownMs, pvp.BGDurationMs
	}
	m.startsAt, m.endsAt, m.holdAt = now+int64(count), now+int64(count+dur), now+int64(count+pvp.BGHoldEveryMs)
	for s, team := range teams {
		sum := 0
		for i, p := range team {
			m.ids[s] = append(m.ids[s], p.char.ID)
			m.names[s] = append(m.names[s], p.char.Name)
			m.kills[s], m.deaths[s] = append(m.kills[s], 0), append(m.deaths[s], 0)
			m.at[p.char.ID] = [2]int{s, i}
			sum += p.pvp.Rating
		}
		m.rating[s] = sum / len(team)
	}
	for s, team := range teams {
		for _, p := range team {
			p.match, p.side = m, s
			x, y := m.spawn(p)
			w.intoArena(p, m.z, x, y)
		}
	}
	w.sendMatch(m)
	for _, p := range teams[0] {
		w.matchIntro(m, p, teams[1])
	}
	for _, p := range teams[1] {
		w.matchIntro(m, p, teams[0])
	}
}

func (w *World) matchIntro(m *match, p *Player, foes []*Player) {
	secs := (m.startsAt - w.nowMs() + 999) / 1000
	names := func(ps []*Player) (s string) {
		for i, o := range ps {
			if i > 0 {
				s += " & "
			}
			s += o.char.Name
		}
		return
	}
	switch m.mode {
	case pvp.BG:
		w.sys(p, "", fmt.Sprintf("The Shrine Clash begins in %d seconds. Hold the shrine between the bases and defeat the other team: the first to %d points wins.", secs, pvp.BGTarget))
	case pvp.Ranked:
		w.sys(p, "", fmt.Sprintf("A rated duel against %s. It begins in %d seconds.", names(foes), secs))
	default:
		var mate string
		for _, o := range w.matchTeam(m, p.side) {
			if o != p {
				mate = o.char.Name
			}
		}
		w.sys(p, "", fmt.Sprintf("A rated 2v2: you and %s against %s. It begins in %d seconds. The fallen stay down until it is decided.", mate, names(foes), secs))
	}
}

// matchTeam is the players of a side still in the match.
func (w *World) matchTeam(m *match, s int) []*Player {
	var out []*Player
	for _, id := range m.ids[s] {
		if o := w.players[id]; o != nil && o.match == m {
			out = append(out, o)
		}
	}
	return out
}

// spawn is where a player of a match starts and, in the Shrine Clash, returns after a fall: the bases
// are BG_BASES either side of the centre; rated fights start RANKED.apart tiles apart around it.
func (m *match) spawn(p *Player) (float64, float64) {
	c := m.z.def.Spawn
	s, i := m.at[p.char.ID][0], m.at[p.char.ID][1]
	dx := pvp.BGBaseTiles
	if m.mode != pvp.BG {
		dx = pvp.RankedApartTiles / 2
	}
	if s == 0 {
		dx = -dx
	}
	return gamedata.TileCenter(c.TX + dx), gamedata.TileCenter(c.TY + i - len(m.ids[s])/2)
}

func (m *match) present(w *World, id int64) *Player {
	if o := w.players[id]; o != nil && o.match == m {
		return o
	}
	return nil
}

func (w *World) matchView(m *match, p *Player) map[string]any {
	now := w.nowMs()
	teams := make([]map[string]any, 2)
	for s := range teams {
		teams[s] = map[string]any{"ids": m.ids[s], "names": m.names[s], "score": m.score[s], "kills": m.kills[s], "deaths": m.deaths[s]}
	}
	v := map[string]any{"mode": m.mode, "side": p.side, "teams": teams, "shrine": m.shrine,
		"starts": max(0, m.startsAt-now), "ends": max(0, m.endsAt-now)}
	if m.over {
		v["starts"], v["ends"] = 0, 0
		switch {
		case m.winner < 0:
			v["result"] = "draw"
		case m.winner == p.side:
			v["result"] = "won"
		default:
			v["result"] = "lost"
		}
	}
	return v
}

func (w *World) sendMatch(m *match) {
	for _, o := range m.z.players {
		w.send(o.conn, map[string]any{"t": "match", "v": w.matchView(m, o)})
	}
}

// matchKill scores a kill inside a match: points in the Shrine Clash, a fallen fighter who stays down in
// the rated ones (which end when a team is beaten).
func (w *World) matchKill(m *match, killer, victim *Player, now int64) {
	ks, ki := m.at[killer.char.ID][0], m.at[killer.char.ID][1]
	vs, vi := m.at[victim.char.ID][0], m.at[victim.char.ID][1]
	m.kills[ks][ki]++
	m.deaths[vs][vi]++
	if m.mode == pvp.BG {
		m.score[ks] += pvp.BGKillPoints
		victim.deadUntil = now + pvp.BGRespawnMs
		w.sys(killer, "", fmt.Sprintf("You defeated %s: +%d points for your team.", victim.char.Name, pvp.BGKillPoints))
	} else {
		victim.deadUntil = m.endsAt + pvp.MatchEndMs + 1000 // down until the match is decided
	}
	w.sendMatch(m)
	w.checkMatch(m, now)
}

// down: nobody of the side can still fight (left, or fallen in a match without respawns).
func (w *World) wiped(m *match, s int) bool {
	for _, p := range w.matchTeam(m, s) {
		if m.mode == pvp.BG || p.alive() {
			return false
		}
	}
	return true
}

// checkMatch ends the match when a side is beaten or the Shrine Clash target is reached.
func (w *World) checkMatch(m *match, now int64) {
	if m.over {
		return
	}
	for s := range 2 {
		switch {
		case m.mode == pvp.BG && m.score[s] >= pvp.BGTarget:
			w.endMatch(m, s, now)
			return
		case len(w.matchTeam(m, 1-s)) == 0 || (m.mode != pvp.BG && w.wiped(m, 1-s)):
			w.endMatch(m, s, now)
			return
		}
	}
}

func (w *World) tickMatch(m *match, now int64) {
	if len(m.z.players) == 0 && !m.over {
		w.closeMatch(m)
		return
	}
	switch {
	case m.over:
		if now >= m.overAt+pvp.MatchEndMs {
			w.closeMatch(m)
		}
	case now >= m.endsAt:
		winner := -1
		if m.mode == pvp.BG && m.score[0] != m.score[1] {
			winner = 0
			if m.score[1] > m.score[0] {
				winner = 1
			}
		}
		w.endMatch(m, winner, now)
	case m.mode == pvp.BG && now >= m.startsAt:
		w.tickShrine(m, now)
	}
}

// tickShrine: a team alone inside the shrine ring (BG_SHRINE, shrineR tiles) holds it, and scores for it
// every BG_HOLD_EVERY_MS.
func (w *World) tickShrine(m *match, now int64) {
	c := m.z.def.Spawn
	cx, cy := gamedata.TileCenter(c.TX), gamedata.TileCenter(c.TY)
	var n [2]int
	for s := range 2 {
		for _, p := range w.matchTeam(m, s) {
			if p.alive() && math.Hypot(p.x-cx, p.y-cy) <= float64(pvp.BGShrineR*gamedata.TileSize) {
				n[s]++
			}
		}
	}
	holder := pvp.ShrineHolder(n)
	changed := holder != m.shrine
	m.shrine = holder
	if now >= m.holdAt {
		m.holdAt = now + pvp.BGHoldEveryMs
		if holder >= 0 {
			m.score[holder] += holdPoints
			changed = true
		}
	}
	if changed {
		w.sendMatch(m)
		w.checkMatch(m, now)
	}
}

// endMatch settles a match: winner is a side, or -1 for a draw.
func (w *World) endMatch(m *match, winner int, now int64) {
	m.over, m.overAt, m.winner = true, now, winner
	for s := range 2 {
		for _, p := range w.matchTeam(m, s) {
			w.matchReward(m, p, s)
		}
	}
	w.sendMatch(m)
}

func (w *World) matchReward(m *match, p *Player, s int) {
	won := m.winner == s
	switch {
	case m.mode == pvp.BG:
		honor, gold := int64(pvp.BGLoseHonor), int64(0)
		switch {
		case won:
			honor, gold = pvp.BGWinHonor, pvp.BGWinGold
			p.pvp.BgWon++
			w.track(p, "pvpwin", 1)
			w.sys(p, "", fmt.Sprintf("Victory in the Shrine Clash, %d to %d: +%d honour, +%d gold.", m.score[s], m.score[1-s], honor, gold))
		case m.winner < 0:
			w.sys(p, "", fmt.Sprintf("The Shrine Clash ended in a draw, %d to %d: +%d honour.", m.score[s], m.score[1-s], honor))
		default:
			p.pvp.BgLost++
			w.sys(p, "", fmt.Sprintf("Defeat in the Shrine Clash, %d to %d: +%d honour.", m.score[s], m.score[1-s], honor))
		}
		w.addHonor(p, honor)
		p.char.Gold += gold
		if gold > 0 {
			w.sendInv(p)
		}
	case m.winner < 0:
		w.sys(p, "", map[bool]string{true: "The rated 2v2 ended in a draw.", false: "The rated duel ended in a draw."}[m.mode == pvp.Ranked2])
	default:
		winR, loseR := m.rating[m.winner], m.rating[1-m.winner]
		d := pvp.RatingDelta(winR, loseR)
		duel := m.mode == pvp.Ranked
		if won {
			p.pvp.Rating += d
			w.addHonor(p, pvp.RankedWinHonor)
			w.ladderScore(p.char.ID, "rated", 1)
			if duel {
				p.pvp.DuelsWon++
				w.count(p, "duel", 1)
				left := ""
				if m.theyLeft {
					left = " (they left)"
				}
				w.sys(p, "", fmt.Sprintf("You won the rated duel against %s%s: rating +%d, +%d honour.", m.names[1-s][0], left, d, pvp.RankedWinHonor))
			} else {
				w.sys(p, "", fmt.Sprintf("Your team won the rated 2v2: rating +%d, +%d honour.", d, pvp.RankedWinHonor))
			}
		} else {
			p.pvp.Rating = max(0, p.pvp.Rating-d)
			w.addHonor(p, pvp.RankedLoseHonor)
			if duel {
				p.pvp.DuelsLost++
				w.sys(p, "", fmt.Sprintf("You lost the rated duel against %s: rating -%d, +%d honour.", m.names[1-s][0], d, pvp.RankedLoseHonor))
			} else {
				w.sys(p, "", fmt.Sprintf("Your team lost the rated 2v2: rating -%d, +%d honour.", d, pvp.RankedLoseHonor))
			}
		}
	}
	w.save(p.char.ID, p.progress())
}

// closeMatch sends everyone back and drops the copy of the arena.
func (w *World) closeMatch(m *match) {
	for _, p := range slices.Collect(maps.Values(m.z.players)) {
		w.outOfArena(p)
	}
	delete(w.zones, m.key)
	delete(w.matches, m.id)
}

// matchLeave is a player leaving a running match on their own, or by logging off.
func (w *World) matchLeave(p *Player) {
	m, s := p.match, p.side
	now := w.nowMs()
	if !m.over {
		m.left[p.char.ID] = true
		switch m.mode {
		case pvp.BG:
			w.sys(p, "", "You left the Shrine Clash before the end: no reward.")
		default:
			d := pvp.RatingDelta(m.rating[1-s], m.rating[s])
			p.pvp.Rating = max(0, p.pvp.Rating-d)
			if m.mode == pvp.Ranked {
				p.pvp.DuelsLost++
				w.sys(p, "", fmt.Sprintf("You left the rated duel and lost it: rating -%d.", d))
				m.theyLeft = true
			} else {
				w.sys(p, "", fmt.Sprintf("You left the rated 2v2 and lost it: rating -%d.", d))
			}
		}
		w.save(p.char.ID, p.progress())
	}
	p.match = nil
	w.outOfArena(p)
	if !m.over && len(w.matchTeam(m, 0))+len(w.matchTeam(m, 1)) > 0 {
		w.checkMatch(m, now)
	}
}

// leaveArena is called when a player logs off: out of any line and any match.
func (w *World) leaveArena(p *Player) {
	w.dropLine(p, "")
	if p.match != nil {
		w.matchLeave(p)
	}
}

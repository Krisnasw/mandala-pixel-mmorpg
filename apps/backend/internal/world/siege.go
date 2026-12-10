package world

// Guild sieges and territories. Every six hours a siege opens for 15 minutes on one of the Depths maps in turn
// (the client's siegeAt/SIEGE_EVERY_MS/SIEGE_MS). Guild members of level 30+ standing in the red ring around the
// banner score one point a second for their guild; at the end the guild with most points holds the map (the
// holder's members get +30% EXP and +10% item drops there). A member who stays a minute in the ring has
// joined and takes the siege's Guild Points (4 a day). Holders are kept in Postgres (territories).
// shortcut: a siege's running scores live in memory, so a restart in the middle of one drops them (the
// holder is kept); the market tax treasury and prize for siege wins, the territory ranking board and the
// ascension-path-aware "joined" missions are not built; ties go to the holder, then the lower guild id.

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

const (
	siegeStepMs = 1000 // scoring and presence tick
	siegeSendMs = 5000 // how often the running scores are resent
)

// territory is the guild holding a Depths map.
type territory struct {
	guild  int64
	since  int64 // ms
	streak int   // sieges held in a row
}

// siegeRun is the siege in progress.
type siegeRun struct {
	zone       string
	start, end int64
	pts        map[int64]int  // guild -> points
	secs       map[int64]int  // character -> seconds in the ring
	joined     map[int64]bool // characters who reached the presence time
	stepAt     int64
	sentAt     int64
}

// siegeAt is the client's Gq: the siege slot of a moment, and whether it is open.
func (w *World) siegeAt(now int64) (zone string, start, end int64, open bool) {
	s := &w.deps.Data.Siege
	if len(s.Zones) == 0 || s.EveryMs <= 0 {
		return "", 0, 0, false
	}
	n := now / s.EveryMs
	start = n * s.EveryMs
	return s.Zones[n%int64(len(s.Zones))], start, start + s.Ms, now-start < s.Ms
}

// LoadTerritories reads the holders of the Depths maps; call it once after LoadGuilds.
func (w *World) LoadTerritories(ctx context.Context) error {
	if w.deps.Season == nil {
		return nil
	}
	list, err := w.deps.Season.Territories(ctx)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, t := range list {
		w.terr[t.Zone] = &territory{guild: t.GuildID, since: t.Since, streak: t.Streak}
	}
	return nil
}

// heldBy is how many Depths maps a guild holds.
func (w *World) heldBy(guild int64) int {
	n := 0
	for _, t := range w.terr {
		if t.guild == guild && w.guilds[guild] != nil {
			n++
		}
	}
	return n
}

// terrBonus is the EXP (or item drop) bonus the territory gives p here: the holder's members get it on the
// held map (the client's territoryBuffs).
func (w *World) terrBonus(p *Player, drop bool) float64 {
	t := w.terr[p.zone.def.ID]
	if t == nil || t.guild != w.guildOfChar[p.char.ID] || w.guilds[t.guild] == nil {
		return 0
	}
	if drop {
		return w.deps.Data.Siege.Drop
	}
	return w.deps.Data.Siege.Exp
}

// territoryMsg is the {t:"territory"} message: the held maps with their guild.
func (w *World) territoryMsg() map[string]any {
	held := []map[string]any{}
	for zone, t := range w.terr {
		if g := w.guilds[t.guild]; g != nil {
			held = append(held, map[string]any{"zone": zone, "guild": g.ID, "tag": g.Tag, "name": g.Name, "since": t.since})
		}
	}
	slices.SortFunc(held, func(a, b map[string]any) int { return compareStr(a["zone"].(string), b["zone"].(string)) })
	return map[string]any{"t": "territory", "held": held, "factions": map[string]string{}}
}

func compareStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func (w *World) sendTerritory(p *Player) {
	if p != nil {
		w.send(p.conn, w.territoryMsg())
		return
	}
	for _, o := range w.players {
		w.send(o.conn, w.territoryMsg())
	}
}

// siegeMsg is the {t:"siege"} message: the running siege with its scores best first, or null.
func (w *World) siegeMsg() map[string]any {
	s := w.siege
	if s == nil {
		return map[string]any{"t": "siege", "siege": nil}
	}
	scores := []map[string]any{}
	for _, g := range w.siegeRanked(s) {
		scores = append(scores, map[string]any{"guild": g.ID, "tag": g.Tag, "points": s.pts[g.ID]})
	}
	v := map[string]any{"zone": s.zone, "start": s.start, "end": s.end, "scores": scores}
	if t := w.terr[s.zone]; t != nil {
		if g := w.guilds[t.guild]; g != nil {
			v["holder"], v["holderName"], v["holderSince"] = g.Tag, g.Name, t.since
		}
	}
	return map[string]any{"t": "siege", "siege": v}
}

// siegeRanked lists the guilds that scored, best first; the holder wins a tie, then the lower id.
func (w *World) siegeRanked(s *siegeRun) []*guild {
	var out []*guild
	for id := range s.pts {
		if g := w.guilds[id]; g != nil {
			out = append(out, g)
		}
	}
	holder := int64(0)
	if t := w.terr[s.zone]; t != nil {
		holder = t.guild
	}
	slices.SortFunc(out, func(a, b *guild) int {
		switch {
		case s.pts[a.ID] != s.pts[b.ID]:
			return s.pts[b.ID] - s.pts[a.ID]
		case a.ID == holder:
			return -1
		case b.ID == holder:
			return 1
		}
		return int(a.ID - b.ID)
	})
	return out
}

func (w *World) annGuild(text string, guild int64) {
	msg := map[string]any{"t": "ann", "cue": "worldboss", "w": map[string]any{"seq": 0, "cat": "guild", "lvl": "banner", "text": text, "g": guild}}
	for _, o := range w.players {
		w.send(o.conn, msg)
	}
}

func (w *World) zoneName(id string) string {
	if z := w.deps.Data.Zones[id]; z != nil {
		return z.Name
	}
	return id
}

// tickSiege opens, scores and ends sieges by the clock.
func (w *World) tickSiege(now int64) {
	zone, start, _, open := w.siegeAt(now)
	if s := w.siege; s != nil && (!open || s.start != start) {
		w.endSiege()
	}
	if !open {
		return
	}
	if w.siege == nil {
		w.siege = &siegeRun{zone: zone, start: start, end: start + w.deps.Data.Siege.Ms, pts: map[int64]int{},
			secs: map[int64]int{}, joined: map[int64]bool{}, stepAt: now, sentAt: now}
		w.annGuild(fmt.Sprintf("A siege begins in %s! Guilds, gather at the banner in the world boss arena.", w.zoneName(zone)), 0)
		w.broadcastSiege()
		return
	}
	s := w.siege
	for ; now-s.stepAt >= siegeStepMs; s.stepAt += siegeStepMs {
		w.siegeStep(s)
	}
	if now-s.sentAt >= siegeSendMs {
		s.sentAt = now
		w.broadcastSiege()
	}
}

func (w *World) broadcastSiege() {
	msg := w.siegeMsg()
	for _, o := range w.players {
		w.send(o.conn, msg)
	}
}

// inRing reports whether p stands in the capture ring around the banner (the client's inSiegeArea).
func (w *World) inRing(p *Player) bool {
	d := &w.deps.Data.Siege
	t := float64(gamedata.TileSize)
	return math.Hypot(p.x-(float64(d.Banner.TX)*t+t/2), p.y-(float64(d.Banner.TY)*t+t/2)) <= d.Radius*t
}

// siegeStep scores one second: a point for the guild of every living member of level 30+ in the ring.
func (w *World) siegeStep(s *siegeRun) {
	z := w.zones[s.zone]
	if z == nil {
		return
	}
	d := &w.deps.Data.Siege
	for _, p := range z.players {
		g := w.guildOf(p)
		if g == nil || p.char.Level < d.Level || !p.alive() || !w.inRing(p) {
			continue
		}
		s.pts[g.ID]++
		if s.secs[p.char.ID]++; s.secs[p.char.ID] >= d.PresenceS && !s.joined[p.char.ID] {
			s.joined[p.char.ID] = true
			w.siegeJoined(p, g, s)
		}
	}
}

// siegeJoined gives the siege's Guild Points to a member who held the ring long enough (the client's eventGP:
// at most Guild.EventPerDay a day, once per siege) and remembers it in life.ev.sk.
func (w *World) siegeJoined(p *Player, g *guild, s *siegeRun) {
	st, now := &p.life.GP, w.nowMs()
	st.roll(now, g.ID)
	p.life.SK = s.end
	n := w.deps.Data.Guild.GP.Event
	day := profession.Day(now)
	if st.Ed != day {
		st.En = 0
	}
	if st.Ek == float64(s.end) || st.En >= w.deps.Data.Guild.EventPerDay {
		n = 0
	} else {
		st.Ek, st.Ed = float64(s.end), day
		st.En++
		st.Ev++
		st.W.Ev++
		st.award(n)
	}
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	if n > 0 {
		w.sys(p, "", fmt.Sprintf("You took part in the guild siege: +%d Guild Points.", n))
	} else {
		w.sys(p, "", "You took part in the guild siege.")
	}
}

// endSiege names the winner, moves the territory and tells everyone.
func (w *World) endSiege() {
	s := w.siege
	w.siege = nil
	name := w.zoneName(s.zone)
	ranked := w.siegeRanked(s)
	if len(ranked) == 0 {
		w.annGuild(fmt.Sprintf("The siege of %s ends with no guild at the banner.", name), 0)
	} else {
		g := ranked[0]
		t := w.terr[s.zone]
		if t != nil && t.guild == g.ID {
			t.streak++
			w.annGuild(fmt.Sprintf("[%s] %s holds %s.", g.Tag, g.Name, name), g.ID)
			if t.streak >= 2 {
				w.annGuild(fmt.Sprintf("[%s] %s has held %s for %d sieges in a row!", g.Tag, g.Name, name, t.streak), g.ID)
			}
		} else {
			t = &territory{guild: g.ID, since: s.end, streak: 1}
			w.terr[s.zone] = t
			w.annGuild(fmt.Sprintf("[%s] %s has taken %s!", g.Tag, g.Name, name), g.ID)
		}
		if st := w.deps.Season; st != nil {
			e := entities.Territory{Zone: s.zone, GuildID: g.ID, Since: t.since, Streak: t.streak}
			w.enqueue("territory", func(ctx context.Context) error { return st.SaveTerritory(ctx, e) })
		}
		w.sendTerritory(nil)
	}
	w.broadcastSiege()
}

package world

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/guildbank"
)

// Guilds are all loaded at start and the world is their authority; every change is written through
// an ordered queue, so writes land in the order they happened and never block the lock.
// The guild economy (bank, buildings, tier, level, Guild Points, shop) is in guildeco.go.

const (
	guildCreateCost  = 1000 // the client's GUILD_CREATE_COST
	guildCreateLevel = 5    // GUILD_CREATE_LEVEL
	guildApplyMax    = 3    // GUILD_APPLY_MAX
	guildDescMax     = 160  // GUILD_DESC_MAX
	guildMotdMax     = 200  // GUILD_MOTD_MAX
	guildInviteMs    = 60_000
	guildEmblemKinds = 8 // GUILD_EMBLEM_SHAPES and GUILD_EMBLEM_COLORS both have 8
)

// Ranks: 0 leader, 1 officer, 2 member, 3 recruit (GUILD_RANKS). An action is allowed when the rank is
// at most its GUILD_PERMS value.
const (
	rankLeader  = 0
	rankOfficer = 1
	rankRecruit = 3
	permInvite  = 1 // invite, kick, motd, review (GUILD_RECRUIT_RANK), recruit settings
)

var (
	guildNameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z ']{2,23}$`) // GUILD_NAME
	guildTagRe  = regexp.MustCompile(`^[A-Z0-9]{2,4}$`)            // GUILD_TAG

	errGuildName     = errors.New("Guild names are 3-24 letters, spaces or apostrophes, starting with a letter")
	errGuildTag      = errors.New("Tags are 2-4 capital letters or digits")
	errGuildEmblem   = errors.New("Pick an emblem whose colour differs from its background")
	errGuildTaken    = errors.New("That guild name or tag is taken")
	errGuildLevel    = errors.New("You need level 5 to found a guild")
	errInGuild       = errors.New("You are already in a guild")
	errNoGuild       = errors.New("You are not in a guild")
	errGuildRank     = errors.New("Your rank can't do that")
	errGuildFull     = errors.New("The guild is full")
	errGuildMinLevel = errors.New("This guild asks for a higher level")
	errGuildApplied  = errors.New("You can wait on at most 3 guilds at once; cancel an application first")
	errLeaderLeave   = errors.New("Hand the guild to another member or disband it first")
	errGuildConfirm  = errors.New("Type the guild's name to disband it")
	errNoGuildFound  = errors.New("No such guild")
)

type guildMember struct {
	id    int64
	name  string
	level int
	rank  int
	at    time.Time
}

type guild struct {
	entities.Guild
	members    []*guildMember // join order
	apps       []*guildMember
	buildings  map[string]int // building -> level
	log        []guildLogLine // newest first
	unsaved    int64          // guild EXP gained since the last write
	goals      goalState      // this week's weekly goals (journal.go)
	goalsAt    int64          // when the goals were last written (ms)
	goalsDirty bool
}

func (g *guild) member(id int64) *guildMember {
	for _, m := range g.members {
		if m.id == id {
			return m
		}
	}
	return nil
}

// guildStore persists guilds (the postgres game repository).
type guildStore interface {
	LoadGuilds(ctx context.Context) ([]entities.Guild, []entities.GuildMember, []entities.GuildMember, error)
	SaveGuild(ctx context.Context, g entities.Guild) error
	DeleteGuild(ctx context.Context, id int64) error
	SetGuildMember(ctx context.Context, m entities.GuildMember) error
	RemoveGuildMember(ctx context.Context, characterID int64) error
	AddGuildApp(ctx context.Context, a entities.GuildMember) error
	RemoveGuildApp(ctx context.Context, guildID, characterID int64) error
	GuildLogs(ctx context.Context, perGuild int) ([]entities.GuildLog, error)
	SaveGuildEconomy(ctx context.Context, g entities.Guild) error
}

// writeQueue runs store writes one at a time, in order, off the world lock.
type writeQueue struct {
	mu   sync.Mutex
	q    []func(context.Context) error
	busy bool
}

func (w *World) persist(what string, fn func(ctx context.Context) error) {
	if w.deps.Guilds == nil {
		return
	}
	w.enqueue(what, fn)
}

// enqueue adds a write to the ordered queue; guild and market writes share it.
func (w *World) enqueue(what string, fn func(ctx context.Context) error) {
	w.wq.mu.Lock()
	defer w.wq.mu.Unlock()
	w.wq.q = append(w.wq.q, func(ctx context.Context) error {
		if err := fn(ctx); err != nil {
			w.deps.Log.Printf("world: %s: %v", what, err)
		}
		return nil
	})
	if !w.wq.busy {
		w.wq.busy = true
		w.saves.Add(1)
		go w.drain()
	}
}

func (w *World) drain() {
	defer w.saves.Done()
	for {
		w.wq.mu.Lock()
		if len(w.wq.q) == 0 {
			w.wq.busy = false
			w.wq.mu.Unlock()
			return
		}
		fn := w.wq.q[0]
		w.wq.q = w.wq.q[1:]
		w.wq.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), saveTimout)
		_ = fn(ctx)
		cancel()
	}
}

// LoadGuilds reads every guild into the world; call it once before players join.
func (w *World) LoadGuilds(ctx context.Context) error {
	if w.deps.Guilds == nil {
		return nil
	}
	gs, ms, as, err := w.deps.Guilds.LoadGuilds(ctx)
	if err != nil {
		return err
	}
	logs, err := w.deps.Guilds.GuildLogs(ctx, guildbank.LogKeep)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, e := range gs {
		g := &guild{Guild: e}
		w.fitGuild(g)
		w.guilds[e.ID] = g
		w.guildSeq = max(w.guildSeq, e.ID)
	}
	for _, l := range logs { // oldest first, so each guild's newest line ends up first
		if g := w.guilds[l.GuildID]; g != nil {
			g.log = append([]guildLogLine{{l.Text, l.At}}, g.log...)
		}
	}
	for _, m := range ms {
		if g := w.guilds[m.GuildID]; g != nil {
			g.members = append(g.members, &guildMember{id: m.CharacterID, name: m.Name, level: m.Level, rank: m.Rank, at: m.At})
			w.guildOfChar[m.CharacterID] = g.ID
		}
	}
	for _, a := range as {
		if g := w.guilds[a.GuildID]; g != nil {
			g.apps = append(g.apps, &guildMember{id: a.CharacterID, name: a.Name, level: a.Level, rank: rankRecruit, at: a.At})
		}
	}
	for _, g := range w.guilds { // a leader whose character was deleted: the longest member leads
		if len(g.members) > 0 && !slices.ContainsFunc(g.members, func(m *guildMember) bool { return m.rank == rankLeader }) {
			g.members[0].rank = rankLeader
			w.persistMember(g, g.members[0])
		}
	}
	return nil
}

func (w *World) guildOf(p *Player) *guild { return w.guilds[w.guildOfChar[p.char.ID]] }

type guildEmblem struct {
	Shape int `json:"shape"`
	Color int `json:"color"`
	Bg    int `json:"bg"`
}

// guildOp handles {t:"guild", op, ...}.
func (w *World) guildOp(p *Player, in Input) {
	if err := w.guildDo(p, in); err != nil {
		w.refuse(p, err)
	}
}

func (w *World) guildDo(p *Player, in Input) error {
	g, now := w.guildOf(p), w.deps.Now()
	var me *guildMember
	if g != nil {
		me = g.member(p.char.ID)
	}
	can := func(perm int) error {
		switch {
		case g == nil || me == nil:
			return errNoGuild
		case me.rank > perm:
			return errGuildRank
		}
		return nil
	}
	switch in.Op {
	case "dir":
		w.sendGuildDir(p)
		return nil
	case "create":
		return w.createGuild(p, in, now)
	case "apply":
		return w.guildApply(p, in.ID, now)
	case "cancel":
		if t := w.guilds[in.ID]; t != nil {
			w.dropApp(t, p.char.ID)
		}
		w.sendGuildDir(p)
		return nil
	case "accept":
		inv, ok := w.guildInvites[p.char.ID]
		delete(w.guildInvites, p.char.ID)
		t := w.guilds[inv.party]
		switch {
		case !ok || w.nowMs() > inv.until || t == nil:
			return errNoInvite
		case g != nil:
			return errInGuild
		case len(t.members) >= w.guildCap(t):
			return errGuildFull
		}
		w.joinGuild(t, p, now)
		return nil
	case "decline":
		delete(w.guildInvites, p.char.ID)
		return nil
	}
	if g == nil {
		return errNoGuild
	}
	switch in.Op {
	case "invite":
		if err := can(permInvite); err != nil {
			return err
		}
		o := w.playerByName(in.Name)
		switch {
		case o == nil:
			return errNoPlayer
		case w.guildOf(o) != nil:
			return errInGuild
		case len(g.members) >= w.guildCap(g):
			return errGuildFull
		}
		w.guildInvites[o.char.ID] = invite{party: g.ID, from: p.char.ID, until: w.nowMs() + guildInviteMs}
		w.send(o.conn, map[string]any{"t": "ginv", "guild": g.Name, "tag": g.Tag, "from": p.char.Name, "ms": guildInviteMs})
		w.sys(p, "", "Invited "+o.char.Name)
	case "review":
		if err := can(permInvite); err != nil {
			return err
		}
		i := slices.IndexFunc(g.apps, func(a *guildMember) bool { return a.id == in.ID })
		if i < 0 {
			return errNoPlayer
		}
		a := g.apps[i]
		if !in.Accept {
			w.dropApp(g, a.id)
			w.sendGuild(g)
			return nil
		}
		if len(g.members) >= w.guildCap(g) {
			return errGuildFull
		}
		if w.guildOfChar[a.id] != 0 { // joined another guild meanwhile
			w.dropApp(g, a.id)
			w.sendGuild(g)
			return errInGuild
		}
		if o := w.players[a.id]; o != nil {
			w.joinGuild(g, o, now)
		} else {
			w.addMember(g, &guildMember{id: a.id, name: a.name, level: a.level, rank: rankRecruit, at: now})
			w.sendGuild(g)
		}
	case "recruit":
		if err := can(permInvite); err != nil {
			return err
		}
		if err := setRecruit(g, in); err != nil {
			return err
		}
		w.saveGuild(g)
		w.sendGuild(g)
	case "motd":
		if err := can(permInvite); err != nil {
			return err
		}
		g.Motd = clip(strings.TrimSpace(in.Text), guildMotdMax)
		w.saveGuild(g)
		w.sendGuild(g)
	case "kick":
		if err := can(permInvite); err != nil {
			return err
		}
		t := g.member(in.ID)
		switch {
		case t == nil:
			return errNoPlayer
		case t.rank <= me.rank:
			return errGuildRank
		}
		w.removeMember(g, t.id)
	case "rank":
		if err := can(rankLeader); err != nil {
			return err
		}
		t := g.member(in.ID)
		if t == nil || t == me || in.Rank < rankOfficer || in.Rank > rankRecruit {
			return errGuildRank
		}
		t.rank = in.Rank
		w.persistMember(g, t)
		w.sendGuild(g)
	case "transfer":
		if err := can(rankLeader); err != nil {
			return err
		}
		t := g.member(in.ID)
		if t == nil || t == me {
			return errNoPlayer
		}
		t.rank, me.rank = rankLeader, rankOfficer
		w.persistMember(g, t)
		w.persistMember(g, me)
		w.sendGuild(g)
	case "leave":
		if me.rank == rankLeader && len(g.members) > 1 {
			return errLeaderLeave
		}
		if len(g.members) == 1 {
			w.disband(g)
			return nil
		}
		w.removeMember(g, p.char.ID)
	case "deposit":
		return w.guildDeposit(p, g, me, in.Gold)
	case "build":
		if err := can(permInvite); err != nil { // the client's can(rank, "motd")
			return err
		}
		return w.guildBuild(p, g, me, in.B)
	case "tier":
		return w.guildTierUp(p, g, me)
	case "checkin":
		return w.guildCheckin(p, g)
	case "donate":
		return w.guildDonate(p, g, me)
	case "gbuy":
		return w.guildShopBuy(p, in.Line, in.Qty)
	case "disband":
		if err := can(rankLeader); err != nil {
			return err
		}
		if !strings.EqualFold(strings.TrimSpace(in.Confirm), g.Name) {
			return errGuildConfirm
		}
		w.disband(g)
	default:
		return errNotYet
	}
	return nil
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// setRecruit applies the client's cleanRecruit and cleanMinLevel, and a description.
func setRecruit(g *guild, in Input) error {
	g.Recruit = "approval"
	if in.Mode == "auto" || in.Recruit == "auto" {
		g.Recruit = "auto"
	}
	g.MinLevel = min(200, max(1, in.MinLevel))
	if utf8.RuneCountInString(in.Desc) > guildDescMax {
		return errMailBody
	}
	g.Desc = strings.TrimSpace(in.Desc)
	return nil
}

func (w *World) createGuild(p *Player, in Input, now time.Time) error {
	name, tag := strings.TrimSpace(in.Name), strings.ToUpper(strings.TrimSpace(in.Tag))
	var em guildEmblem
	switch {
	case w.guildOf(p) != nil:
		return errInGuild
	case p.char.Level < guildCreateLevel:
		return errGuildLevel
	case !guildNameRe.MatchString(name):
		return errGuildName
	case !guildTagRe.MatchString(tag):
		return errGuildTag
	case in.Emblem == nil || json.Unmarshal(in.Emblem, &em) != nil || em.Shape < 0 || em.Shape >= guildEmblemKinds ||
		em.Color < 0 || em.Color >= guildEmblemKinds || em.Bg < 0 || em.Bg >= guildEmblemKinds || em.Color == em.Bg:
		return errGuildEmblem
	case p.char.Gold < guildCreateCost:
		return errNoGold
	}
	for _, o := range w.guilds {
		if strings.EqualFold(o.Name, name) || o.Tag == tag {
			return errGuildTaken
		}
	}
	w.guildSeq++
	raw, _ := json.Marshal(em)
	g := &guild{Guild: entities.Guild{ID: w.guildSeq, Name: name, Tag: tag, Emblem: raw, CreatedAt: now, Tier: 1, Level: 1}}
	w.fitGuild(g)
	if err := setRecruit(g, in); err != nil {
		w.guildSeq--
		return err
	}
	w.guilds[g.ID] = g
	p.char.Gold -= guildCreateCost
	w.sendInv(p)
	w.save(p.char.ID, p.progress())
	w.saveGuild(g)
	w.addMember(g, &guildMember{id: p.char.ID, name: p.char.Name, level: p.char.Level, rank: rankLeader, at: now})
	w.sendGuild(g)
	return nil
}

func (w *World) guildApply(p *Player, id int64, now time.Time) error {
	g := w.guilds[id]
	applied := 0
	for _, o := range w.guilds {
		if slices.ContainsFunc(o.apps, func(a *guildMember) bool { return a.id == p.char.ID }) {
			applied++
		}
	}
	switch {
	case g == nil:
		return errNoGuildFound
	case w.guildOf(p) != nil:
		return errInGuild
	case p.char.Level < g.MinLevel:
		return errGuildMinLevel
	case len(g.members) >= w.guildCap(g):
		return errGuildFull
	case g.Recruit == "auto":
		w.joinGuild(g, p, now)
		return nil
	case slices.ContainsFunc(g.apps, func(a *guildMember) bool { return a.id == p.char.ID }):
		return errors.New("You have already applied to this guild")
	case applied >= guildApplyMax:
		return errGuildApplied
	}
	a := &guildMember{id: p.char.ID, name: p.char.Name, level: p.char.Level, rank: rankRecruit, at: now}
	g.apps = append(g.apps, a)
	w.persist("guild apply", func(ctx context.Context) error {
		return w.deps.Guilds.AddGuildApp(ctx, entities.GuildMember{GuildID: g.ID, CharacterID: a.id, At: a.at})
	})
	w.sendGuildDir(p)
	w.sendGuild(g)
	return nil
}

func (w *World) joinGuild(g *guild, p *Player, now time.Time) {
	w.addMember(g, &guildMember{id: p.char.ID, name: p.char.Name, level: p.char.Level, rank: rankRecruit, at: now})
	w.sendGuild(g)
}

// addMember puts a member in the guild and drops their applications everywhere.
func (w *World) addMember(g *guild, m *guildMember) {
	for _, o := range w.guilds {
		if o != g {
			o.apps = slices.DeleteFunc(o.apps, func(a *guildMember) bool { return a.id == m.id })
		}
	}
	g.apps = slices.DeleteFunc(g.apps, func(a *guildMember) bool { return a.id == m.id })
	g.members = append(g.members, m)
	w.guildOfChar[m.id] = g.ID
	w.persistMember(g, m)
	w.refreshStats(m.id)
}

func (w *World) removeMember(g *guild, id int64) {
	g.members = slices.DeleteFunc(g.members, func(m *guildMember) bool { return m.id == id })
	delete(w.guildOfChar, id)
	w.refreshStats(id)
	w.persist("guild remove", func(ctx context.Context) error { return w.deps.Guilds.RemoveGuildMember(ctx, id) })
	if o := w.players[id]; o != nil {
		w.send(o.conn, map[string]any{"t": "guild", "guild": nil, "rank": nil})
	}
	w.sendGuild(g)
}

func (w *World) dropApp(g *guild, id int64) {
	g.apps = slices.DeleteFunc(g.apps, func(a *guildMember) bool { return a.id == id })
	w.persist("guild app", func(ctx context.Context) error { return w.deps.Guilds.RemoveGuildApp(ctx, g.ID, id) })
}

func (w *World) disband(g *guild) {
	delete(w.guilds, g.ID)
	for _, m := range g.members {
		delete(w.guildOfChar, m.id)
		w.refreshStats(m.id)
		if o := w.players[m.id]; o != nil {
			w.send(o.conn, map[string]any{"t": "guild", "guild": nil, "rank": nil})
			w.sys(o, "", g.Name+" was disbanded")
		}
	}
	w.persist("guild disband", func(ctx context.Context) error { return w.deps.Guilds.DeleteGuild(ctx, g.ID) })
}

func (w *World) persistMember(g *guild, m *guildMember) {
	e := entities.GuildMember{GuildID: g.ID, CharacterID: m.id, Rank: m.rank, At: m.at}
	w.persist("guild member", func(ctx context.Context) error { return w.deps.Guilds.SetGuildMember(ctx, e) })
}

func (w *World) saveGuild(g *guild) {
	e := g.Guild
	w.persist("guild save", func(ctx context.Context) error { return w.deps.Guilds.SaveGuild(ctx, e) })
}

func (w *World) playerByName(name string) *Player {
	name = strings.TrimSpace(name)
	for _, o := range w.players {
		if strings.EqualFold(o.char.Name, name) {
			return o
		}
	}
	return nil
}

// guildView is the client's hud.guild.
func (w *World) guildView(g *guild, rank int) map[string]any {
	members := make([]map[string]any, 0, len(g.members))
	for _, m := range g.members {
		v := map[string]any{"id": m.id, "name": m.name, "level": m.level, "rank": m.rank, "online": false}
		if o := w.players[m.id]; o != nil {
			m.level = o.char.Level
			v["level"], v["online"] = m.level, true
		}
		members = append(members, v)
	}
	apps := []map[string]any{}
	if rank <= permInvite {
		for _, a := range g.apps {
			apps = append(apps, map[string]any{"id": a.id, "name": a.name, "level": a.level, "at": a.at.UnixMilli()})
		}
	}
	log := make([]map[string]any, 0, len(g.log))
	for _, l := range g.log {
		log = append(log, map[string]any{"text": l.text, "at": l.at.UnixMilli()})
	}
	return map[string]any{"id": g.ID, "name": g.Name, "tag": g.Tag, "emblem": g.Emblem, "desc": g.Desc,
		"recruit": g.Recruit, "minLevel": g.MinLevel, "motd": g.Motd, "members": members, "apps": apps,
		"capacity": w.guildCap(g), "level": g.Level, "exp": g.Exp, "next": w.guildNext(g), "points": w.guildPoints(g),
		"tier": g.Tier, "bank": g.Bank, "buildings": g.buildings, "goals": w.goalsView(g), "log": log}
}

// sendGuild sends the guild to its online members, each with their rank.
func (w *World) sendGuild(g *guild) {
	for _, m := range g.members {
		if o := w.players[m.id]; o != nil {
			w.send(o.conn, map[string]any{"t": "guild", "guild": w.guildView(g, m.rank), "rank": m.rank})
		}
	}
}

// sendGuildDir is the guild finder: every guild, and the ones p has applied to.
func (w *World) sendGuildDir(p *Player) {
	rows := []map[string]any{}
	applied := []int64{}
	for _, g := range w.guilds {
		rows = append(rows, map[string]any{"id": g.ID, "name": g.Name, "tag": g.Tag, "emblem": g.Emblem,
			"desc": g.Desc, "recruit": g.Recruit, "minLevel": g.MinLevel, "members": len(g.members),
			"capacity": w.guildCap(g), "level": g.Level, "gpWeek": 0})
		if slices.ContainsFunc(g.apps, func(a *guildMember) bool { return a.id == p.char.ID }) {
			applied = append(applied, g.ID)
		}
	}
	slices.SortFunc(rows, func(a, b map[string]any) int { return int(b["members"].(int) - a["members"].(int)) })
	w.send(p.conn, map[string]any{"t": "gdir", "rows": rows, "applied": applied})
}

// guildPresence tells p's online guildmates that p came online or went offline.
func (w *World) guildPresence(p *Player, on bool) {
	g := w.guildOf(p)
	if g == nil {
		return
	}
	ids := []int64{p.char.ID}
	msg := map[string]any{"t": "presence", "on": []int64{}, "off": ids}
	if on {
		msg = map[string]any{"t": "presence", "on": ids, "off": []int64{}}
	}
	for _, m := range g.members {
		if o := w.players[m.id]; o != nil && o != p {
			w.send(o.conn, msg)
		}
	}
}

func (w *World) guildChat(p *Player, text string) {
	g := w.guildOf(p)
	if g == nil {
		w.refuse(p, errNoGuild)
		return
	}
	msg := map[string]any{"t": "chat", "ch": "guild", "from": p.char.Name, "id": p.char.ID, "text": text}
	for _, m := range g.members {
		if o := w.players[m.id]; o != nil {
			w.send(o.conn, msg)
		}
	}
}

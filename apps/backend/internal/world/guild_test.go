package world

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/guildbank"
)

// fakeGuilds is the guild store in memory.
type fakeGuilds struct {
	mu      sync.Mutex
	guilds  map[int64]entities.Guild
	members map[int64]entities.GuildMember
	apps    map[[2]int64]entities.GuildMember
	logs    []entities.GuildLog
	saved   map[int64]entities.CharacterProgress // what Commit stored for each character
}

func newFakeGuilds() *fakeGuilds {
	return &fakeGuilds{guilds: map[int64]entities.Guild{}, members: map[int64]entities.GuildMember{},
		apps: map[[2]int64]entities.GuildMember{}, saved: map[int64]entities.CharacterProgress{}}
}

func (f *fakeGuilds) GuildLogs(context.Context, int) ([]entities.GuildLog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logs, nil
}

func (f *fakeGuilds) SaveGuildEconomy(_ context.Context, e entities.Guild) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	g := f.guilds[e.ID]
	g.Tier, g.Level, g.Exp, g.Buildings = e.Tier, e.Level, e.Exp, e.Buildings
	f.guilds[e.ID] = g
	return nil
}

// Commit is the guildbank usecase in memory: it applies a change whole.
func (f *fakeGuilds) Commit(ctx context.Context, c guildbank.Change) error {
	if c.Progress != nil {
		f.mu.Lock()
		f.saved[c.Progress.ID] = c.Progress.Progress
		f.mu.Unlock()
	}
	if c.Eco != nil {
		_ = f.SaveGuildEconomy(ctx, *c.Eco)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	g := f.guilds[c.GuildID]
	g.Bank += c.Bank
	f.guilds[c.GuildID] = g
	if c.Log != "" {
		f.logs = append(f.logs, entities.GuildLog{GuildID: c.GuildID, Text: c.Log})
	}
	return nil
}

func (f *fakeGuilds) LoadGuilds(context.Context) ([]entities.Guild, []entities.GuildMember, []entities.GuildMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var gs []entities.Guild
	var ms, as []entities.GuildMember
	for _, g := range f.guilds {
		gs = append(gs, g)
	}
	for _, m := range f.members {
		ms = append(ms, m)
	}
	for _, a := range f.apps {
		as = append(as, a)
	}
	return gs, ms, as, nil
}
func (f *fakeGuilds) SaveGuild(_ context.Context, g entities.Guild) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.guilds[g.ID] = g
	return nil
}
func (f *fakeGuilds) DeleteGuild(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.guilds, id)
	for k, m := range f.members {
		if m.GuildID == id {
			delete(f.members, k)
		}
	}
	return nil
}
func (f *fakeGuilds) SetGuildMember(_ context.Context, m entities.GuildMember) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m.Name = map[int64]string{1: "Tess", 2: "Bran"}[m.CharacterID]
	f.members[m.CharacterID] = m
	for k := range f.apps {
		if k[1] == m.CharacterID {
			delete(f.apps, k)
		}
	}
	return nil
}
func (f *fakeGuilds) RemoveGuildMember(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.members, id)
	return nil
}
func (f *fakeGuilds) AddGuildApp(_ context.Context, a entities.GuildMember) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.apps[[2]int64{a.GuildID, a.CharacterID}] = a
	return nil
}
func (f *fakeGuilds) RemoveGuildApp(_ context.Context, g, c int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.apps, [2]int64{g, c})
	return nil
}

var emblem = json.RawMessage(`{"shape":1,"color":0,"bg":3}`)

func guildOfTwo(t *testing.T) (*World, *fakeGuilds, *Player, *Player, *fakeConn, *fakeConn) {
	t.Helper()
	w, _, c := setup(t)
	store := newFakeGuilds()
	w.deps.Guilds, w.deps.GuildBank = store, store
	c.Level, c.Gold = 10, 5000
	ca, cb := &fakeConn{}, &fakeConn{}
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name, c2.Gold = 2, "u-2", "Bran", 0
	b := w.Join(cb, c2)

	w.Handle(a, Input{T: "guild", Op: "create", Name: "Night Owls", Tag: "nite", Emblem: json.RawMessage(`{"shape":1,"color":2,"bg":2}`)})
	if ca.last("no")["why"] != errGuildEmblem.Error() {
		t.Fatal("colour and background differ")
	}
	w.Handle(a, Input{T: "guild", Op: "create", Name: "Night Owls", Tag: "nite", Emblem: emblem, MinLevel: 3})
	if a.char.Gold != 4000 || ca.last("guild")["rank"] != 0.0 {
		t.Fatalf("founded for 1000 gold, as leader: %d %v", a.char.Gold, ca.last("no"))
	}
	w.Handle(b, Input{T: "guild", Op: "create", Name: "night owls", Tag: "XX", Emblem: emblem})
	if cb.last("no")["why"] != errNoGold.Error() {
		t.Fatal("Bran can't afford one")
	}
	w.Handle(b, Input{T: "guild", Op: "dir"})
	rows := cb.last("gdir")["rows"].([]any)
	gid := int64(rows[0].(map[string]any)["id"].(float64))
	w.Handle(b, Input{T: "guild", Op: "apply", ID: gid})
	g := w.guilds[gid]
	if len(g.apps) != 1 {
		t.Fatal("Bran applied")
	}
	w.Handle(a, Input{T: "guild", Op: "review", ID: b.char.ID, Accept: true})
	if w.guildOf(b) != g || cb.last("guild")["rank"] != 3.0 {
		t.Fatal("accepted as a recruit")
	}
	return w, store, a, b, ca, cb
}

func TestGuildRanksKickChatAndDisband(t *testing.T) {
	w, _, a, b, ca, cb := guildOfTwo(t)
	g := w.guildOf(a)
	w.Handle(b, Input{T: "guild", Op: "kick", ID: a.char.ID})
	if cb.last("no")["why"] != errGuildRank.Error() {
		t.Fatal("recruits don't kick")
	}
	w.Handle(a, Input{T: "guild", Op: "rank", ID: b.char.ID, Rank: 1})
	if g.member(b.char.ID).rank != 1 {
		t.Fatal("promoted to officer")
	}
	w.Handle(b, Input{T: "chat", Ch: "guild", Text: "hey"})
	if ca.last("chat")["ch"] != "guild" {
		t.Fatal("guild chat")
	}
	w.Handle(a, Input{T: "guild", Op: "leave"})
	if ca.last("no")["why"] != errLeaderLeave.Error() {
		t.Fatal("the leader hands over first")
	}
	w.Handle(a, Input{T: "guild", Op: "transfer", ID: b.char.ID})
	if g.member(b.char.ID).rank != 0 || g.member(a.char.ID).rank != 1 {
		t.Fatal("transferred")
	}
	w.Handle(b, Input{T: "guild", Op: "disband", Confirm: "wrong"})
	if cb.last("no")["why"] != errGuildConfirm.Error() {
		t.Fatal("disband needs the name")
	}
	w.Handle(b, Input{T: "guild", Op: "disband", Confirm: "night owls"})
	if w.guildOf(a) != nil || len(w.guilds) != 0 || ca.last("guild")["guild"] != nil {
		t.Fatal("disbanded")
	}
}

func TestGuildsSurviveARestart(t *testing.T) {
	w, store, a, b, _, _ := guildOfTwo(t)
	w.Handle(a, Input{T: "guild", Op: "motd", Text: "raid at 8"})
	w.Leave(a)
	w.Leave(b)
	w.saves.Wait()

	w2, _, _ := setup(t)
	w2.deps.Guilds, w2.deps.GuildBank = store, store
	if err := w2.LoadGuilds(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(w2.guilds) != 1 {
		t.Fatal("the guild is back")
	}
	for _, g := range w2.guilds {
		if g.Motd != "raid at 8" || len(g.members) != 2 || g.member(1).rank != 0 || g.member(2).rank != 3 {
			t.Fatalf("members and ranks are back: %+v", g)
		}
	}
	if w2.guildSeq != 1 {
		t.Fatal("new guild ids continue after the loaded ones")
	}
}

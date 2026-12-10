// Integration tests of the postgres repositories, the migrations and persistence.Transact against a real
// server. They need TEST_DATABASE_URL (a role allowed to CREATE DATABASE) and skip without it:
//
//	TEST_DATABASE_URL=postgres://mythlore@127.0.0.1:5440/postgres?sslmode=disable go test ./internal/repositories/...
package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/dbmigrate"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/persistence"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/account"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/trade"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/wire"
)

// freshDB creates a throwaway database, migrates it and drops it when the test ends.
func freshDB(t *testing.T) *sqldb.DB {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	root, err := sqldb.Open(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("mythlore_test_%d", rand.Uint32())
	if _, err := root.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(admin)
	u.Path = "/" + name
	db, err := sqldb.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = root.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		root.Close()
	})
	if _, err := dbmigrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	if again, err := dbmigrate.Up(ctx, db); err != nil || len(again) != 0 {
		t.Fatalf("migrations must be idempotent: %v %v", again, err)
	}
	return db
}

var now = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)

func TestAccountsAndSessions(t *testing.T) {
	ctx := context.Background()
	r := account.New(freshDB(t))
	a, err := r.CreateAccount(ctx, "Alice", []byte("hash"), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateAccount(ctx, "alice", []byte("x"), now); !errors.Is(err, fault.ErrConflict) {
		t.Fatalf("usernames are unique case-insensitively, got %v", err)
	}
	if got, err := r.AccountByUsername(ctx, "ALICE"); err != nil || got.ID != a.ID {
		t.Fatalf("lookup: %+v %v", got, err)
	}
	if _, err := r.AccountByUsername(ctx, "nobody"); !errors.Is(err, fault.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if s, err := r.AccountSettings(ctx, a.ID); err != nil || s != nil {
		t.Fatalf("no settings yet: %s %v", s, err)
	}
	if err := r.SaveAccountSettings(ctx, a.ID, []byte(`{"music":0.5}`)); err != nil {
		t.Fatal(err)
	}
	if s, _ := r.AccountSettings(ctx, a.ID); string(s) != `{"music": 0.5}` {
		t.Fatalf("settings round trip: %s", s)
	}
	if err := r.CreateSession(ctx, "tokhash", a.ID, now); err != nil {
		t.Fatal(err)
	}
	if id, err := r.SessionAccountID(ctx, "tokhash"); err != nil || id != a.ID {
		t.Fatalf("session: %d %v", id, err)
	}
	_ = r.DeleteSession(ctx, "tokhash")
	if _, err := r.SessionAccountID(ctx, "tokhash"); !errors.Is(err, fault.ErrNotFound) {
		t.Fatalf("deleted session must be gone, got %v", err)
	}
}

func TestCharactersAndProgress(t *testing.T) {
	ctx := context.Background()
	db := freshDB(t)
	acc, _ := account.New(db).CreateAccount(ctx, "bob", []byte("h"), now)
	other, _ := account.New(db).CreateAccount(ctx, "eve", []byte("h"), now)
	r := game.New(db)
	c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: "Tess", Job: "knight",
		Stage: 1, Appearance: []byte(`{"weapon":0}`), Level: 1, Life: []byte(`{"pro":{"st":"play","cp":0,"rw":0}}`), CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if string(c.Life) != `{"pro": {"cp": 0, "rw": 0, "st": "play"}}` { // jsonb normalises spacing and key order
		t.Fatalf("a new character's life is stored: %s", c.Life)
	}
	if _, err := r.CreateCharacter(ctx, entities.Character{AccountID: other.ID, UUID: uuid.New(), Name: "TESS", Job: "mage",
		Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: now}); !errors.Is(err, fault.ErrConflict) {
		t.Fatalf("names are unique across accounts, got %v", err)
	}
	if _, err := r.Character(ctx, other.ID, c.ID); !errors.Is(err, fault.ErrNotFound) {
		t.Fatal("another account must not read this character")
	}
	if c.PosX != nil {
		t.Fatal("a new character has no position")
	}
	if err := r.SaveProgress(ctx, c.ID, entities.CharacterProgress{Level: 3, Exp: 42, Gold: 7, Zone: "eldoria",
		PosX: 1152.5, PosY: 1208.25, Inventory: []byte(`[{"uid":"a","base":"hp_potion","qty":3}]`),
		Equipment: []byte(`{"weapon":{"uid":"b","base":"longsword","qty":1}}`), Asc: []byte(`{"path":"warlord"}`),
		Life: []byte(`{"prof":{"mining":{"lv":3,"xp":9}}}`), PvpKills: 7, PvpDeaths: 2, Honor: 140,
		PvpRating: 1037, DuelsWon: 5, DuelsLost: 3, ArenaKills: 11, BgWon: 4, BgLost: 2, Gear: []byte(`{"arm":{"weapon":6}}`)},
		now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err := r.Character(ctx, acc.ID, c.ID)
	if err != nil || got.Level != 3 || got.Exp != 42 || got.Gold != 7 || got.PosX == nil || *got.PosX != 1152.5 {
		t.Fatalf("progress round trip: %+v %v", got, err)
	}
	if string(got.Gear) != `{"arm": {"weapon": 6}}` {
		t.Fatalf("gear round trip: %s", got.Gear)
	}
	if string(got.Asc) != `{"path": "warlord"}` {
		t.Fatalf("ascension round trip: %s", got.Asc)
	}
	if string(got.Life) != `{"prof": {"mining": {"lv": 3, "xp": 9}}}` {
		t.Fatalf("life round trip: %s", got.Life)
	}
	if got.PvpKills != 7 || got.PvpDeaths != 2 || got.Honor != 140 {
		t.Fatalf("pvp record round trip: %d kills, %d deaths, %d honour", got.PvpKills, got.PvpDeaths, got.Honor)
	}
	if c.PvpKills != 0 || c.PvpDeaths != 0 || c.Honor != 0 {
		t.Fatal("a new character has no PvP record")
	}
	if got.PvpRating != 1037 || got.DuelsWon != 5 || got.DuelsLost != 3 || c.PvpRating != 1000 {
		t.Fatalf("duel record round trip: %d %d %d (new: %d)", got.PvpRating, got.DuelsWon, got.DuelsLost, c.PvpRating)
	}
	ranks, err := r.PvpRanks(ctx, "duels_won", 500)
	if err != nil || !slices.ContainsFunc(ranks, func(x entities.PvpRank) bool { return x.ID == c.ID && x.DuelsWon == 5 && x.Rating == 1037 }) {
		t.Fatalf("pvp ranks: %v", err)
	}
	for i := 1; i < len(ranks); i++ {
		if ranks[i].DuelsWon > ranks[i-1].DuelsWon {
			t.Fatal("sorted by duels won")
		}
	}
	if got.ArenaKills != 11 || got.BgWon != 4 || got.BgLost != 2 || c.ArenaKills != 0 || c.BgWon != 0 || c.BgLost != 0 {
		t.Fatalf("arena record round trip: %d %d %d", got.ArenaKills, got.BgWon, got.BgLost)
	}
	for _, by := range []string{"arena_kills", "bg_won"} {
		ranks, err := r.PvpRanks(ctx, by, 500)
		if err != nil || !slices.ContainsFunc(ranks, func(x entities.PvpRank) bool { return x.ID == c.ID && x.ArenaKills == 11 && x.BgWon == 4 }) {
			t.Fatalf("pvp ranks by %s: %v", by, err)
		}
	}
	if _, err := r.PvpRanks(ctx, "gold; DROP TABLE x", 5); err == nil {
		t.Fatal("only known columns")
	}
	checkLeaderboards(t, r, c.ID)
	if string(got.Inventory) != `[{"qty": 3, "uid": "a", "base": "hp_potion"}]` || len(got.Equipment) < 10 {
		t.Fatalf("bag round trip: %s / %s", got.Inventory, got.Equipment)
	}
	if string(c.Inventory) != "[]" || string(c.Equipment) != "{}" {
		t.Fatalf("a character created without gear stores empty documents: %s %s", c.Inventory, c.Equipment)
	}
	if n, _ := r.CountCharacters(ctx, acc.ID); n != 1 {
		t.Fatalf("count = %d", n)
	}
	_ = r.DeleteCharacter(ctx, other.ID, c.ID) // not the owner: no-op
	if list, _ := r.ListCharacters(ctx, acc.ID); len(list) != 1 {
		t.Fatal("a non-owner delete must not remove the character")
	}
	_ = r.DeleteCharacter(ctx, acc.ID, c.ID)
	if list, _ := r.ListCharacters(ctx, acc.ID); len(list) != 0 {
		t.Fatal("owner delete must remove it")
	}
}

func TestTransactRollsBack(t *testing.T) {
	ctx := context.Background()
	db := freshDB(t)
	p, err := persistence.NewProvider(db, func(h *sqldb.DB) *account.Repository { return account.New(h) })
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err = p.Transact(ctx, func(ctx context.Context, tx *account.Repository) error {
		if _, err := tx.CreateAccount(ctx, "ghost", []byte("h"), now); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the callback's error must come back unchanged, got %v", err)
	}
	if _, err := p.Repositories().AccountByUsername(ctx, "ghost"); !errors.Is(err, fault.ErrNotFound) {
		t.Fatal("a failed Transact must roll back")
	}
	err = p.Transact(ctx, func(ctx context.Context, _ *account.Repository) error {
		return p.Transact(ctx, func(context.Context, *account.Repository) error { return nil })
	})
	if !errors.Is(err, persistence.ErrNestedTransact) {
		t.Fatalf("nested Transact must be refused, got %v", err)
	}
}

func TestFriendsAndMail(t *testing.T) {
	db := freshDB(t)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	acc, _ := account.New(db).CreateAccount(ctx, "fay", []byte("h"), now)
	r := game.New(db)
	mk := func(name string) int64 {
		c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: name, Job: "knight",
			Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	a, b := mk("Ann"), mk("Ben")

	if ref, err := r.CharacterByName(ctx, "BEN"); err != nil || ref.ID != b {
		t.Fatalf("by name: %v %v", ref, err)
	}
	if _, err := r.CharacterByName(ctx, "nobody"); !errors.Is(err, fault.ErrNotFound) {
		t.Fatal("unknown name is not found")
	}
	if ok, err := r.RequestFriend(ctx, a, b, 100, now); !ok || err != nil {
		t.Fatalf("request: %v", err)
	}
	if ok, _ := r.RequestFriend(ctx, a, b, 100, now); ok {
		t.Fatal("asking twice changes nothing")
	}
	in, _ := r.Friends(ctx, b)
	if len(in) != 1 || in[0].ID != a || !in[0].Incoming || in[0].Accepted {
		t.Fatalf("Ben sees an incoming request: %+v", in)
	}
	if ok, _ := r.RequestFriend(ctx, b, a, 100, now); !ok { // asking back accepts
		t.Fatal("asking back accepts")
	}
	out, _ := r.Friends(ctx, a)
	if len(out) != 1 || !out[0].Accepted || out[0].Name != "Ben" {
		t.Fatalf("friends: %+v", out)
	}
	if err := r.RemoveFriend(ctx, b, a); err != nil {
		t.Fatal(err)
	}
	if out, _ := r.Friends(ctx, a); len(out) != 0 {
		t.Fatal("removed either way")
	}
	if ok, _ := r.RequestFriend(ctx, a, b, 0, now); ok {
		t.Fatal("a full list asks nobody")
	}

	err := r.SendMail(ctx, entities.Mail{ToID: b, FromID: &a, FromName: "Ann", Subject: "hi", Gold: 95,
		Items: []byte(`[{"base":"hp_potion","qty":2}]`), CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	list, _ := r.ListMail(ctx, b, 50)
	if len(list) != 1 || list[0].Gold != 95 || list[0].Read {
		t.Fatalf("mailbox: %+v", list)
	}
	id := list[0].ID
	if err := r.DeleteMail(ctx, b, id); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.ListMail(ctx, b, 50); len(list) != 1 {
		t.Fatal("a letter with attachments stays until claimed")
	}
	m, err := r.ClaimMail(ctx, b, id)
	if err != nil || m.Gold != 95 || !m.Claimed {
		t.Fatalf("claim: %+v %v", m, err)
	}
	if _, err := r.ClaimMail(ctx, b, id); !errors.Is(err, fault.ErrNotFound) {
		t.Fatal("claimed only once")
	}
	if _, err := r.ClaimMail(ctx, a, id); !errors.Is(err, fault.ErrNotFound) {
		t.Fatal("only the recipient claims")
	}
	_ = r.DeleteMail(ctx, b, id)
	if list, _ := r.ListMail(ctx, b, 50); len(list) != 0 {
		t.Fatal("deleted once claimed")
	}
}

func TestGuildsRoundTrip(t *testing.T) {
	db := freshDB(t)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	acc, _ := account.New(db).CreateAccount(ctx, "gil", []byte("h"), now)
	r := game.New(db)
	mk := func(name string) int64 {
		c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: name, Job: "knight",
			Stage: 1, Appearance: []byte(`{}`), Level: 4, CreatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	a, b := mk("Gale"), mk("Hux")
	g := entities.Guild{ID: 7, Name: "Night Owls", Tag: "NITE", Emblem: []byte(`{"shape":1}`), Recruit: "approval",
		MinLevel: 1, CreatedAt: now}
	if err := r.SaveGuild(ctx, g); err != nil {
		t.Fatal(err)
	}
	g.Motd = "raid at 8"
	if err := r.SaveGuild(ctx, g); err != nil {
		t.Fatal(err)
	}
	if err := r.AddGuildApp(ctx, entities.GuildMember{GuildID: 7, CharacterID: b, At: now}); err != nil {
		t.Fatal(err)
	}
	if err := r.SetGuildMember(ctx, entities.GuildMember{GuildID: 7, CharacterID: a, Rank: 0, At: now}); err != nil {
		t.Fatal(err)
	}
	gs, ms, as, err := r.LoadGuilds(ctx)
	if err != nil || len(gs) != 1 || gs[0].Motd != "raid at 8" || len(ms) != 1 || ms[0].Name != "Gale" ||
		len(as) != 1 || as[0].Name != "Hux" || as[0].Level != 4 {
		t.Fatalf("load: %+v %+v %+v %v", gs, ms, as, err)
	}
	_ = r.SetGuildMember(ctx, entities.GuildMember{GuildID: 7, CharacterID: b, Rank: 3, At: now})
	if _, ms, as, _ := r.LoadGuilds(ctx); len(ms) != 2 || len(as) != 0 {
		t.Fatal("joining clears applications")
	}
	if err := r.DeleteGuild(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if gs, ms, _, _ := r.LoadGuilds(ctx); len(gs) != 0 || len(ms) != 0 {
		t.Fatal("disbanding removes members")
	}
}

func TestGuildEconomyRoundTrip(t *testing.T) {
	db := freshDB(t)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	r := game.New(db)
	if err := r.SaveGuild(ctx, entities.Guild{ID: 3, Name: "Night Owls", Tag: "NITE", Recruit: "approval", MinLevel: 1, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []int64{500, 250, -100} { // deltas from different queues never undo each other
		if err := r.AddGuildBank(ctx, 3, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.SaveGuildEconomy(ctx, entities.Guild{ID: 3, Tier: 2, Level: 7, Exp: 99, Buildings: []byte(`{"barracks":4}`), Goals: []byte(`{"week":7,"p":[1,0,2]}`)}); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveGuild(ctx, entities.Guild{ID: 3, Name: "Night Owls", Tag: "NITE", Recruit: "auto", MinLevel: 2, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		if err := r.AddGuildLog(ctx, entities.GuildLog{GuildID: 3, Text: string(rune('a' + i)), At: now}, 3); err != nil {
			t.Fatal(err)
		}
	}
	gs, _, _, err := r.LoadGuilds(ctx)
	if err != nil || len(gs) != 1 || gs[0].Bank != 650 || gs[0].Tier != 2 || gs[0].Level != 7 || gs[0].Exp != 99 ||
		string(gs[0].Buildings) != `{"barracks": 4}` || string(gs[0].Goals) != `{"p": [1, 0, 2], "week": 7}` || gs[0].Recruit != "auto" {
		t.Fatalf("the economy survives a settings save: %+v %v", gs, err)
	}
	logs, err := r.GuildLogs(ctx, 10)
	if err != nil || len(logs) != 3 || logs[0].Text != "c" || logs[2].Text != "e" {
		t.Fatalf("the newest 3 lines, oldest first: %+v %v", logs, err)
	}
	if err := r.AddGuildBank(ctx, 3, -1000); err == nil {
		t.Fatal("the bank can't go below zero")
	}
}

// TestMailMovesWithTheBag: a letter and the bag it left (or reached) commit together or not at all.
func TestMailMovesWithTheBag(t *testing.T) {
	db := freshDB(t)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	acc, _ := account.New(db).CreateAccount(ctx, "gus", []byte("h"), now)
	r := game.New(db)
	mk := func(name string) int64 {
		c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: name, Job: "knight",
			Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	a, b := mk("Ann"), mk("Ben")
	uc, err := wire.Mail(db)
	if err != nil {
		t.Fatal(err)
	}
	gold := func(id int64) int64 {
		g, _ := sqldb.Scalar[int64](ctx, db, `SELECT gold FROM game.characters WHERE id = $1`, id)
		return g
	}
	prog := func(g int64) entities.CharacterProgress {
		return entities.CharacterProgress{Level: 1, Gold: g, Zone: "eldoria", Stage: 1}
	}
	broken := prog(1)
	broken.Inventory = []byte(`{not json`) // makes the progress save fail inside the transaction
	letter := entities.Mail{ToID: b, FromID: &a, FromName: "Ann", Subject: "hi", Gold: 95,
		Items: []byte(`[{"base":"hp_potion","qty":2}]`), CreatedAt: now}

	if err := uc.Send(ctx, letter, broken); err == nil {
		t.Fatal("a failed save fails the send")
	}
	if list, _ := r.ListMail(ctx, b, 50); len(list) != 0 {
		t.Fatal("and the letter is rolled back")
	}
	if err := uc.Send(ctx, letter, prog(850)); err != nil {
		t.Fatal(err)
	}
	list, _ := r.ListMail(ctx, b, 50)
	if len(list) != 1 || gold(a) != 850 {
		t.Fatalf("letter and sender saved together: %d letters, %d gold", len(list), gold(a))
	}
	id := list[0].ID
	if err := uc.Claim(ctx, b, id, broken); err == nil {
		t.Fatal("a failed save fails the claim")
	}
	if list, _ := r.ListMail(ctx, b, 50); list[0].Claimed || gold(b) != 0 {
		t.Fatal("and the letter stays unclaimed")
	}
	if err := uc.Claim(ctx, b, id, prog(95)); err != nil || gold(b) != 95 {
		t.Fatalf("claimed with the bag: %v %d", err, gold(b))
	}
	if err := uc.Claim(ctx, b, id, prog(190)); !errors.Is(err, fault.ErrNotFound) || gold(b) != 95 {
		t.Fatalf("claimed once: %v %d", err, gold(b))
	}
}

// TestTradeSavesBothSides: both traders commit together or not at all.
func TestTradeSavesBothSides(t *testing.T) {
	db := freshDB(t)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	acc, _ := account.New(db).CreateAccount(ctx, "ida", []byte("h"), now)
	r := game.New(db)
	mk := func(name string) int64 {
		c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: name, Job: "knight",
			Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	a, b := mk("Ann"), mk("Ben")
	uc, err := wire.Trade(db)
	if err != nil {
		t.Fatal(err)
	}
	gold := func(id int64) int64 {
		g, _ := sqldb.Scalar[int64](ctx, db, `SELECT gold FROM game.characters WHERE id = $1`, id)
		return g
	}
	prog := func(g int64) entities.CharacterProgress {
		return entities.CharacterProgress{Level: 1, Gold: g, Zone: "eldoria", Stage: 1}
	}
	broken := prog(95)
	broken.Inventory = []byte(`{not json`) // makes the second save fail inside the transaction
	if err := uc.Settle(ctx, trade.Side{ID: a, Progress: prog(900)}, trade.Side{ID: b, Progress: broken}); err == nil {
		t.Fatal("a failed side fails the trade")
	}
	if gold(a) != 0 || gold(b) != 0 {
		t.Fatalf("and neither side is saved: %d %d", gold(a), gold(b))
	}
	if err := uc.Settle(ctx, trade.Side{ID: a, Progress: prog(900)}, trade.Side{ID: b, Progress: prog(95)}); err != nil {
		t.Fatal(err)
	}
	if gold(a) != 900 || gold(b) != 95 {
		t.Fatalf("both saved: %d %d", gold(a), gold(b))
	}
}

func TestBankRoundTrip(t *testing.T) {
	db := freshDB(t)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	acc, _ := account.New(db).CreateAccount(ctx, "bo", []byte("h"), now)
	r := game.New(db)
	c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: "Bo", Job: "knight",
		Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: now})
	if err != nil || c.BankGold != 0 || string(c.BankItems) != "[]" {
		t.Fatalf("a new character has an empty bank: %+v %v", c, err)
	}
	if err := r.SaveBank(ctx, c.ID, entities.Bank{Gold: 250, Items: []byte(`[{"uid":"a","base":"hp_potion","qty":3}]`),
		Log: []byte(`[{"op":"depgold","at":1,"detail":{"gold":250}}]`)}); err != nil {
		t.Fatal(err)
	}
	got, err := r.Character(ctx, acc.ID, c.ID)
	var items []struct{ Base string }
	if err != nil || got.BankGold != 250 || json.Unmarshal(got.BankItems, &items) != nil || len(items) != 1 ||
		items[0].Base != "hp_potion" || len(got.BankLog) < 3 {
		t.Fatalf("bank round trip: %+v %v", got, err)
	}
	if err := r.SaveBank(ctx, c.ID, entities.Bank{Gold: -1}); err == nil {
		t.Fatal("bank gold cannot go negative")
	}
}

func TestMarketRoundTrip(t *testing.T) {
	db := freshDB(t)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	acc, _ := account.New(db).CreateAccount(ctx, "mo", []byte("h"), now)
	r := game.New(db)
	c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: "Moe", Job: "knight",
		Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	it := []byte(`{"base":"hp_potion","qty":3}`)
	if err := r.SaveAuction(ctx, entities.Auction{ID: 9, SellerID: c.ID, SellerName: "Moe", Item: it, Price: 300,
		ExpiresAt: now.Add(time.Hour), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveClaim(ctx, entities.AuctionClaim{CharacterID: c.ID, Gold: 240, Items: []byte(`[]`)}); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if err := r.AddSale(ctx, entities.AuctionSale{SellerID: &c.ID, Base: "hp_potion", Item: it, Price: int64(100 * (i + 1)),
			At: now.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	as, cs, ss, err := r.LoadMarket(ctx, 2)
	if err != nil || len(as) != 1 || as[0].Price != 300 || len(cs) != 1 || cs[0].Gold != 240 ||
		len(ss) != 2 || ss[0].Price != 200 || ss[1].Price != 300 || ss[0].BuyerID != nil {
		t.Fatalf("load: %+v %+v %+v %v", as, cs, ss, err)
	}
	_ = r.DeleteAuction(ctx, 9)
	_ = r.SaveClaim(ctx, entities.AuctionClaim{CharacterID: c.ID})
	if as, cs, _, _ := r.LoadMarket(ctx, 2); len(as) != 0 || len(cs) != 0 {
		t.Fatal("deleted listing; an empty claim removes the row")
	}
}

func TestSigilsSavedWithProgress(t *testing.T) {
	db := freshDB(t)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	acc, _ := account.New(db).CreateAccount(ctx, "si", []byte("h"), now)
	r := game.New(db)
	c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: "Si", Job: "knight",
		Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: now})
	if err != nil || string(c.Sigils) != "[]" {
		t.Fatalf("a new character wears no sigils: %s %v", c.Sigils, err)
	}
	worn := `[{"uid":"a","base":"sigil_dark_moon_circle","st":1,"sks":[["k",1]]},null,null,null,null,null]`
	if err := r.SaveProgress(ctx, c.ID, entities.CharacterProgress{Level: 1, Zone: "eldoria", Sigils: []byte(worn)}, now); err != nil {
		t.Fatal(err)
	}
	got, err := r.Character(ctx, acc.ID, c.ID)
	var rows []*struct{ Base string }
	if err != nil || json.Unmarshal(got.Sigils, &rows) != nil || len(rows) != 6 || rows[0] == nil || rows[0].Base != "sigil_dark_moon_circle" {
		t.Fatalf("worn sigils round trip: %s %v", got.Sigils, err)
	}
}

func TestCompanionsSavedWithProgress(t *testing.T) {
	db := freshDB(t)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	acc, _ := account.New(db).CreateAccount(ctx, "co", []byte("h"), now)
	r := game.New(db)
	c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: "Co", Job: "knight",
		Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: now})
	if err != nil || string(c.Companions) != "{}" {
		t.Fatalf("a new character has no companions: %s %v", c.Companions, err)
	}
	comp := `{"pets":[{"uid":"p1","kind":"ember_kit","name":"Ember Kit","level":3,"exp":0,"tier":1,"tx":0,"gr":77}],"pet":"p1","mounts":["plains_strider"],"riding":"","ex":[],"exl":[]}`
	if err := r.SaveProgress(ctx, c.ID, entities.CharacterProgress{Level: 1, Zone: "eldoria", Companions: []byte(comp)}, now); err != nil {
		t.Fatal(err)
	}
	got, err := r.Character(ctx, acc.ID, c.ID)
	var s struct {
		Pets   []struct{ UID string }
		Mounts []string
	}
	if err != nil || json.Unmarshal(got.Companions, &s) != nil || len(s.Pets) != 1 || s.Pets[0].UID != "p1" || s.Mounts[0] != "plains_strider" {
		t.Fatalf("companions round trip: %s %v", got.Companions, err)
	}
}

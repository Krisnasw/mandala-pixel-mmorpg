// Integration tests of the postgres repositories, the migrations and persistence.Transact against a real
// server. They need TEST_DATABASE_URL (a role allowed to CREATE DATABASE) and skip without it:
//
//	TEST_DATABASE_URL=postgres://mythlore@127.0.0.1:5440/postgres?sslmode=disable go test ./internal/repositories/...
package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/dbmigrate"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/persistence"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/account"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
	marketuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market"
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
		Stage: 1, Appearance: []byte(`{"weapon":0}`), Level: 1, CreatedAt: now})
	if err != nil {
		t.Fatal(err)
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
		Life: []byte(`{"prof":{"mining":{"lv":3,"xp":9}}}`)},
		now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err := r.Character(ctx, acc.ID, c.ID)
	if err != nil || got.Level != 3 || got.Exp != 42 || got.Gold != 7 || got.PosX == nil || *got.PosX != 1152.5 {
		t.Fatalf("progress round trip: %+v %v", got, err)
	}
	if string(got.Asc) != `{"path": "warlord"}` {
		t.Fatalf("ascension round trip: %s", got.Asc)
	}
	if string(got.Life) != `{"prof": {"mining": {"lv": 3, "xp": 9}}}` {
		t.Fatalf("life round trip: %s", got.Life)
	}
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

// marketEnv is a database with a market usecase and some characters.
type marketEnv struct {
	db    *sqldb.DB
	repo  *game.Repository
	uc    *marketuc.UseCase
	floor int64 // the lowest price of one iron ore
	ids   map[string]int64
}

func newMarketEnv(t *testing.T, names ...string) *marketEnv {
	t.Helper()
	db := freshDB(t)
	ctx, at := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	acc, _ := account.New(db).CreateAccount(ctx, "mia", []byte("h"), at)
	gd, err := gamedata.Load(data.GameJSON)
	if err != nil {
		t.Fatal(err)
	}
	uc, err := wire.Market(db, gd.Market)
	if err != nil {
		t.Fatal(err)
	}
	e := &marketEnv{db: db, repo: game.New(db), uc: uc, ids: map[string]int64{},
		floor: gd.Market.Floor(item.Item{Base: "iron_ore", Ilvl: 1, Qty: 1})}
	for _, n := range names {
		c, err := e.repo.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: n, Job: "knight",
			Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		e.ids[n] = c.ID
	}
	return e
}

func (e *marketEnv) gold(t *testing.T, name string) int64 {
	t.Helper()
	g, err := sqldb.Scalar[int64](context.Background(), e.db, `SELECT gold FROM game.characters WHERE id = $1`, e.ids[name])
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func (e *marketEnv) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	n, err := sqldb.Scalar[int](context.Background(), e.db, sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func mprog(gold int64) entities.CharacterProgress {
	return entities.CharacterProgress{Level: 1, Gold: gold, Zone: "eldoria", Stage: 1}
}

func (e *marketEnv) list(t *testing.T, seller string, qty int, price int64) marketuc.Listing {
	t.Helper()
	l, err := e.uc.List(context.Background(), marketuc.ListInput{Seller: e.ids[seller], SellerName: seller,
		Item: item.Item{Base: "iron_ore", Ilvl: 1, Aff: []item.Affix{}, Qty: qty}, Price: price, Hours: 24, Progress: mprog(1)})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// TestMarketListingAndPurchaseAreAtomic: the market rows and the character's saved progress commit
// together or not at all.
func TestMarketListingAndPurchaseAreAtomic(t *testing.T) {
	e := newMarketEnv(t, "Ann", "Ben")
	ctx := context.Background()
	broken := mprog(5)
	broken.Inventory = []byte(`{not json`) // makes the progress save fail inside the transaction

	_, err := e.uc.List(ctx, marketuc.ListInput{Seller: e.ids["Ann"], SellerName: "Ann", Item: item.Item{Base: "iron_ore", Ilvl: 1, Qty: 2},
		Price: e.floor * 2, Hours: 12, Progress: broken})
	if err == nil || e.count(t, `SELECT count(*) FROM game.market_listings`) != 0 {
		t.Fatalf("a failed save rolls the listing back: %v", err)
	}
	l := e.list(t, "Ann", 2, e.floor*2)
	if e.gold(t, "Ann") != 1 {
		t.Fatal("the seller is saved with the listing")
	}

	if _, err := e.uc.Buy(ctx, marketuc.BuyInput{Buyer: e.ids["Ben"], BuyerName: "Ben", ListingID: l.ID, Price: e.floor * 2, Progress: broken}); err == nil {
		t.Fatal("a failed buyer save fails the purchase")
	}
	if e.count(t, `SELECT count(*) FROM game.market_listings WHERE status = 'active'`) != 1 ||
		e.count(t, `SELECT count(*) FROM game.market_claims`) != 0 || e.count(t, `SELECT count(*) FROM game.mail`) != 0 {
		t.Fatal("and nothing of the sale stays")
	}
	if _, err := e.uc.Buy(ctx, marketuc.BuyInput{Buyer: e.ids["Ben"], BuyerName: "Ben", ListingID: l.ID, Price: e.floor*2 + 1, Progress: mprog(9)}); err == nil {
		t.Fatal("the price must match")
	}
	if _, err := e.uc.Buy(ctx, marketuc.BuyInput{Buyer: e.ids["Ann"], BuyerName: "Ann", ListingID: l.ID, Price: e.floor * 2, Progress: mprog(9)}); err == nil {
		t.Fatal("not your own listing")
	}
	sale, err := e.uc.Buy(ctx, marketuc.BuyInput{Buyer: e.ids["Ben"], BuyerName: "Ben", ListingID: l.ID, Price: e.floor * 2, Progress: mprog(9)})
	if err != nil || e.gold(t, "Ben") != 9 || sale.Claim.Item == nil {
		t.Fatalf("bought: %v", err)
	}
	if e.count(t, `SELECT count(*) FROM game.market_claims WHERE character_id = $1 AND gold = $2 AND item IS NULL`, e.ids["Ann"], sale.Net) != 1 ||
		e.count(t, `SELECT count(*) FROM game.market_claims WHERE character_id = $1 AND item IS NOT NULL`, e.ids["Ben"]) != 1 ||
		e.count(t, `SELECT count(*) FROM game.mail WHERE to_id = $1 AND from_id IS NULL AND from_name = 'Auction House'`, e.ids["Ann"]) != 1 {
		t.Fatal("the seller's gold and the buyer's item wait as claims, and the seller has a letter")
	}
	if _, err := e.uc.Buy(ctx, marketuc.BuyInput{Buyer: e.ids["Ben"], BuyerName: "Ben", ListingID: l.ID, Price: e.floor * 2, Progress: mprog(0)}); err == nil || e.gold(t, "Ben") != 9 {
		t.Fatalf("a listing sells once: %v", err)
	}
}

// TestMarketTwoBuyersRaceForOneListing: of many buyers at once exactly one wins; the losers keep their
// gold (nothing of theirs is saved) and the seller is paid once.
func TestMarketTwoBuyersRaceForOneListing(t *testing.T) {
	names := []string{"Ann", "B1", "B2", "B3", "B4", "B5", "B6"}
	e := newMarketEnv(t, names...)
	ctx := context.Background()
	l := e.list(t, "Ann", 1, e.floor)
	var wg sync.WaitGroup
	errs := make([]error, len(names))
	for i, n := range names[1:] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i+1] = e.uc.Buy(ctx, marketuc.BuyInput{Buyer: e.ids[n], BuyerName: n, ListingID: l.ID, Price: e.floor, Progress: mprog(int64(100 + i))})
		}()
	}
	wg.Wait()
	winners := 0
	for i, err := range errs[1:] {
		if err == nil {
			winners++
		} else if err.Error() != "That listing is no longer available" {
			t.Fatalf("buyer %d: %v", i, err)
		}
	}
	saved := 0
	for _, n := range names[1:] {
		if e.gold(t, n) != 0 {
			saved++
		}
	}
	if winners != 1 || saved != 1 {
		t.Fatalf("%d winners, %d buyers saved", winners, saved)
	}
	if e.count(t, `SELECT count(*) FROM game.market_claims WHERE character_id = $1`, e.ids["Ann"]) != 1 ||
		e.count(t, `SELECT count(*) FROM game.market_claims WHERE item IS NOT NULL`) != 1 ||
		e.count(t, `SELECT count(*) FROM game.mail`) != 1 {
		t.Fatal("one payment, one item, one letter")
	}
}

// TestMarketCollectPaysOnce: two collects of the same claims at once, only one commits.
func TestMarketCollectPaysOnce(t *testing.T) {
	e := newMarketEnv(t, "Ann", "Ben")
	ctx := context.Background()
	l := e.list(t, "Ann", 1, 1000)
	if _, err := e.uc.Buy(ctx, marketuc.BuyInput{Buyer: e.ids["Ben"], BuyerName: "Ben", ListingID: l.ID, Price: 1000, Progress: mprog(0)}); err != nil {
		t.Fatal(err)
	}
	claims, err := e.uc.Claims(ctx, e.ids["Ann"])
	if err != nil || len(claims) != 1 || claims[0].Gold != 800 {
		t.Fatalf("claims %+v %v", claims, err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.uc.Collect(ctx, marketuc.CollectInput{Char: e.ids["Ann"], IDs: []int64{claims[0].ID}, Progress: mprog(int64(800 + i))})
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, fault.ErrConflict) {
			t.Fatalf("unexpected %v", err)
		}
	}
	if g := e.gold(t, "Ann"); ok != 1 || g < 800 || g > 803 || e.count(t, `SELECT count(*) FROM game.market_claims WHERE character_id = $1`, e.ids["Ann"]) != 0 {
		t.Fatalf("%d collects committed, gold %d", ok, g)
	}
}

// TestMarketListingLimit: a seller never holds more than 20 active listings, even listing at once.
func TestMarketListingLimit(t *testing.T) {
	e := newMarketEnv(t, "Ann")
	ctx := context.Background()
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 26; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.uc.List(ctx, marketuc.ListInput{Seller: e.ids["Ann"], SellerName: "Ann", Item: item.Item{Base: "iron_ore", Ilvl: 1, Qty: 1},
				Price: e.floor, Hours: 12, Progress: mprog(1)})
			if err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			} else if err.Error() != "You can have at most 20 listings" {
				t.Errorf("unexpected %v", err)
			}
		}()
	}
	wg.Wait()
	if n := e.count(t, `SELECT count(*) FROM game.market_listings WHERE status = 'active'`); ok != 20 || n != 20 {
		t.Fatalf("%d listings made, %d stored", ok, n)
	}
}

// TestMarketSearchExpiryHistory covers the read side and the sweep on real rows.
func TestMarketSearchExpiryHistory(t *testing.T) {
	e := newMarketEnv(t, "Ann", "Ben")
	ctx, at := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	raw := []byte(`{"base":"iron_ore","rar":0,"ilvl":1,"aff":[],"up":0,"qty":2}`)
	past, err := e.repo.InsertListing(ctx, entities.Listing{SellerID: e.ids["Ann"], SellerName: "Ann", Base: "iron_ore", Qty: 2, Item: raw,
		Price: 50, CreatedAt: at.Add(-3 * time.Hour), ExpiresAt: at.Add(-time.Hour)}, 20)
	if err != nil {
		t.Fatal(err)
	}
	live := e.list(t, "Ben", 3, e.floor*3)

	list, total, err := e.repo.SearchListings(ctx, entities.ListingFilter{Now: at, Limit: 30, Sort: "price_asc"})
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != live.ID {
		t.Fatalf("an ended listing is not offered even before the sweep: %+v %d %v", list, total, err)
	}
	if list, total, _ := e.repo.SearchListings(ctx, entities.ListingFilter{Now: at, Limit: 30, Bases: []string{}}); total != 0 || len(list) != 0 {
		t.Fatal("an empty base set matches nothing")
	}
	if _, total, _ := e.repo.SearchListings(ctx, entities.ListingFilter{Now: at, Limit: 30, Bases: []string{"iron_ore"}, MinRar: 1}); total != 0 {
		t.Fatal("rarity filter")
	}
	if n, err := e.repo.ExpireListings(ctx, at); err != nil || n != 1 {
		t.Fatalf("one listing ended: %d %v", n, err)
	}
	if n, _ := e.repo.ExpireListings(ctx, at); n != 0 {
		t.Fatal("expires once")
	}
	claims, err := e.repo.Claims(ctx, e.ids["Ann"])
	if err != nil || len(claims) != 1 || len(claims[0].Item) == 0 || claims[0].Gold != 0 || *claims[0].ListingID != past.ID {
		t.Fatalf("its item is Ann's claim: %+v %v", claims, err)
	}
	if got, err := e.uc.Claims(ctx, e.ids["Ben"]); err != nil || len(got) != 0 {
		t.Fatalf("Ben has none: %+v %v", got, err)
	}
	// A purchase, then history, fair and the tax panel.
	if _, err := e.uc.Buy(ctx, marketuc.BuyInput{Buyer: e.ids["Ann"], BuyerName: "Ann", ListingID: live.ID, Price: e.floor * 3, Progress: mprog(0)}); err != nil {
		t.Fatal(err)
	}
	rows, err := e.uc.History(ctx, e.ids["Ann"])
	if err != nil || len(rows) != 2 {
		t.Fatalf("history: %+v %v", rows, err)
	}
	seen := map[string]marketuc.HistoryRow{}
	for _, r := range rows {
		seen[r.Status] = r
	}
	if r := seen["expired"]; !r.Sold || r.Qty != 2 {
		t.Fatalf("expired row %+v", r)
	}
	if r := seen["sold"]; r.Sold || r.Other != "Ben" {
		t.Fatalf("Ann bought it from Ben: %+v", r)
	}
	f, err := e.uc.Fair(ctx, item.Item{Base: "iron_ore", Ilvl: 1, Qty: 1})
	if err != nil || f.N != 1 || f.Avg != e.floor {
		t.Fatalf("fair: %+v %v", f, err)
	}
	s, err := e.uc.Stats(ctx)
	if want := e.floor * 3 * 20 / 100; err != nil || s.Total != want || s.Week != want {
		t.Fatalf("stats %+v %v want %d", s, err, want)
	}
	c, err := e.uc.Cancel(ctx, e.ids["Ben"], past.ID)
	if err == nil {
		t.Fatalf("not Ben's listing: %+v", c)
	}
	if _, err := e.uc.Cancel(ctx, e.ids["Ben"], live.ID); err == nil || err.Error() != "That listing is no longer available" {
		t.Fatalf("a sold listing: %v", err)
	}
	extra := e.list(t, "Ben", 1, e.floor)
	if c, err := e.uc.Cancel(ctx, e.ids["Ben"], extra.ID); err != nil || c.Item == nil || c.Item.Base != "iron_ore" {
		t.Fatalf("cancel: %+v %v", c, err)
	}
}

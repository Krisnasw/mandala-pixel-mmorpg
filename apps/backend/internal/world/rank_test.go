package world

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// waitMsg polls for a message answered from a background query.
func waitMsg(c *fakeConn, typ string) map[string]any {
	for range 100 {
		if m := c.last(typ); m != nil {
			return m
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil
}

func TestRankBoardsAndCards(t *testing.T) {
	w, _, c := setup(t)
	fs := newFakeSocial()
	fs.board = []entities.RankRow{{Rank: 1, Total: 7, ID: 9, Name: "Ivo", Job: "mage", Stage: 2, V: 40, V2: 55},
		{Rank: 5, Total: 7, ID: 1, Name: "Tess", Job: "knight", Stage: 1, V: 3}}
	fs.cards = map[int64]entities.RankCard{9: {Name: "Ivo", Job: "mage", Stage: 2, Level: 40, UUID: uuid.New(), Guild: "Dawn", Tag: "DWN"}}
	w.deps.Social = fs
	conn := &fakeConn{}
	p := w.Join(conn, c)

	w.Handle(p, Input{T: "rank", Op: "view", Cat: "level", F: "mage"})
	v, _ := waitMsg(conn, "rank")["v"].(map[string]any)
	rows, _ := v["rows"].([]any)
	if len(rows) != 2 || v["cat"] != "level" || v["f"] != "mage" || v["total"] != 7.0 || v["me"].(map[string]any)["r"] != 5.0 {
		t.Fatalf("rank: %v", v)
	}
	if fs.rankedBy != "level:mage" {
		t.Fatalf("store asked for %q", fs.rankedBy)
	}

	conn.msgs = nil
	w.Handle(p, Input{T: "rank", Op: "view", Cat: "drift", F: "today"}) // no source yet
	if v, _ := conn.last("rank")["v"].(map[string]any); len(v["rows"].([]any)) != 0 || v["total"] != 0.0 {
		t.Fatalf("drift: %v", v)
	}
	w.Handle(p, Input{T: "rank", Op: "view", Cat: "honor", F: "week"}) // no weekly total yet
	if v, _ := conn.last("rank")["v"].(map[string]any); len(v["rows"].([]any)) != 0 {
		t.Fatalf("weekly honor: %v", v)
	}
	conn.msgs = nil
	w.Handle(p, Input{T: "rank", Op: "view", Cat: "nope"})
	if conn.last("rank") != nil {
		t.Fatal("an unknown board is ignored")
	}

	w.Handle(p, Input{T: "rank", Op: "card", ID: 9})
	card, _ := waitMsg(conn, "rankcard")["card"].(map[string]any)
	if card["name"] != "Ivo" || card["guild"] != "Dawn" || card["online"] != false || card["level"] != 40.0 {
		t.Fatalf("card: %v", card)
	}
	w.Handle(p, Input{T: "rank", Op: "card", ID: 404}) // missing: nothing opens
	w.saves.Wait()
}

func TestRankGuilds(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.mu.Lock()
	w.guilds[7] = &guild{Guild: entities.Guild{ID: 7, Name: "Dawn", Tag: "DWN"}, members: []*guildMember{{id: 1}, {id: 2}}}
	w.guilds[8] = &guild{Guild: entities.Guild{ID: 8, Name: "Dusk", Tag: "DSK"}, members: []*guildMember{{id: 3}}}
	w.guildOfChar[1] = 8
	w.mu.Unlock()

	w.Handle(p, Input{T: "rank", Op: "view", Cat: "gmembers", F: ""})
	v, _ := conn.last("rank")["v"].(map[string]any)
	rows, _ := v["rows"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["name"] != "Dawn" || v["me"].(map[string]any)["r"] != 2.0 {
		t.Fatalf("guild board: %v", v)
	}
	w.Handle(p, Input{T: "rank", Op: "gcard", ID: 7})
	g, _ := conn.last("rankguild")["g"].(map[string]any)
	if g["name"] != "Dawn" || g["members"] != 2.0 {
		t.Fatalf("guild card: %v", conn.last("rankguild"))
	}
}

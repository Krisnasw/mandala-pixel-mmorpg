package world

// Season ladders ({t:"season", op:"view", ladder}): five competitive ladders that restart every UTC month (the
// client's LADDERS, cLe/DV for the season and its end). Scores are kept in Postgres per character; when a
// month ends the top ten of each ladder are mailed gold, a rare scroll (top three) and a pet (top three),
// once (the season usecase claims the month and sends the letters in one transaction). The season pass
// (season.go) is a different thing: levels of your own.
// shortcut: a ladder row has no ascension path (the class title shows its stage name), ties on a score go to
// the lower character id, and only the month just ended is paid: after an outage of more than a month the
// older ones are never paid.

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/companion"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

const ladderCheckMs = 60_000 // how often the world looks for a finished season

// seasonStore is the postgres game repository: ladder scores and territories.
type seasonStore interface {
	LadderScore(ctx context.Context, season, ladder string, id, n int64, max bool) error
	LadderTop(ctx context.Context, season, ladder string, me int64, limit int) ([]entities.RankRow, error)
	Territories(ctx context.Context) ([]entities.Territory, error)
	SaveTerritory(ctx context.Context, t entities.Territory) error
}

// seasonPayer is the season usecase.
type seasonPayer interface {
	Close(ctx context.Context, season string, ladders []string, top int, letter func(ladder string, rank int) entities.Mail) (int, error)
}

// seasonOf is the client's cLe: the UTC month, "YYYY-MM".
func seasonOf(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01") }

// seasonBefore is the client's hLe.
func seasonBefore(s string) string {
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return ""
	}
	return t.AddDate(0, -1, 0).Format("2006-01")
}

// seasonEnds is the client's DV: when the month ends.
func seasonEnds(ms int64) int64 {
	t := time.UnixMilli(ms).UTC()
	return time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
}

// ladderMode is "add" or "max" for a ladder id, "" for an unknown one.
func (w *World) ladderMode(id string) string {
	for _, l := range w.deps.Data.Season.Ladders {
		if l.ID == id {
			return l.Mode
		}
	}
	return ""
}

// ladderScore credits a character on a ladder this season: "add" ladders count n more, "max" ladders keep the
// highest n. Call it under the lock; the write is queued behind the others.
func (w *World) ladderScore(id int64, ladder string, n int64) {
	st, mode := w.deps.Season, w.ladderMode(ladder)
	if st == nil || mode == "" || n <= 0 {
		return
	}
	season := seasonOf(w.nowMs())
	w.enqueue("ladder "+ladder, func(ctx context.Context) error {
		return st.LadderScore(ctx, season, ladder, id, n, mode == "max")
	})
}

// seasonAsync runs a store call off the lock; the func it returns (if any) runs under it.
func (w *World) seasonAsync(call func(ctx context.Context) func()) {
	w.saves.Add(1)
	go func() {
		defer w.saves.Done()
		ctx, cancel := context.WithTimeout(context.Background(), saveTimout)
		defer cancel()
		if apply := call(ctx); apply != nil {
			w.mu.Lock()
			defer w.mu.Unlock()
			apply()
		}
	}()
}

// seasonOp handles {t:"season", op:"view", ladder}: the top rows of a ladder and the player's own rank.
func (w *World) seasonOp(p *Player, in Input) {
	st, id, ladder := w.deps.Season, p.char.ID, in.Ladder
	if in.Op != "view" || st == nil || w.ladderMode(ladder) == "" {
		return
	}
	now := w.nowMs()
	season, top := seasonOf(now), w.deps.Data.Season.Top
	w.seasonAsync(func(ctx context.Context) func() {
		list, err := st.LadderTop(ctx, season, ladder, id, top)
		if err != nil {
			w.deps.Log.Printf("world: season %s: %v", ladder, err)
			return nil
		}
		rows, me := []map[string]any{}, map[string]any(nil)
		for _, r := range list {
			if r.ID == id {
				me = map[string]any{"rank": r.Rank, "score": r.V}
			}
			if int(r.Rank) <= top {
				rows = append(rows, map[string]any{"id": r.ID, "name": r.Name, "job": r.Job, "stage": r.Stage, "score": r.V})
			}
		}
		return func() {
			if o := w.players[id]; o != nil {
				w.send(o.conn, map[string]any{"t": "season", "season": season, "ladder": ladder,
					"ends": seasonEnds(now), "rows": rows, "me": me})
			}
		}
	})
}

// tickLadder pays the season that just ended, once a minute at most; the usecase makes it once overall.
func (w *World) tickLadder(now int64) {
	if w.deps.SeasonPay == nil || now < w.ladderAt {
		return
	}
	w.ladderAt = now + ladderCheckMs
	prev := seasonBefore(seasonOf(now))
	if prev == "" || prev == w.ladderPaid {
		return
	}
	w.ladderPaid = prev
	letter := w.seasonLetters(prev)
	ids := make([]string, 0, len(w.deps.Data.Season.Ladders))
	for _, l := range w.deps.Data.Season.Ladders {
		ids = append(ids, l.ID)
	}
	pay, top := w.deps.SeasonPay, len(w.deps.Data.Season.Rewards)
	w.seasonAsync(func(ctx context.Context) func() {
		n, err := pay.Close(ctx, prev, ids, top, letter)
		if err != nil {
			w.deps.Log.Printf("world: pay season %s: %v", prev, err)
			return func() { w.ladderPaid = "" } // try again at the next check
		}
		if n > 0 {
			w.deps.Log.Printf("world: season %s paid %d letters", prev, n)
		}
		return nil
	})
}

// seasonLetters builds the letter for a rank on a ladder (the client's ladderReward). The prize pets are rolled
// now, under the lock, because the random source is the world's.
func (w *World) seasonLetters(season string) func(ladder string, rank int) entities.Mail {
	d := w.deps.Data
	pets := map[string][]item.Item{}
	for _, l := range d.Season.Ladders {
		for rank := 1; rank <= 3; rank++ {
			if it, ok := w.seasonPet(rank); ok {
				pets[l.ID] = append(pets[l.ID], it)
			}
		}
	}
	return func(ladder string, rank int) entities.Mail {
		rw := d.Season.Rewards[rank-1]
		items := []item.Item{}
		for _, it := range rw.Items {
			if base, _ := it[0].(string); base != "" {
				qty, _ := it[1].(float64)
				items = append(items, item.Item{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: int(qty)})
			}
		}
		if rank <= len(pets[ladder]) {
			items = append(items, pets[ladder][rank-1])
		}
		raw, _ := json.Marshal(items)
		name := ladder
		for _, l := range d.Season.Ladders {
			if l.ID == ladder {
				name = l.Name
			}
		}
		return entities.Mail{FromName: "Season", Subject: fmt.Sprintf("Season %s: rank %d, %s", season, rank, name),
			Body: fmt.Sprintf("You finished rank %d on the %s ladder for season %s. Your reward is attached.", rank, name, season),
			Gold: rw.Gold, Items: raw}
	}
}

// seasonPet is the prize pet whistle for ranks 1 to 3 (the client's seasonPet): a random Divine pet, then a
// Mythic one, then a Legendary one; it joins at that tier, bound.
func (w *World) seasonPet(rank int) (item.Item, bool) {
	d := w.deps.Data
	tier, ok := d.Season.Pets[fmt.Sprint(rank)]
	kinds := d.Pets.Kinds
	if tier >= gachaDivine {
		kinds = d.Pets.Divine
	}
	if !ok || len(kinds) == 0 || d.Comp == nil {
		return item.Item{}, false
	}
	t := min(tier, d.Comp.MaxTier)
	kind := kinds[w.deps.Rand.Int64N(int64(len(kinds)))]
	return item.Item{Base: companion.WhistleBase(d.Comp, kind, t), Rar: d.Comp.WbRar[t], Ilvl: 1, Aff: []item.Affix{}, Qty: 1, Bd: 1}, true
}

// addHonor is every way a player earns honour: the honour itself and a point on the "honor" ladder.
func (w *World) addHonor(p *Player, n int64) {
	p.pvp.Honor += n
	w.ladderScore(p.char.ID, "honor", n)
}

// ladderClear credits a dungeon clear on Hard or above to the "dungeon" ladder.
func (w *World) ladderClear(p *Player, diff string) {
	if diff != "" && diff != w.deps.Data.Dungeons.Order[0] {
		w.ladderScore(p.char.ID, "dungeon", 1)
	}
}

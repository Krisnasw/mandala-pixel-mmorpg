package world

import (
	"cmp"
	"context"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// The general leaderboards (the client's jP table). Player boards are read from Postgres as last saved; guild
// boards come from the guilds in memory. Every other board answers with no rows.
// shortcut: power, drift, endless, dungeon, wboss, collector, achieve, saga, mentor, pet, gactivity, gterritory,
// graid, gpower and faction have no stored source yet, and the weekly honor board has no weekly total (empty);
// add each with its feature, honor's week with a weekly counter. Rank titles ("badges") are never held; the
// board's reset time ("ends") is 0.

const rankBoardRows = 100

// rankCats are the client's board ids; the value is true for the ones the store answers.
var rankCats = map[string]bool{"level": true, "power": false, "stage": true, "pvp": true, "honor": true, "drift": false,
	"endless": false, "dungeon": false, "wboss": false, "wealth": true, "collector": false, "life": true,
	"achieve": false, "saga": false, "mentor": false, "pet": false, "glevel": false, "gactivity": false,
	"gterritory": false, "graid": false, "gpower": false, "gmembers": false, "faction": false}

// rankOp handles {t:"rank", op, ...}: "view" (cat, f) a board, "card" a character's card, "gcard" a guild's.
func (w *World) rankOp(p *Player, in Input) {
	switch in.Op {
	case "view":
		w.rankView(p, in.Cat, in.F)
	case "card":
		w.rankCard(p, in.ID)
	case "gcard":
		if g := w.guilds[in.ID]; g != nil {
			w.send(p.conn, map[string]any{"t": "rankguild", "held": w.heldBy(g.ID), "badges": []any{}, "g": map[string]any{
				"id": g.ID, "name": g.Name, "tag": g.Tag, "emblem": g.Emblem, "desc": g.Desc, "recruit": g.Recruit,
				"minLevel": g.MinLevel, "level": g.Level, "members": len(g.members), "capacity": w.guildCap(g), "gpWeek": 0}})
		}
	}
}

func (w *World) rankView(p *Player, cat, f string) {
	stored, known := rankCats[cat]
	if !known || len(f) > 40 {
		return
	}
	id := p.char.ID
	reply := func(rows []map[string]any, me map[string]any, total int64) {
		if o := w.players[id]; o != nil {
			w.send(o.conn, map[string]any{"t": "rank", "v": map[string]any{"cat": cat, "f": f, "rows": rows, "me": me,
				"total": total, "ends": 0}})
		}
	}
	switch {
	case cat == "glevel" || cat == "gmembers":
		w.rankGuilds(p, cat, reply)
	case !stored || (cat == "honor" && f != "all") || w.deps.Social == nil:
		reply([]map[string]any{}, nil, 0)
	default:
		filter := f
		if cat == "pvp" || cat == "honor" || cat == "wealth" {
			filter = "" // these boards have no filter the store reads
		}
		w.async(func(ctx context.Context) func() {
			list, err := w.deps.Social.Ranks(ctx, cat, filter, id, rankBoardRows)
			if err != nil {
				w.deps.Log.Printf("rank %s/%s: %v", cat, f, err)
			}
			rows, me, total := []map[string]any{}, map[string]any(nil), int64(0)
			for _, r := range list {
				row := rankRow(r)
				total = r.Total
				if r.ID == id {
					me = row
				}
				if r.Rank <= rankBoardRows {
					rows = append(rows, row)
				}
			}
			return func() { reply(rows, me, total) }
		})
	}
}

func rankRow(r entities.RankRow) map[string]any {
	return map[string]any{"r": r.Rank, "id": r.ID, "name": r.Name, "job": r.Job, "stage": r.Stage, "v": r.V, "v2": r.V2,
		"badges": []any{}}
}

// rankGuilds ranks the guilds in memory: glevel by level and guild EXP, gmembers by members; oldest first on ties.
func (w *World) rankGuilds(p *Player, cat string, reply func([]map[string]any, map[string]any, int64)) {
	list := make([]*guild, 0, len(w.guilds))
	for _, g := range w.guilds {
		list = append(list, g)
	}
	key := func(g *guild) (int, int64) { // glevel: level then guild EXP; gmembers: members then capacity
		if cat == "gmembers" {
			return len(g.members), int64(w.guildCap(g))
		}
		return g.Level, g.Exp
	}
	slices.SortFunc(list, func(a, b *guild) int {
		av, av2 := key(a)
		bv, bv2 := key(b)
		if c := cmp.Compare(bv, av); c != 0 {
			return c
		}
		if c := cmp.Compare(bv2, av2); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	mine := w.guildOf(p)
	rows, me := []map[string]any{}, map[string]any(nil)
	for i, g := range list {
		v, v2 := key(g)
		row := map[string]any{"r": i + 1, "id": g.ID, "name": g.Name, "tag": g.Tag, "v": v, "v2": v2, "badges": []any{}}
		if g == mine {
			me = row
		}
		if i < rankBoardRows {
			rows = append(rows, row)
		}
	}
	reply(rows, me, int64(len(list)))
}

// rankCard opens a character's card; the store has the saved part, the world knows who is online.
func (w *World) rankCard(p *Player, id int64) {
	if id <= 0 {
		return
	}
	me := p.char.ID
	w.async(func(ctx context.Context) func() {
		c, err := w.deps.Social.RankCard(ctx, id)
		if err != nil {
			return nil // no such character: the card simply doesn't open
		}
		return func() {
			o := w.players[me]
			if o == nil {
				return
			}
			// shortcut: power needs the full stat sheet of a character who may be offline; 0 until it is stored.
			w.send(o.conn, map[string]any{"t": "rankcard", "card": map[string]any{"name": c.Name, "job": c.Job,
				"stage": c.Stage, "level": c.Level, "uuid": c.UUID.String(), "path": c.Path, "guild": c.Guild, "tag": c.Tag,
				"online": w.players[id] != nil, "power": 0, "badges": []any{}}})
		}
	})
}

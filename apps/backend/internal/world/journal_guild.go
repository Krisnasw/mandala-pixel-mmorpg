package world

// The guild's daily missions (Guild Points for the member) and weekly goals (EXP for the guild, gold and
// stones for everyone online). Rules and pools are the client's (game.json "journal": Zz, RBe, yLe, jV).
// shortcut: a goal's gold and stones go only to members online when it is reached (no mail yet), and stones
// that do not fit a full bag are lost.

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/journal"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/guildbank"
)

const weekMs = 7 * 86_400_000 // the client's bLe

// goalState is a guild's progress on this week's goals (the client's emptyGoals).
type goalState struct {
	Week int64 `json:"week"`
	P    []int `json:"p"`
}

func (g *guild) loadGoals() { _ = json.Unmarshal(g.Goals, &g.goals) }

// goalsFor is the guild's goals this week with their progress, starting the week's counts over when it changed.
func (w *World) goalsFor(g *guild, now int64) ([]journal.Goal, []int) {
	r := w.jr()
	week := now / weekMs // kLe
	if g.goals.Week != week || len(g.goals.P) != r.GoalsPerWeek {
		g.goals = goalState{Week: week, P: make([]int, r.GoalsPerWeek)}
	}
	return r.WeeklyGoals(g.ID, week), g.goals.P
}

// goalsView is hud.guild.goals.
func (w *World) goalsView(g *guild) []map[string]any {
	goals, p := w.goalsFor(g, w.nowMs())
	out := make([]map[string]any, len(goals))
	for i, gl := range goals {
		out[i] = map[string]any{"id": gl.ID, "text": gl.Text, "n": gl.N, "p": p[i]}
	}
	return out
}

// guildTrack credits what p did to the guild's daily missions and weekly goals.
func (w *World) guildTrack(p *Player, kind string, n int) {
	g := w.guildOf(p)
	if g == nil {
		return
	}
	r, now, gp := w.jr(), w.nowMs(), &p.life.GP
	gp.roll(now, g.ID)
	for i, m := range r.GuildMissions(g.ID, journal.Day(now)) {
		if m.Kind != kind || gp.Mp[i] >= m.N { // RBe
			continue
		}
		gp.Mp[i] = min(m.N, gp.Mp[i]+n)
		if gp.Mp[i] >= m.N && gp.Mt < r.GMPerDay {
			gp.Mt++
			gp.W.Mi++
			gp.award(r.GMPoints)
			w.sys(p, "questdone", fmt.Sprintf("Guild mission done: %s. +%d Guild Points.", m.Name, r.GMPoints))
			w.sendLife(p)
		}
	}
	goalKind := map[string]string{"kill": "kills", "dungeon": "dungeons", "quest": "quests", "boss": "bosses", "wboss": "bosses"}[kind]
	if goalKind == "" {
		return
	}
	goals, prog := w.goalsFor(g, now)
	for i, gl := range goals {
		if gl.Kind != goalKind || prog[i] >= gl.N {
			continue
		}
		prog[i] = min(gl.N, prog[i]+n)
		g.goalsDirty = true
		if prog[i] >= gl.N {
			w.goalDone(g, gl)
		}
	}
}

// goalDone pays a finished goal: guild EXP, and gold and stones to every member online.
func (w *World) goalDone(g *guild, gl journal.Goal) {
	rw := w.jr().GoalReward
	w.guildGain(g, rw.GuildExp)
	for _, m := range g.members {
		o := w.players[m.id]
		if o == nil {
			continue
		}
		o.char.Gold += rw.Gold
		added, _ := w.deps.Data.Items.Add(&o.bag, []item.Item{{Base: item.StoneItem, Ilvl: 1, Aff: []item.Affix{}, Qty: rw.Stones}}, newUID)
		if added == nil {
			added = []item.Item{}
		}
		w.send(o.conn, map[string]any{"t": "loot", "gold": rw.Gold, "items": added})
		w.sys(o, "questdone", "Guild goal reached: "+gl.Text)
		w.sendInv(o)
		w.save(o.char.ID, o.progress())
	}
	g.goalsDirty, g.goalsAt = false, w.nowMs()
	w.commitGuild("goal", guildbank.Change{GuildID: g.ID, Eco: g.econ(), Log: w.addLog(g, "The guild reached a weekly goal: "+gl.Text)})
	w.sendGuild(g)
}

// flushGoals writes the goal progress and shows it to the members.
func (w *World) flushGoals(g *guild, now int64) {
	g.goalsDirty, g.goalsAt = false, now
	e := g.econ()
	w.persist("guild goals", func(ctx context.Context) error { return w.deps.Guilds.SaveGuildEconomy(ctx, *e) })
	w.sendGuild(g)
}

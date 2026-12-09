// Package world runs the realtime game: one goroutine ticks every zone at 20 Hz; connections feed it
// inputs under the same mutex. Messages follow the client's JSON protocol (see docs/protocol.md).
package world

import (
	"encoding/json"
	"log"
	"math"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/game"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/store"
)

const (
	StartZone      = "eldoria"
	monsterIDBase  = 1 << 30 // monster ids never collide with character ids
	autoReviveMs   = 10000
	regenDelayMs   = 5000 // out-of-combat time before HP regenerates
	regenPctPerSec = 0.02
	saveEvery      = 30 * time.Second
	chatMaxLen     = 200
	outQueue       = 512 // per-connection send buffer; a client this far behind is dropped
)

// Conn is what the world needs from a network connection.
type Conn interface {
	Send(msg []byte) bool // false when the client cannot keep up
	Close(reason string)  // sends a "kick" with the reason, then closes
}

type Player struct {
	conn  Conn
	char  store.Character
	ap    map[string]any
	zone  *Zone
	stats game.Stats
	x, y  float64
	dir   int
	ack   int64
	moved bool

	hp, res     float64
	exp         int64
	deadUntil   int64 // ms timestamp of auto-revive; 0 when alive
	target      int64
	attacking   bool
	nextSwing   int64
	lastCombat  int64
	xpGain      int64 // EXP shown as a float on the next snapshot
	hpDirty     bool
	seen        map[int64]bool
	pendingDm   [][4]any
	pendingEv   [][]any
	levelUpSent bool
}

type World struct {
	mu      sync.Mutex
	data    *game.Data
	store   *store.Store
	zones   map[string]*Zone
	players map[int64]*Player // by character id
}

func New(data *game.Data, st *store.Store) *World {
	w := &World{data: data, store: st, zones: map[string]*Zone{}, players: map[int64]*Player{}}
	w.zone(StartZone) // warm the start zone so its monsters are already roaming
	return w
}

func (w *World) zone(id string) *Zone {
	if z := w.zones[id]; z != nil {
		return z
	}
	def := w.data.Zones[id]
	if def == nil {
		return nil
	}
	z := newZone(w, def)
	w.zones[id] = z
	return z
}

func nowMs() int64 { return time.Now().UnixMilli() }

func (w *World) Run(stop <-chan struct{}) {
	t := time.NewTicker(game.TickMs * time.Millisecond)
	save := time.NewTicker(saveEvery)
	defer t.Stop()
	defer save.Stop()
	for {
		select {
		case <-stop:
			w.SaveAll()
			return
		case <-t.C:
			w.mu.Lock()
			w.tick(nowMs())
			w.mu.Unlock()
		case <-save.C:
			w.SaveAll()
		}
	}
}

// SaveAll persists every online character's progress.
func (w *World) SaveAll() {
	w.mu.Lock()
	chars := make([]store.Character, 0, len(w.players))
	for _, p := range w.players {
		chars = append(chars, p.snapshotChar())
	}
	w.mu.Unlock()
	for _, c := range chars {
		if err := w.store.SaveProgress(c); err != nil {
			log.Printf("save character %d: %v", c.ID, err)
		}
	}
}

func (p *Player) snapshotChar() store.Character {
	c := p.char
	c.Exp, c.Zone, c.X, c.Y, c.HasPos = p.exp, p.zone.def.ID, p.x, p.y, true
	return c
}

func send(c Conn, msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		log.Printf("marshal %T: %v", msg, err)
		return
	}
	if !c.Send(b) {
		c.Close("Connection too slow.")
	}
}

// Join puts a character into the world (or takes over its existing session) and sends "welcome".
func (w *World) Join(c Conn, char store.Character) *Player {
	w.mu.Lock()
	defer w.mu.Unlock()
	if old := w.players[char.ID]; old != nil {
		old.conn.Close("Signed in from another window.")
		w.leaveLocked(old)
	}
	z := w.zone(StartZone)
	if char.HasPos && char.Zone == StartZone && !z.def.Blocked(char.X, char.Y) {
		// keep the saved position
	} else {
		char.X, char.Y = game.TileCenter(z.def.Spawn.TX), game.TileCenter(z.def.Spawn.TY)
	}
	p := &Player{conn: c, char: char, zone: z, x: char.X, y: char.Y, exp: char.Exp, seen: map[int64]bool{}}
	_ = json.Unmarshal(char.Appearance, &p.ap)
	p.recalcStats(w.data)
	p.hp, p.res = p.stats.MaxHP, p.stats.MaxRes
	w.players[char.ID] = p
	z.players[char.ID] = p
	send(c, w.welcome(p))
	return p
}

func (w *World) Leave(p *Player) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.players[p.char.ID] == p {
		w.leaveLocked(p)
	}
}

func (w *World) leaveLocked(p *Player) {
	delete(w.players, p.char.ID)
	delete(p.zone.players, p.char.ID)
	for _, m := range p.zone.monsters {
		if m.target == p.char.ID {
			m.dropTarget()
		}
	}
	c := p.snapshotChar()
	go func() {
		if err := w.store.SaveProgress(c); err != nil {
			log.Printf("save character %d: %v", c.ID, err)
		}
	}()
}

func (p *Player) weapon() int {
	switch v := p.ap["weapon"].(type) {
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

func (p *Player) recalcStats(d *game.Data) {
	p.stats, _ = d.StatsFor(p.char.Job, p.weapon(), p.char.Level)
}

func (w *World) welcome(p *Player) map[string]any {
	c := p.char
	return map[string]any{
		"t": "welcome", "zone": p.zone.def.ID, "channel": 1, "x": p.x, "y": p.y, "hp": p.hp, "fxs": 1,
		"self": map[string]any{"id": c.ID, "uuid": c.UUID, "name": c.Name, "job": c.Job, "level": c.Level,
			"stage": c.Stage, "ap": c.Appearance},
		"stats": p.stats, "res": p.res, "exp": p.exp, "next": w.data.ExpToNext(c.Level), "gold": 0,
		"build": map[string]any{"skills": map[string]any{}, "runes": map[string]any{"slots": []any{nil}, "lv": map[string]any{}, "xp": map[string]any{}}},
		"inv":   []any{}, "eq": map[string]any{}, "disc": []any{},
		"auto": map[string]any{"skillList": []any{}, "bar": []any{}},
	}
}

// Input is one decoded client message; unknown types are ignored until the feature exists.
type Input struct {
	T    string  `json:"t"`
	S    int64   `json:"s"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	R    int     `json:"r"`
	ID   int64   `json:"id"`
	K    int     `json:"k"`
	C    any     `json:"c"`
	Text string  `json:"text"`
	Ch   string  `json:"ch"`
}

func (w *World) Handle(p *Player, in Input) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.players[p.char.ID] != p {
		return
	}
	now := nowMs()
	switch in.T {
	case "in":
		if in.S > p.ack {
			p.ack = in.S
		}
		if p.deadUntil != 0 {
			return
		}
		dx, dy := sign(in.X), sign(in.Y)
		nx, ny := p.zone.def.Step(p.x, p.y, dx, dy, in.R == 1, p.stats.MoveMul)
		if dx != 0 || dy != 0 {
			p.dir = dirOf(dx, dy)
			p.attacking = false // walking away cancels the attack (and the walk toward the target)
		}
		if nx != p.x || ny != p.y {
			p.x, p.y, p.moved = nx, ny, true
		}
	case "tgt":
		p.target = in.ID
		if in.ID == 0 {
			p.attacking = false
		}
	case "act":
		if in.K == 0 && p.deadUntil == 0 {
			w.startAttack(p, now)
		}
	case "respawn":
		if p.deadUntil != 0 {
			w.revive(p)
		}
	case "ping":
		send(p.conn, map[string]any{"t": "pong", "c": in.C})
	case "chat":
		text := []rune(in.Text)
		if len(text) == 0 {
			return
		}
		if len(text) > chatMaxLen {
			text = text[:chatMaxLen]
		}
		msg := map[string]any{"t": "chat", "ch": "zone", "from": p.char.Name, "id": p.char.ID, "text": string(text)}
		for _, o := range p.zone.players {
			send(o.conn, msg)
		}
	}
}

func sign(v float64) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}

// dirOf matches the client's facing index: 0 down, 1 left, 2 right, 3 up.
func dirOf(dx, dy int) int {
	switch {
	case dx < 0:
		return 1
	case dx > 0:
		return 2
	case dy < 0:
		return 3
	}
	return 0
}

// startAttack mirrors the client: with no live target, pick the nearest monster within range+70.
func (w *World) startAttack(p *Player, now int64) {
	if m := p.zone.monsters[p.target]; m == nil || !m.alive() {
		p.target = 0
		best := p.stats.Range + 70
		for id, m := range p.zone.monsters {
			if !m.alive() {
				continue
			}
			if d := math.Hypot(m.x-p.x, m.y-p.y) - m.def.Radius; d < best {
				best, p.target = d, id
			}
		}
	}
	if p.target != 0 {
		p.attacking = true
		p.lastCombat = now
	}
}

func (w *World) revive(p *Player) {
	z := p.zone
	p.deadUntil = 0
	p.hp, p.res = p.stats.MaxHP, p.stats.MaxRes
	p.x, p.y = game.TileCenter(z.def.Spawn.TX), game.TileCenter(z.def.Spawn.TY)
	p.moved, p.hpDirty = true, true
	p.attacking, p.target = false, 0
}

// damage rolls one hit: attack against defence, ±10%, crits from the attacker's crit% and multiplier.
func damage(atk, mul, def, critPct, critDmg float64) (int, bool) {
	raw := atk * mul * (0.9 + rand.Float64()*0.2) * 100 / (100 + def)
	crit := rand.Float64()*100 < critPct
	if crit {
		raw *= critDmg
	}
	return max(1, int(math.Round(raw))), crit
}

func (w *World) tick(now int64) {
	for _, z := range w.zones {
		z.tick(now)
	}
	for _, z := range w.zones {
		z.broadcast(now)
	}
}

func (w *World) gainExp(p *Player, amount int64) {
	p.exp += amount
	p.xpGain += amount
	leveled := false
	for p.char.Level < w.data.MaxLevel {
		need := w.data.ExpToNext(p.char.Level)
		if need <= 0 || p.exp < need {
			break
		}
		p.exp -= need
		p.char.Level++
		leveled = true
	}
	if !leveled {
		return
	}
	p.recalcStats(w.data)
	p.hp, p.res, p.hpDirty = p.stats.MaxHP, p.stats.MaxRes, true
	send(p.conn, map[string]any{"t": "stats", "level": p.char.Level, "stats": p.stats, "exp": p.exp,
		"next": w.data.ExpToNext(p.char.Level)})
	p.zone.event([]any{p.char.ID, 3, p.char.Level})
	c := p.snapshotChar()
	go func() { _ = w.store.SaveProgress(c) }()
}

// Package world runs the realtime game. One loop ticks every zone at 20 Hz; connection goroutines apply
// inputs under the same mutex, so the world is single-writer. It never does I/O while holding the lock:
// saves take a copy and run outside it. Wire format: docs/protocol.md.
package world

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

const (
	StartZone  = "eldoria"
	saveEvery  = 30 * time.Second
	saveTimout = 5 * time.Second
)

// Deps are the world's collaborators; every field is required.
type Deps struct {
	Data     *gamedata.Data
	Progress progressStore
	Social   socialStore
	Guilds   guildStore
	Now      func() time.Time
	Rand     Rand
	Log      Logger
}

type World struct {
	mu      sync.Mutex
	deps    Deps
	zones   map[string]*zone
	players map[int64]*Player // by character id
	saves   sync.WaitGroup
	fxKey   int64 // skill effect ids, unique per cast (the client pairs a field's end with its start)

	parties  map[int64]*party
	partySeq int64
	invites  map[int64]invite // by invited character id

	tradeInvites map[int64]invite

	guilds       map[int64]*guild
	guildSeq     int64
	guildOfChar  map[int64]int64  // character id -> guild id, members only
	guildInvites map[int64]invite // invite.party holds the guild id
	wq           writeQueue
}

func New(d Deps) *World {
	w := &World{deps: d, zones: map[string]*zone{}, players: map[int64]*Player{}, parties: map[int64]*party{},
		invites: map[int64]invite{}, tradeInvites: map[int64]invite{}, guilds: map[int64]*guild{},
		guildOfChar: map[int64]int64{}, guildInvites: map[int64]invite{}}
	w.zone(StartZone) // warm the start zone so its monsters already roam when the first player arrives
	return w
}

func (w *World) nowMs() int64 { return w.deps.Now().UnixMilli() }

func (w *World) zone(id string) *zone {
	if z := w.zones[id]; z != nil {
		return z
	}
	def := w.deps.Data.Zones[id]
	if def == nil {
		return nil
	}
	z := newZone(w, def)
	w.zones[id] = z
	return z
}

// Run ticks the world until ctx ends, then saves every online character and waits for pending saves.
func (w *World) Run(ctx context.Context) {
	tick := time.NewTicker(movement.TickMs * time.Millisecond)
	save := time.NewTicker(saveEvery)
	defer tick.Stop()
	defer save.Stop()
	for {
		select {
		case <-ctx.Done():
			w.saveAll()
			w.saves.Wait()
			return
		case <-tick.C:
			w.mu.Lock()
			w.tick(w.nowMs())
			w.mu.Unlock()
		case <-save.C:
			w.saveAll()
		}
	}
}

func (w *World) tick(now int64) {
	for _, z := range w.zones {
		z.tick(now)
	}
	for _, z := range w.zones {
		z.broadcast(now)
	}
}

func (w *World) saveAll() {
	w.mu.Lock()
	type pending struct {
		id int64
		p  entities.CharacterProgress
	}
	all := make([]pending, 0, len(w.players))
	for _, p := range w.players {
		all = append(all, pending{p.char.ID, p.progress()})
	}
	w.mu.Unlock()
	for _, s := range all {
		w.save(s.id, s.p)
	}
}

// save persists a copy taken under the lock, on its own goroutine with its own deadline.
func (w *World) save(id int64, p entities.CharacterProgress) {
	w.saves.Add(1)
	go func() {
		defer w.saves.Done()
		ctx, cancel := context.WithTimeout(context.Background(), saveTimout)
		defer cancel()
		if err := w.deps.Progress.SaveProgress(ctx, id, p, w.deps.Now()); err != nil {
			w.deps.Log.Printf("world: save character %d: %v", id, err)
		}
	}()
}

func (w *World) send(c Conn, msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		w.deps.Log.Printf("world: marshal %T: %v", msg, err)
		return
	}
	if !c.Send(b) {
		c.Close("Connection too slow.")
	}
}

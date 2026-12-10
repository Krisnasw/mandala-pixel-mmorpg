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
	Data      *gamedata.Data
	Progress  progressStore
	Social    socialStore
	Mail      mailer
	Mentor    mentorStore
	Mod       modStore // nil: staff commands are refused
	Trades    trader
	Guilds    guildStore
	Market    marketStore
	Bank      bankStore
	GuildBank guildBanker
	Season    seasonStore // ladder scores and territories; nil keeps them off
	SeasonPay seasonPayer
	Rift      riftStore  // the Endless Rift ladder and Daily Rift board; nil leaves them empty
	State     stateStore // parties and dungeon runs that survive a restart; nil keeps them in memory only
	Now       func() time.Time
	Rand      Rand
	Log       Logger
}

type World struct {
	mu      sync.Mutex
	deps    Deps
	zones   map[string]*zone
	players map[int64]*Player // by character id
	saves   sync.WaitGroup
	writeMu sync.Mutex                               // guards writes
	writes  map[int64][]func(context.Context) func() // queued per character; a key means it is draining
	fxKey   int64                                    // skill effect ids, unique per cast (the client pairs a field's end with its start)

	parties  map[int64]*party
	partySeq int64
	invites  map[int64]invite      // by invited character id
	fq       map[int64]finderEntry // dungeon finder queue, by character id
	wbl      map[int64]string      // finder listings: leader id -> boss type or "act:<id>"
	merges   map[int64]mergeAsk    // pending merge asks, by the asked leader

	tradeInvites map[int64]invite

	guilds       map[int64]*guild
	guildSeq     int64
	guildOfChar  map[int64]int64  // character id -> guild id, members only
	guildInvites map[int64]invite // invite.party holds the guild id
	wq           writeQueue

	runs        map[int64]*dungeonRun
	runSeq      int64
	runOfParty  map[int64]int64     // party id -> its dungeon run
	pend        map[int64]*runRec   // saved runs waiting for a member to log in (persist.go)
	stateSaved  map[stateKey]string // what syncState last wrote
	stateAt     int64
	raids       map[int64]*raidLobby // raid groups by id (raid.go)
	raidSeq     int64
	ready       map[int64]*readyCheck // by party id
	wbSentAt    int64
	omenDay     int64                // the UTC day the omen was last announced
	driftDay    int64                // the UTC day the Daily Rift top was last settled for (rift.go)
	duelInvites map[int64]duelInvite // by the challenged player

	queue    map[int64]*qEntry   // match lines, by character id
	proposed map[int64]*proposal // found matches waiting for answers, by character id
	matches  map[int64]*match
	matchSeq int64

	auctions   map[int64]*auction
	auctionSeq int64
	claims     map[int64]*claim // by character id
	sales      []sale           // oldest first

	wev        *worldEvent           // the clock-driven world event in progress or just ended (wevent.go)
	wevAt      int64                 // when the next one may start
	wevOff     bool                  // the ops switch: no new events
	siege      *siegeRun             // the guild siege in progress (siege.go)
	terr       map[string]*territory // Depths map -> the guild holding it
	ladderAt   int64                 // when the season was last checked for payment
	ladderPaid string                // the season whose rewards this run already sent
}

func New(d Deps) *World {
	w := &World{deps: d, zones: map[string]*zone{}, players: map[int64]*Player{}, parties: map[int64]*party{},
		fq: map[int64]finderEntry{}, wbl: map[int64]string{}, merges: map[int64]mergeAsk{},
		invites: map[int64]invite{}, tradeInvites: map[int64]invite{}, guilds: map[int64]*guild{},
		guildOfChar: map[int64]int64{}, guildInvites: map[int64]invite{}, writes: map[int64][]func(context.Context) func(){},
		auctions: map[int64]*auction{}, claims: map[int64]*claim{}, runs: map[int64]*dungeonRun{}, raids: map[int64]*raidLobby{},
		runOfParty: map[int64]int64{}, pend: map[int64]*runRec{}, stateSaved: map[stateKey]string{}, ready: map[int64]*readyCheck{}, duelInvites: map[int64]duelInvite{},
		queue: map[int64]*qEntry{}, proposed: map[int64]*proposal{}, matches: map[int64]*match{}, terr: map[string]*territory{}}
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
	w.tickDungeons(now)
	w.tickDriftTop(now)
	w.tickPro(now)
	w.tickWorldBosses(now)
	w.tickFinder(now)
	w.tickJournal(now)
	w.tickDuels(now)
	w.tickDebug(now)
	w.tickMatches(now)
	w.tickSiege(now)
	w.tickWorldEvent(now)
	w.tickLadder(now)
	w.syncState(now, false)
}

func (w *World) saveAll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, p := range w.players {
		w.commitBank(p) // progress and bank together: a bank move whose own write failed is caught here
	}
	w.syncState(w.nowMs(), true) // parties and runs go out with the characters, also on shutdown
}

// save persists a copy taken under the lock, after every write already queued for the character.
func (w *World) save(id int64, p entities.CharacterProgress) {
	w.persistChar(id, func(ctx context.Context) func() {
		if err := w.deps.Progress.SaveProgress(ctx, id, p, w.deps.Now()); err != nil {
			w.deps.Log.Printf("world: save character %d: %v", id, err)
		}
		return nil
	})
}

// persistChar queues a write for one character; writes run off the lock, one at a time, in the order they
// were queued, so an older snapshot never lands after a newer one. Call it under the lock, right after
// taking the snapshot. The func a write returns (if any) runs under the lock.
func (w *World) persistChar(id int64, write func(ctx context.Context) func()) {
	w.saves.Add(1)
	w.writeMu.Lock()
	q, draining := w.writes[id]
	w.writes[id] = append(q, write)
	w.writeMu.Unlock()
	if !draining {
		go w.drainChar(id)
	}
}

// persistPair queues one write in two characters' queues: it runs once both reach it, while both wait,
// so it is ordered with each one's other writes. Pair writes join every queue they share in the same
// order (they are queued under the lock), so two of them never wait on each other. Call it under the lock.
func (w *World) persistPair(a, b int64, write func(ctx context.Context) func()) {
	var arrived sync.WaitGroup
	arrived.Add(2)
	done := make(chan struct{})
	w.persistChar(a, func(ctx context.Context) func() {
		arrived.Done()
		arrived.Wait()
		defer close(done)
		return write(ctx)
	})
	w.persistChar(b, func(context.Context) func() {
		arrived.Done()
		<-done
		return nil
	})
}

func (w *World) drainChar(id int64) {
	for {
		w.writeMu.Lock()
		q := w.writes[id]
		if len(q) == 0 {
			delete(w.writes, id)
			w.writeMu.Unlock()
			return
		}
		write := q[0]
		w.writes[id] = q[1:]
		w.writeMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), saveTimout)
		apply := write(ctx)
		cancel()
		if apply != nil {
			w.mu.Lock()
			apply()
			w.mu.Unlock()
		}
		w.saves.Done()
	}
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

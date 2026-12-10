package handler

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/character"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/world"
)

const (
	maxWSFrame   = 64 << 10
	joinTimeout  = 10 * time.Second
	writeTimeout = 5 * time.Second
	sendQueue    = 512
	kickGrace    = 200 * time.Millisecond // lets the kick frame reach the client before the close

	msgRate  = 50  // sustained client messages per second: a playing client sends ~20 moves/s plus actions
	msgBurst = 100 // short bursts (opening panels, rapid skills) stay under this
)

// bucket is a per-connection token bucket. It drops messages arriving faster than a real client sends, so a
// flood (move spam to speedhack, market scraping, chat spam) never reaches the single-writer world.
type bucket struct {
	tokens float64
	last   time.Time
}

func (b *bucket) allow(now time.Time) bool {
	if b.last.IsZero() {
		b.tokens = msgBurst
	} else {
		b.tokens = math.Min(b.tokens+now.Sub(b.last).Seconds()*msgRate, msgBurst)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// wsConn adapts a websocket to world.Conn: sends go through a buffered queue drained by one writer, so
// the world never blocks on a slow client.
type wsConn struct {
	c      *websocket.Conn
	out    chan []byte
	ctx    context.Context
	cancel context.CancelFunc
}

func (c *wsConn) Send(msg []byte) bool {
	select {
	case c.out <- msg:
		return true
	case <-c.ctx.Done():
		return true
	default:
		return false
	}
}

func (c *wsConn) Close(reason string) {
	b, _ := json.Marshal(map[string]any{"t": "kick", "reason": reason})
	select { // best effort: the kick tells the client to stop reconnecting and show why
	case c.out <- b:
	default:
	}
	go func() {
		time.Sleep(kickGrace)
		_ = c.c.Close(websocket.StatusNormalClosure, "")
		c.cancel()
	}()
}

func (c *wsConn) writer() {
	for {
		select {
		case <-c.ctx.Done():
			return
		case b := <-c.out:
			ctx, cancel := context.WithTimeout(c.ctx, writeTimeout)
			err := c.c.Write(ctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				c.cancel()
				return
			}
		}
	}
}

func (h *Handler) socket(w http.ResponseWriter, r *http.Request) {
	// Auth is the token inside the "join" message, never a cookie, so the origin check is defence in depth:
	// another site's page cannot open a socket here, even with a token it got some other way.
	if !originOK(r) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true}) // checked by originOK
	if err != nil {
		return
	}
	c.SetReadLimit(maxWSFrame)
	ctx, cancel := context.WithCancel(h.ctx)
	conn := &wsConn{c: c, out: make(chan []byte, sendQueue), ctx: ctx, cancel: cancel}
	go conn.writer()
	defer cancel()

	var player *world.Player
	var lim bucket
	defer func() {
		if player != nil {
			h.world.Leave(player)
		}
	}()
	for {
		readCtx, stop := ctx, context.CancelFunc(func() {})
		if player == nil {
			readCtx, stop = context.WithTimeout(ctx, joinTimeout)
		}
		_, data, err := c.Read(readCtx)
		stop()
		if err != nil {
			_ = c.CloseNow()
			return
		}
		if !lim.allow(time.Now()) {
			continue // over the rate: drop before the world lock; the client reconciles from the next snapshot
		}
		if player == nil {
			player = h.join(ctx, conn, data)
			continue
		}
		var in world.Input
		if json.Unmarshal(data, &in) == nil {
			h.world.Handle(player, in)
		}
	}
}

// join authenticates the first frame and puts the chosen character into the world.
func (h *Handler) join(ctx context.Context, conn *wsConn, data []byte) *world.Player {
	var j struct {
		T           string `json:"t"`
		Token       string `json:"token"`
		CharacterID int64  `json:"characterId"`
	}
	if json.Unmarshal(data, &j) != nil || j.T != "join" {
		return nil
	}
	accountID, err := h.auth.Authenticate(ctx, j.Token)
	if err != nil {
		conn.Close("Session expired, please sign in again.")
		return nil
	}
	st, err := h.mod.Standing(ctx, accountID)
	if err != nil {
		conn.Close("Session expired, please sign in again.")
		return nil
	}
	if st.Banned { // a session older than the ban is already deleted; this covers a ban made after login
		conn.Close("This account has been banned.")
		return nil
	}
	v, err := h.chars.ForPlay(ctx, accountID, j.CharacterID)
	if err != nil {
		conn.Close("Character not found.")
		return nil
	}
	if h.world.Release(ctx, v.ID) { // the previous session's save may have landed after the first read
		if v, err = h.chars.ForPlay(ctx, accountID, j.CharacterID); err != nil {
			conn.Close("Character not found.")
			return nil
		}
	}
	c := toWorldCharacter(v)
	c.AccountID, c.Role, c.Muted, c.Frozen = accountID, st.Role, st.Muted, st.Frozen
	return h.world.Join(conn, c)
}

func toWorldCharacter(v character.PlayView) world.Character {
	return world.Character{ID: v.ID, UUID: v.UUID, Name: v.Name, Job: v.Job, Stage: v.Stage, Level: v.Level,
		Appearance: v.Appearance, Exp: v.Exp, Gold: v.Gold, Zone: v.Zone, X: v.X, Y: v.Y, HasPos: v.HasPos,
		Inventory: v.Inventory, Equipment: v.Equipment, Discovered: v.Discovered, Build: v.Build, Quests: v.Quests, Rep: v.Rep, Asc: v.Asc, Life: v.Life, Gear: v.Gear, Souls: v.Souls, Shop: v.Shop,
		PvpKills: v.PvpKills, PvpDeaths: v.PvpDeaths, Honor: v.Honor, HonorSpent: v.HonorSpent,
		PvpRating: v.PvpRating, DuelsWon: v.DuelsWon, DuelsLost: v.DuelsLost, BankGold: v.BankGold, BankItems: v.BankItems, BankLog: v.BankLog, ArenaKills: v.ArenaKills, BgWon: v.BgWon, BgLost: v.BgLost, Sigils: v.Sigils, Companions: v.Companions}
}

// originOK accepts a browser socket only from the page's own host (Origin's host equals Host). The dev server
// checks Origin itself and rewrites it, so it passes. No Origin is a non-browser client (bots, smoke tests),
// which an origin check cannot stop anyway.
func originOK(r *http.Request) bool {
	o := r.Header.Get("origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host)
}

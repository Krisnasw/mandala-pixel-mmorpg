package world

import (
	"context"
	"time"
)

// Release makes a character's stored row current before it is read for a new session: a session still
// online is ended (its leave save is queued), then it waits for every queued write of the character to land.
// It reports whether it had to do either, in which case the caller must read the row again. Without it a quick
// reconnect reads the row before the previous session's save committed and plays on stale EXP and items.
func (w *World) Release(ctx context.Context, id int64) bool {
	acted := false
	w.mu.Lock()
	if old := w.players[id]; old != nil {
		old.conn.Close("Signed in from another window.")
		w.leaveLocked(old)
		acted = true
	}
	w.mu.Unlock()
	for {
		w.writeMu.Lock()
		_, busy := w.writes[id]
		w.writeMu.Unlock()
		if !busy || ctx.Err() != nil {
			return acted
		}
		acted = true
		time.Sleep(5 * time.Millisecond)
	}
}

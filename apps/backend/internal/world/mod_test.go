package world

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/staff"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/moderation"
)

// fakeMod answers the moderation usecase with what a test sets; the rules are tested in the usecase.
type fakeMod struct {
	mu    sync.Mutex
	out   moderation.Outcome
	err   error
	calls []string
	flags []string
}

func (f *fakeMod) Run(_ context.Context, actor int64, op, arg string) (moderation.Outcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, op+" "+arg)
	return f.out, f.err
}

func (f *fakeMod) Flag(_ context.Context, name, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.flags = append(f.flags, name+": "+reason)
	return nil
}

func flag(v bool) *bool { return &v }

// modPair has Tess (id 1, account 10, role) and Bran (id 2, account 20, a player) online.
func modPair(t *testing.T, role staff.Role) (*World, *fakeMod, *Player, *Player, *fakeConn, *fakeConn) {
	t.Helper()
	w, _, c := setup(t)
	f := &fakeMod{}
	w.deps.Mod = f
	ca, cb := &fakeConn{}, &fakeConn{}
	c.AccountID, c.Role = 10, role
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name, c2.AccountID, c2.Role = 2, "u-2", "Bran", 20, staff.Player
	b := w.Join(cb, c2)
	w.saves.Wait()
	return w, f, a, b, ca, cb
}

func TestModRefusesNonStaffAsUnknownCommand(t *testing.T) {
	w, f, _, b, _, cb := modPair(t, staff.Admin)
	for _, op := range []string{"ban", "mute", "audit", "kick"} {
		w.Handle(b, Input{T: "mod", Op: op, Arg: "Tess"})
	}
	w.saves.Wait()
	if len(f.calls) != 0 {
		t.Fatalf("a player reached the usecase: %v", f.calls)
	}
	if got := sysTexts(cb); len(got) != 4 || got[0] != "Unknown command /ban. Try /p, /g, /w Name, /invite Name, /trade Name, /duel Name, /ginvite Name, /leave." {
		t.Fatalf("replies: %v", got)
	}
}

func TestModRefusesAboveRole(t *testing.T) {
	w, f, a, _, ca, _ := modPair(t, staff.Mod)
	w.Handle(a, Input{T: "mod", Op: "ban", Arg: "Bran"})
	w.Handle(a, Input{T: "mod", Op: "restore", Arg: "Bran"})
	w.saves.Wait()
	if len(f.calls) != 0 || len(sysTexts(ca)) != 2 {
		t.Fatalf("a moderator may not ban: calls %v, replies %v", f.calls, sysTexts(ca))
	}
}

func TestMuteBlocksChatAndUnmuteRestoresIt(t *testing.T) {
	w, f, a, b, ca, cb := modPair(t, staff.Mod)
	f.out = moderation.Outcome{Account: 20, Muted: flag(true), Lines: []string{"Bran: mute done."}}
	w.Handle(a, Input{T: "mod", Op: "mute", Arg: "Bran"})
	w.saves.Wait()
	if !slices.Equal(f.calls, []string{"mute Bran"}) || !b.muted || sysTexts(ca)[0] != "Bran: mute done." {
		t.Fatalf("mute not applied: %v muted=%v %v", f.calls, b.muted, sysTexts(ca))
	}
	w.Handle(b, Input{T: "chat", Text: "hello"})
	w.Handle(b, Input{T: "chat", Ch: "guild", Text: "hello"})
	if ca.last("chat") != nil || sysTexts(cb)[0] != mutedReply {
		t.Fatalf("a muted player still talks: %v %v", ca.last("chat"), sysTexts(cb))
	}
	f.out = moderation.Outcome{Account: 20, Muted: flag(false)}
	w.Handle(a, Input{T: "mod", Op: "unmute", Arg: "Bran"})
	w.saves.Wait()
	w.Handle(b, Input{T: "chat", Text: "hello"})
	if ca.last("chat")["text"] != "hello" {
		t.Fatal("unmuted chat goes out again")
	}
}

func TestMuteFromTheDatabaseAppliesOnJoin(t *testing.T) {
	w, _, c := setup(t)
	c.Muted = true
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.Handle(p, Input{T: "chat", Text: "hi"})
	if conn.last("chat") != nil {
		t.Fatal("a muted account stays muted across logins")
	}
}

func TestKickAndBanCloseTheTargetsSocket(t *testing.T) {
	w, f, a, _, _, cb := modPair(t, staff.Admin)
	f.out = moderation.Outcome{Account: 20, Kick: "You were removed by a moderator."}
	w.Handle(a, Input{T: "mod", Op: "kick", Arg: "Bran"})
	w.saves.Wait()
	if cb.closed != "You were removed by a moderator." {
		t.Fatalf("closed with %q", cb.closed)
	}
}

func TestModErrorsReachTheActor(t *testing.T) {
	w, f, a, _, ca, _ := modPair(t, staff.Admin)
	f.err = fault.Invalid("No player named Zed")
	w.Handle(a, Input{T: "mod", Op: "ban", Arg: "Zed"})
	w.saves.Wait()
	if ca.last("no")["why"] != "No player named Zed" {
		t.Fatalf("refusal: %v", ca.last("no"))
	}
	f.err = moderation.ErrDenied // the role was revoked since the join
	w.Handle(a, Input{T: "mod", Op: "ban", Arg: "Bran"})
	w.saves.Wait()
	if got := sysTexts(ca); got[len(got)-1][:15] != "Unknown command" {
		t.Fatalf("denied: %v", got)
	}
	f.err = errors.New("db down")
	w.Handle(a, Input{T: "mod", Op: "ban", Arg: "Bran"})
	w.saves.Wait()
	if ca.last("no")["why"] != errTryLater.Error() {
		t.Fatalf("store failure: %v", ca.last("no"))
	}
}

func TestFrozenAccountCannotTradeOrMail(t *testing.T) {
	w, f, a, b, _, cb := modPair(t, staff.Mod)
	f.out = moderation.Outcome{Account: 20, Frozen: flag(true)}
	w.Handle(a, Input{T: "mod", Op: "mute", Arg: "Bran"}) // mod may not freeze; the fake returns a freeze anyway
	w.saves.Wait()
	if !b.frozen {
		t.Fatal("the outcome freezes the target's online character")
	}
	for _, typ := range []string{"eco", "trade", "mail"} {
		w.Handle(b, Input{T: typ, Op: "list"})
		if cb.last("no")["why"] != frozenReply {
			t.Fatalf("%s while frozen: %v", typ, cb.last("no"))
		}
		cb.msgs = nil
	}
	w.Handle(b, Input{T: "ping"})
	if cb.last("pong") == nil {
		t.Fatal("a frozen account still plays")
	}
}

func TestDebugOverlayIsStaffOnly(t *testing.T) {
	w, _, a, b, ca, cb := modPair(t, staff.Mod)
	if ca.last("welcome")["dev"] != true || cb.last("welcome")["dev"] != false {
		t.Fatalf("welcome.dev: %v %v", ca.last("welcome")["dev"], cb.last("welcome")["dev"])
	}
	var m *monster
	for _, mm := range a.zone.monsters {
		m = mm
		break
	}
	m.x, m.y = a.x+40, a.y
	w.Handle(a, Input{T: "dbg", On: true})
	w.Handle(b, Input{T: "dbg", On: true})
	w.mu.Lock()
	w.tickDebug(1000)
	w.mu.Unlock()
	msg := ca.last("dbg")
	if msg == nil || cb.last("dbg") != nil {
		t.Fatalf("overlay: staff %v, player %v", msg, cb.last("dbg"))
	}
	var row []any
	for _, r := range msg["mobs"].([]any) {
		if r.([]any)[0] == float64(m.id) {
			row = r.([]any)
		}
	}
	if len(row) != 10 || row[1] != m.def.Name || row[2] != m.x || row[3] != m.y {
		t.Fatalf("row %v", row)
	}
	ca.msgs = nil
	w.mu.Lock()
	w.tickDebug(1100) // inside the interval
	w.mu.Unlock()
	if ca.last("dbg") != nil {
		t.Fatal("the overlay is throttled")
	}
	w.Handle(a, Input{T: "dbg", On: false})
	w.mu.Lock()
	w.tickDebug(5000)
	w.mu.Unlock()
	if ca.last("dbg") != nil {
		t.Fatal("off stops it")
	}
}

func TestAnnPrefHidesOwnDropsFromOthers(t *testing.T) {
	w, _, a, b, ca, cb := modPair(t, staff.Player)
	w.mu.Lock()
	w.announce(a, "drops", "Tess found a thing!")
	w.mu.Unlock()
	if ca.last("ann") == nil || cb.last("ann") == nil {
		t.Fatal("announced to everyone by default")
	}
	ca.msgs, cb.msgs = nil, nil
	w.Handle(a, Input{T: "annpref", Hide: true})
	w.mu.Lock()
	w.announce(a, "drops", "Tess found a thing!")
	w.announce(a, "progress", "Tess reached level 100!")
	w.mu.Unlock()
	if ca.last("ann") == nil {
		t.Fatal("you always hear your own news")
	}
	if got := cb.last("ann")["w"].(map[string]any); got["cat"] != "progress" {
		t.Fatalf("only drops are hidden: %v", got)
	}
	w.Handle(b, Input{T: "annpref", Hide: true})
	if !b.annHide {
		t.Fatal("stored per player")
	}
	w.Handle(a, Input{T: "annpref", Hide: false})
	if a.annHide {
		t.Fatal("and can be turned off")
	}
}

func TestByeSavesAndLeaves(t *testing.T) {
	w, fp, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	p.char.Gold = 777
	w.Handle(p, Input{T: "bye"})
	w.saves.Wait()
	if w.players[c.ID] != nil || p.zone.players[c.ID] != nil {
		t.Fatal("bye leaves the world at once")
	}
	if fp.saves[c.ID].Gold != 777 {
		t.Fatalf("bye saves: %+v", fp.saves[c.ID])
	}
	w.Leave(p) // the socket closing afterwards is a no-op
	w.Handle(p, Input{T: "chat", Text: "late"})
	w.saves.Wait()
}

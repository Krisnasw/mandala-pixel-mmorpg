package moderation

import (
	"context"
	"errors"
	"testing"
)

func TestEventsSwitch(t *testing.T) {
	uc, m := newUC()
	ctx := context.Background()
	if on, _ := uc.WorldEventsOn(ctx); !on {
		t.Fatal("events default to on")
	}
	if _, err := uc.Run(ctx, 2, "events", "off"); !errors.Is(err, ErrDenied) {
		t.Fatalf("a moderator may not: %v", err)
	}
	if _, err := uc.Run(ctx, 1, "events", "maybe"); err == nil {
		t.Fatal("bad argument accepted")
	}
	out, err := uc.Run(ctx, 1, "events", "off")
	if err != nil || out.Events == nil || *out.Events {
		t.Fatalf("off: %+v %v", out, err)
	}
	if on, _ := uc.WorldEventsOn(ctx); on {
		t.Fatal("off was not stored")
	}
	if len(m.log) != 1 || m.log[0].Op != "events" || m.log[0].Detail != "off" {
		t.Fatalf("not audited: %+v", m.log)
	}
}

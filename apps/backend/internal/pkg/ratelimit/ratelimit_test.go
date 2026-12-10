package ratelimit

import (
	"testing"
	"time"
)

func TestAllow(t *testing.T) {
	now := time.Unix(1000, 0)
	l := New(3, time.Minute, func() time.Time { return now })

	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("attempt %d refused within the limit", i+1)
		}
	}
	ok, retry := l.Allow("a")
	if ok || retry != time.Minute {
		t.Fatalf("4th attempt: ok=%v retry=%v, want refused with 1m", ok, retry)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("another key shares the first key's count")
	}

	now = now.Add(40 * time.Second)
	if ok, retry := l.Allow("a"); ok || retry != 20*time.Second {
		t.Fatalf("mid-window: ok=%v retry=%v, want refused with 20s", ok, retry)
	}

	now = now.Add(20 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("a new window still refuses")
	}
	if len(l.hits) != 1 {
		t.Fatalf("finished windows kept: %d keys, want 1", len(l.hits))
	}
}

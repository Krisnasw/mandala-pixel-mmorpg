package world

import (
	"encoding/json"
	"testing"
)

func TestLearnFromTheWire(t *testing.T) {
	w, fp, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	first := w.deps.Data.Skills.Classes[c.Job][0].ID

	var in Input
	if err := json.Unmarshal([]byte(`{"t":"learn","id":"`+first+`"}`), &in); err != nil || in.Key != first {
		t.Fatalf("a string id must decode into Key: %+v %v", in, err)
	}
	if err := json.Unmarshal([]byte(`{"t":"tgt","id":42}`), &in); err != nil || in.ID != 42 {
		t.Fatal("a numeric id must still decode into ID")
	}

	w.Handle(p, Input{T: "learn", Key: first})
	if p.build.Skills[first] != 1 || conn.last("build") == nil {
		t.Fatalf("learn must add a rank and send the build: %v", p.build.Skills)
	}
	w.saves.Wait()
	if string(fp.saves[c.ID].Build) == "" {
		t.Fatal("the build must be saved")
	}
	w.Handle(p, Input{T: "learn", Key: "nope"})
	if conn.last("no")["why"] != "Not a skill of this job" {
		t.Fatal("refusals use the client's own message")
	}
	w.Handle(p, Input{T: "respec"})
	if len(p.build.Skills) != 0 {
		t.Fatal("respec refunds every skill")
	}

	w.Leave(p)
	c.Build = []byte(`{"skills":{"` + first + `":2}}`)
	p2 := w.Join(&fakeConn{}, c)
	if p2.build.Skills[first] != 2 || p2.build.Runes.Lv == nil {
		t.Fatal("rejoin restores the build, normalized")
	}
}

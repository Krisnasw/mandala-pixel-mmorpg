package world

import (
	"encoding/json"
	"testing"
)

// The client's hunter swings only when cfg.attack is true and reads the welcome's settings as they are,
// so the default must be the client's full config, not an empty object.
func TestWelcomeSendsCompleteAutoDefaults(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	w.Join(conn, c)
	auto, _ := conn.last("welcome")["auto"].(map[string]any)
	if auto["attack"] != true || auto["skills"] != true || auto["potions"] != true || auto["radius"] == nil {
		t.Fatalf("welcome auto settings incomplete: %v", auto)
	}
	if _, ok := auto["skillList"].([]any); !ok {
		t.Fatalf("skillList must be an array: %v", auto)
	}
}

func TestAutoSettingsKeptAcrossZoneChange(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	cfg := json.RawMessage(`{"attack":false,"radius":7,"skillList":[],"bar":[]}`)
	w.Handle(p, Input{T: "auto", Cfg: cfg})
	w.mu.Lock()
	w.transfer(p, "starfields", p.x, p.y)
	w.mu.Unlock()
	auto, _ := conn.last("welcome")["auto"].(map[string]any)
	if auto["attack"] != false || auto["radius"] != 7.0 {
		t.Fatalf("settings lost on zone change: %v", auto)
	}
}

func TestAutoCfgValid(t *testing.T) {
	big := make([]byte, autoCfgMax+1)
	for i := range big {
		big[i] = ' '
	}
	copy(big, `{"attack":true,"skillList":[],"bar":[]}`)
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{"attack":true,"skillList":[],"bar":[]}`, true},
		{`{"attack":true,"skillList":[{"id":"x","on":true}],"bar":["x"],"radius":12}`, true},
		{``, false},
		{`null`, false},
		{`[]`, false},
		{`{}`, false},                       // the client would hunt without attacking
		{`{"attack":true,"bar":[]}`, false}, // the client's welcome handler indexes skillList
		{`{"attack":"yes","skillList":[],"bar":[]}`, false},
		{string(big), false},
	} {
		if got := autoCfgValid(json.RawMessage(tc.raw)); got != tc.want {
			t.Errorf("autoCfgValid(%.40q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

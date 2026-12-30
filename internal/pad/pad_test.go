package pad

import (
	"encoding/json"
	"testing"

	"stikku/internal/gamepad"
)

func center() gamepad.State { return gamepad.State{LX: 128, LY: 128, RX: 128, RY: 128} }

func def() *Settings { return &Settings{Map: DefaultMapping()} }

func TestNeutral(t *testing.T) {
	if r := Convert(center(), def()); r != (Report{}) {
		t.Errorf("%+v", r)
	}
}

func TestDefaultButtons(t *testing.T) {
	want := []uint16{0x4000, 0x1000, 0x2000, 0x8000, 0x100, 0x200, 0, 0, 0x20, 0x10, 0x40, 0x80, 0x400, 0, 1, 8, 2, 4}
	for i, w := range want {
		s := center()
		s.Buttons = 1 << i
		if r := Convert(s, def()); r != (Report{Buttons: w}) {
			t.Errorf("%s: %+v, want %#x", ButtonName(i), r, w)
		}
	}
	for i := range Buttons {
		if ButtonName(i) == "" {
			t.Errorf("button %d has no name", i)
		}
	}
}

func TestSticks(t *testing.T) {
	const full = 32767
	for _, c := range []struct {
		x, y uint8
		dead float64
		wx   int16
		wy   int16
	}{
		{0, 128, 0, -full, 0}, {255, 128, 0, full, 0},
		{128, 0, 0, 0, full}, {128, 255, 0, 0, -full}, // up is positive
		{140, 128, 0.1, 0, 0}, {255, 128, 0.3, full, 0}, {0, 128, 0.3, -full, 0},
	} {
		if x, y := stick(c.x, c.y, c.dead); x != c.wx || y != c.wy {
			t.Errorf("stick(%d, %d, %v) = %d, %d", c.x, c.y, c.dead, x, y)
		}
	}
	// No jump at the edge of the dead zone.
	if x, _ := stick(142, 128, 0.1); x <= 0 || x > 1000 {
		t.Errorf("just past the dead zone: %d", x)
	}
}

func TestTriggers(t *testing.T) {
	s := center()
	s.L2, s.R2, s.Buttons = 255, 100, gamepad.L2|gamepad.R2
	if r := Convert(s, def()); r != (Report{LT: 255, RT: 100}) {
		t.Errorf("%+v", r)
	}
	c := def()
	c.TriggerDeadzone = 0.5
	if r := Convert(s, c); r != (Report{LT: 255}) {
		t.Errorf("dead zone: %+v", r)
	}
}

func TestRemap(t *testing.T) {
	c := def()
	c.Map[1] = "RT" // Cross
	c.Map[6] = "LB" // L2
	c.Map[2] = None // Circle
	s := center()
	s.Buttons = gamepad.Cross | gamepad.Circle
	s.L2 = 200
	if r := Convert(s, c); r != (Report{RT: 255, Buttons: 0x100}) {
		t.Errorf("%+v", r)
	}
}

func TestMappingJSON(t *testing.T) {
	m := DefaultMapping()
	m[1] = "Y"
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var got Mapping
	if err := json.Unmarshal(b, &got); err != nil || got != m {
		t.Errorf("%v, %v", got, err)
	}
	if err := json.Unmarshal([]byte(`{"Silang":"bogus","L1":"RB"}`), &got); err != nil || got[1] != "A" || got[4] != "RB" {
		t.Errorf("%v, %v", got, err)
	}
}

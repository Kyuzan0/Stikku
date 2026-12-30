// Package pad turns the state of a controller into that of an Xbox 360
// controller.
package pad

import (
	"encoding/json"
	"fmt"
	"math"

	"stikku/internal/gamepad"
)

// Report is XUSB_REPORT.
type Report struct {
	Buttons        uint16
	LT, RT         uint8
	LX, LY, RX, RY int16
}

// Target is what a button does.
type Target string

const None Target = "Tidak ada"

const (
	leftTrigger  Target = "LT"
	rightTrigger Target = "RT"
)

// Targets lists every target, in the order to offer them.
var Targets = []Target{"A", "B", "X", "Y", "LB", "RB", leftTrigger, rightTrigger, "Back", "Start",
	"LS", "RS", "Guide", "D-pad atas", "D-pad kanan", "D-pad bawah", "D-pad kiri", None}

var bits = map[Target]uint16{
	"D-pad atas": 0x0001, "D-pad bawah": 0x0002, "D-pad kiri": 0x0004, "D-pad kanan": 0x0008,
	"Start": 0x0010, "Back": 0x0020, "LS": 0x0040, "RS": 0x0080, "LB": 0x0100, "RB": 0x0200,
	"Guide": 0x0400, "A": 0x1000, "B": 0x2000, "X": 0x4000, "Y": 0x8000,
}

func valid(t Target) bool {
	_, ok := bits[t]
	return ok || t == leftTrigger || t == rightTrigger || t == None
}

// Buttons is how many buttons a Mapping has: gamepad.Button's, in its order.
const Buttons = 18

// Mapping holds the target of each button. In JSON it is an object by name.
type Mapping [Buttons]Target

// DefaultMapping keeps every button where an Xbox controller has it.
func DefaultMapping() Mapping {
	return Mapping{"X", "A", "B", "Y", "LB", "RB", leftTrigger, rightTrigger, "Back", "Start", "LS", "RS",
		"Guide", None, "D-pad atas", "D-pad kanan", "D-pad bawah", "D-pad kiri"}
}

// ButtonName names button i in files, for every kind of controller.
func ButtonName(i int) string { return gamepad.Button(1 << i).String() }

func (m Mapping) MarshalJSON() ([]byte, error) {
	o := map[string]Target{}
	for i, t := range m {
		o[ButtonName(i)] = t
	}
	return json.Marshal(o)
}

// UnmarshalJSON leaves the default for buttons missing or unknown targets.
func (m *Mapping) UnmarshalJSON(b []byte) error {
	var o map[string]Target
	if err := json.Unmarshal(b, &o); err != nil {
		return fmt.Errorf("mapping: %w", err)
	}
	*m = DefaultMapping()
	for i := range m {
		if t, ok := o[ButtonName(i)]; ok && valid(t) {
			m[i] = t
		}
	}
	return nil
}

// Settings shape the sticks, triggers and buttons. Dead zones are fractions
// of the full travel.
type Settings struct {
	LeftDeadzone, RightDeadzone, TriggerDeadzone float64
	Map                                          Mapping
}

// Convert maps a state.
func Convert(s gamepad.State, c *Settings) Report {
	var r Report
	r.LX, r.LY = stick(s.LX, s.LY, c.LeftDeadzone)
	r.RX, r.RY = stick(s.RX, s.RY, c.RightDeadzone)
	for i, t := range c.Map {
		b := gamepad.Button(1 << i)
		var v uint8
		switch b {
		case gamepad.L2:
			v = trigger(s.L2, c.TriggerDeadzone)
		case gamepad.R2:
			v = trigger(s.R2, c.TriggerDeadzone)
		default:
			if s.Buttons.Has(b) {
				v = 255
			}
		}
		switch t {
		case leftTrigger:
			r.LT = max(r.LT, v)
		case rightTrigger:
			r.RT = max(r.RT, v)
		default:
			// A trigger used as a button presses it past a third.
			if v == 255 || v > 85 {
				r.Buttons |= bits[t]
			}
		}
	}
	return r
}

// stick applies a round dead zone, stretching what is outside it over the
// full range so that small moves stay possible. Xbox's Y grows upwards.
func stick(x, y uint8, dead float64) (int16, int16) {
	fx, fy := axis(x), -axis(y)
	l := math.Hypot(fx, fy)
	if l <= dead || l == 0 {
		return 0, 0
	}
	k := (min(l, 1) - dead) / (1 - dead) / min(l, 1)
	return toInt16(fx * k), toInt16(fy * k)
}

func axis(v uint8) float64 {
	d := float64(v) - 128
	if d < 0 {
		return d / 128
	}
	return d / 127
}

func toInt16(v float64) int16 {
	return int16(math.Round(max(-1, min(v, 1)) * math.MaxInt16))
}

func trigger(v uint8, dead float64) uint8 {
	f := float64(v) / 255
	if f <= dead {
		return 0
	}
	return uint8(math.Round((f - dead) / (1 - dead) * 255))
}

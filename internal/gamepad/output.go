package gamepad

import (
	"encoding/binary"
	"hash/crc32"
	"time"
)

// Output is what the controller shows and how it shakes.
type Output struct {
	R, G, B uint8
	Weak    uint8 // the small motor, on the right
	Strong  uint8 // the large motor, on the left
	// The pulses are for motors that only run at full speed or not at all:
	// they are switched on and off quickly for less.
	PulseWeak, PulseStrong bool
	// Save has the controller report less often over Bluetooth, which
	// keeps its radio quiet for longer.
	Save bool
}

// The times between reports over Bluetooth, in milliseconds. The first is
// that of USB.
const (
	interval     = 4
	saveInterval = 10
)

// pulsePeriod is short enough to feel like one vibration.
const pulsePeriod = 60 * time.Millisecond

// pulse returns how long of each period a motor runs for a level.
//
// Measured with the motion sensor: in under 18 ms a motor hardly starts to
// turn, and from there strength grows evenly.
func pulse(level uint8) time.Duration {
	const least = 18 * time.Millisecond
	on := least + (pulsePeriod-least)*time.Duration(level)/255
	if pulsePeriod-on < 5*time.Millisecond {
		return pulsePeriod
	}
	return on
}

// frame returns what to send at a time in the period, and when in it to
// send next. No next means that the output stays as it is.
func (o Output) frame(at time.Duration) (f Output, next time.Duration) {
	next = pulsePeriod
	turns := false
	motor := func(level *uint8, pulses bool) {
		if !pulses || *level == 0 {
			return
		}
		on := pulse(*level)
		*level = 255
		switch {
		case on == pulsePeriod:
			return
		case at >= on:
			*level = 0
		default:
			next = min(next, on)
		}
		turns = true
	}
	motor(&o.Weak, o.PulseWeak)
	motor(&o.Strong, o.PulseStrong)
	if !turns {
		next = 0
	}
	return o, next
}

// still returns o with its motors off.
func (o Output) still() Output {
	o.Weak, o.Strong = 0, 0
	return o
}

// report encodes the output for a transport.
func (o Output) report(t Transport) []byte {
	// With the flag blink, the zeros at the end stop the light bar from
	// blinking, which some controllers otherwise go on with after pairing.
	const motors, led, blink = 0x01, 0x02, 0x04
	common := []byte{motors | led | blink, 0, 0, o.Weak, o.Strong, o.R, o.G, o.B, 0, 0}
	if t == USB {
		b := make([]byte, 32)
		b[0] = 0x05
		copy(b[1:], common)
		return b
	}
	b := make([]byte, btReportLen)
	b[0] = 0x11
	b[1] = 0x80 | 0x40 | interval // HID data with a checksum
	if o.Save {
		b[1] = 0x80 | 0x40 | saveInterval
	}
	copy(b[3:], common)
	seal(b)
	return b
}

// seal writes the checksum of a Bluetooth report.
func seal(b []byte) {
	crc := crc32.Update(crc32.ChecksumIEEE([]byte{0xA2}), crc32.IEEETable, b[:btReportLen-4])
	binary.LittleEndian.PutUint32(b[btReportLen-4:], crc)
}

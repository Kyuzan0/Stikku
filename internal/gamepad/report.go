// Package gamepad reads game controllers and sets their lights and motors.
package gamepad

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"strings"
)

// Transport is how the controller is connected.
type Transport uint8

const (
	USB Transport = iota
	Bluetooth
	Wireless // a radio that is not told, for controllers read by XInput
)

func (t Transport) String() string {
	return [...]string{"USB", "Bluetooth", "Nirkabel"}[t]
}

// Button is a set of digital buttons.
type Button uint32

const (
	Square Button = 1 << iota
	Cross
	Circle
	Triangle
	L1
	R1
	L2
	R2
	Share
	Options
	L3
	R3
	PS
	TouchClick
	Up
	Right
	Down
	Left
)

var buttonNames = [18]string{
	"Kotak", "Silang", "Bulat", "Segitiga", "L1", "R1", "L2", "R2",
	"Share", "Options", "L3", "R3", "PS", "Touchpad",
	"Atas", "Kanan", "Bawah", "Kiri",
}

// Has reports whether every button of x is pressed.
func (b Button) Has(x Button) bool { return b&x == x }

func (b Button) String() string {
	var names []string
	for i, n := range buttonNames {
		if b&(1<<i) != 0 {
			names = append(names, n)
		}
	}
	return strings.Join(names, ", ")
}

// Resolution of the touchpad.
const (
	TouchWidth  = 1920
	TouchHeight = 942
)

// Touch is one finger on the touchpad.
type Touch struct {
	Active bool
	ID     uint8
	X, Y   uint16
}

// Battery is the charge the controller reports, in steps of about 10%.
type Battery struct {
	Percent int
	Cable   bool // external power is connected
	Full    bool
	Unknown bool // the charge is not told
	Fault   bool // the controller reports a charging or temperature error
}

// State is one input report, with the buttons of a DualShock 4 for those in
// their places on other controllers. Sticks are 0..255, centered near 128, with Y
// growing downwards; triggers are 0..255.
type State struct {
	LX, LY, RX, RY uint8
	L2, R2         uint8
	Buttons        Button
	Touch          [2]Touch
	Battery        Battery
	Headphones     bool // DS4 jack presence in a full HID report
	HeadsetMic     bool
	Motion         [3]int16 // of the accelerometer; only for OnState
	// Full is false for the short Bluetooth report, which has no battery
	// or touchpad.
	Full bool
}

var (
	ErrShort  = errors.New("gamepad: report too short")
	ErrReport = errors.New("gamepad: unknown report")
	ErrCRC    = errors.New("gamepad: bad report checksum")
)

const (
	btReportLen = 78
	// commonLen is the part USB and Bluetooth share, up to the touch count.
	commonLen = 32
	touchLen  = 9
)

// Parse decodes an input report of a DualShock 4, its ID in b[0]. Windows pads reports to the
// longest one of the device, so b may be longer than the report.
func Parse(t Transport, b []byte) (State, error) {
	if len(b) == 0 {
		return State{}, ErrShort
	}
	switch {
	case b[0] == 0x01 && t == USB:
		return parseFull(b[1:])
	case b[0] == 0x01:
		if len(b) < 10 {
			return State{}, ErrShort
		}
		return parseBasic(b[1:]), nil
	case b[0] == 0x11 && t == Bluetooth:
		if len(b) < btReportLen {
			return State{}, ErrShort
		}
		b = b[:btReportLen]
		crc := crc32.ChecksumIEEE([]byte{0xA1})
		crc = crc32.Update(crc, crc32.IEEETable, b[:btReportLen-4])
		if crc != binary.LittleEndian.Uint32(b[btReportLen-4:]) {
			return State{}, ErrCRC
		}
		return parseFull(b[3:])
	}
	return State{}, ErrReport
}

// dpad maps the hat's eight directions, clockwise from up; 8 is released.
var dpad = [16]Button{Up, Up | Right, Right, Right | Down, Down, Down | Left, Left, Left | Up}

func parseBasic(d []byte) State {
	b := dpad[d[4]&0x0F]
	b |= Button(d[4]>>4) * Square
	b |= Button(d[5]) * L1
	b |= Button(d[6]&0x03) * PS
	return State{LX: d[0], LY: d[1], RX: d[2], RY: d[3], Buttons: b, L2: d[7], R2: d[8]}
}

func parseFull(d []byte) (State, error) {
	if len(d) < commonLen+1+touchLen {
		return State{}, ErrShort
	}
	s := parseBasic(d)
	s.Full = true
	s.Battery = parseBattery(d[29])
	s.Headphones = d[29]&0x20 != 0
	s.HeadsetMic = d[29]&0x40 != 0
	for i := range s.Motion {
		s.Motion[i] = int16(binary.LittleEndian.Uint16(d[18+2*i:]))
	}
	if d[commonLen] > 0 { // number of touch samples; the first is the oldest
		n := min(int(d[commonLen]), (len(d)-commonLen-1)/touchLen)
		p := d[commonLen+1+(n-1)*touchLen+1:]
		s.Touch = [2]Touch{parseTouch(p[0:4]), parseTouch(p[4:8])}
	}
	return s, nil
}

func parseTouch(p []byte) Touch {
	return Touch{
		Active: p[0]&0x80 == 0,
		ID:     p[0] & 0x7F,
		X:      uint16(p[1]) | uint16(p[2]&0x0F)<<8,
		Y:      uint16(p[2]>>4) | uint16(p[3])<<4,
	}
}

func parseBattery(v byte) Battery {
	level := int(v & 0x0F)
	b := Battery{Cable: v&0x10 != 0}
	switch {
	case level < 10:
		b.Percent = level*10 + 5
	case !b.Cable || level == 10:
		b.Percent = 100
	case level == 11:
		b.Percent, b.Full = 100, true
	default:
		b.Fault = true
	}
	return b
}

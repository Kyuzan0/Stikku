package gamepad

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"testing"
)

// common fills the part of a report both transports share.
func common(d []byte) {
	copy(d, []byte{10, 20, 200, 250, 0x20 | 1, 0x01 | 0x20, 0x01 | 0x02 | 0xFC, 77, 255})
	d[29] = 0x10 | 7
	d[32] = 1
	// Finger 5 at 1919,941; the second finger is up.
	copy(d[34:], []byte{5, 0x7F, 0x07 | 0x0D<<4, 0x3A, 0x80, 0, 0, 0})
}

func usbReport() []byte {
	b := make([]byte, 64)
	b[0] = 0x01
	common(b[1:])
	return b
}

func btReport() []byte {
	b := make([]byte, 547) // as Windows pads it
	b[0] = 0x11
	common(b[3:])
	crc := crc32.ChecksumIEEE(append([]byte{0xA1}, b[:74]...))
	binary.LittleEndian.PutUint32(b[74:], crc)
	return b
}

func check(t *testing.T, s State) {
	t.Helper()
	want := State{
		LX: 10, LY: 20, RX: 200, RY: 250, L2: 77, R2: 255, Full: true,
		Buttons: Cross | L1 | Options | PS | TouchClick | Up | Right,
		Battery: Battery{Percent: 75, Cable: true},
	}
	want.Touch[0] = Touch{Active: true, ID: 5, X: 1919, Y: 941}
	if s != want {
		t.Errorf("got  %+v\nwant %+v", s, want)
	}
}

func TestParseUSB(t *testing.T) {
	s, err := Parse(USB, usbReport())
	if err != nil {
		t.Fatal(err)
	}
	check(t, s)
}

func TestParseBluetooth(t *testing.T) {
	b := btReport()
	s, err := Parse(Bluetooth, b)
	if err != nil {
		t.Fatal(err)
	}
	check(t, s)
	b[5] ^= 1
	if _, err := Parse(Bluetooth, b); !errors.Is(err, ErrCRC) {
		t.Errorf("corrupt report: %v", err)
	}
}

func TestParseBluetoothBasic(t *testing.T) {
	b := make([]byte, 547)
	b[0] = 0x01
	copy(b[1:], []byte{128, 128, 128, 128, 0x08, 0, 0, 0, 0})
	s, err := Parse(Bluetooth, b)
	if err != nil || s.Full || s.Buttons != 0 {
		t.Errorf("%+v, %v", s, err)
	}
}

func TestEveryButton(t *testing.T) {
	for i, c := range []struct {
		at   int
		v    byte
		want Button
	}{
		{5, 0x18, Square}, {5, 0x28, Cross}, {5, 0x48, Circle}, {5, 0x88, Triangle},
		{5, 0, Up}, {5, 2, Right}, {5, 4, Down}, {5, 6, Left}, {5, 7, Left | Up},
		{6, 1, L1}, {6, 2, R1}, {6, 4, L2}, {6, 8, R2},
		{6, 0x10, Share}, {6, 0x20, Options}, {6, 0x40, L3}, {6, 0x80, R3},
		{7, 1, PS}, {7, 2, TouchClick}, {7, 0xFC, 0},
	} {
		b := make([]byte, 64)
		b[0], b[5] = 1, 8
		b[c.at] = c.v
		if s, err := Parse(USB, b); err != nil || s.Buttons != c.want {
			t.Errorf("%d: %v, %v; want %v", i, s.Buttons, err, c.want)
		}
	}
}

func TestBattery(t *testing.T) {
	for v, want := range map[byte]Battery{
		0x00: {Percent: 5}, 0x08: {Percent: 85}, 0x0B: {Percent: 100},
		0x1A: {Percent: 100, Cable: true}, 0x1B: {Percent: 100, Cable: true, Full: true},
		0x1F: {Cable: true, Fault: true},
	} {
		if got := parseBattery(v); got != want {
			t.Errorf("%#x: %+v, want %+v", v, got, want)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add(false, usbReport())
	f.Add(true, btReport())
	f.Fuzz(func(t *testing.T, bt bool, b []byte) {
		tr := USB
		if bt {
			tr = Bluetooth
		}
		Parse(tr, b) // must not panic
	})
}

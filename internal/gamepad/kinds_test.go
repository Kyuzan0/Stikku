package gamepad

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"testing"
	"time"
)

func dualSenseReport() []byte {
	b := make([]byte, 64)
	b[0] = 0x01
	copy(b[1:], []byte{10, 20, 30, 40, 50, 60, 7, 0x20 | 2, 0x11, 0x02})
	binary.LittleEndian.PutUint16(b[1+21:], 8192)
	copy(b[1+32:], []byte{0x05, 0x7F, 0x77, 0x43}) // 1919, 1079
	b[1+36] = 0x80
	b[1+52] = 0x17
	return b
}

func TestDualSense(t *testing.T) {
	usb := dualSenseReport()
	s, err := parseDualSense(USB, usb)
	if err != nil {
		t.Fatal(err)
	}
	want := State{LX: 10, LY: 20, RX: 30, RY: 40, L2: 50, R2: 60, Full: true,
		Buttons: Cross | Right | L1 | Share | TouchClick, Motion: [3]int16{8192},
		Battery: Battery{Percent: 75, Cable: true}}
	want.Touch[0] = Touch{Active: true, ID: 5, X: 1919, Y: 941}
	s.Touch[1] = Touch{}
	if s != want {
		t.Errorf("got  %+v\nwant %+v", s, want)
	}
	// Over Bluetooth the same comes one byte later and with a checksum.
	bt := make([]byte, 78)
	bt[0] = 0x31
	copy(bt[2:], usb[1:])
	if _, err := parseDualSense(Bluetooth, bt); err != ErrCRC {
		t.Errorf("no checksum: %v", err)
	}
	crc := crc32.ChecksumIEEE(append([]byte{0xA1}, bt[:74]...))
	binary.LittleEndian.PutUint32(bt[74:], crc)
	b, err := parseDualSense(Bluetooth, bt)
	b.Touch[1] = Touch{}
	if err != nil || b != want {
		t.Errorf("Bluetooth: %+v, %v", b, err)
	}
	for _, short := range [][]byte{nil, usb[:40], usb[:1]} {
		if _, err := parseDualSense(USB, short); err == nil {
			t.Errorf("USB: %d bytes accepted", len(short))
		}
	}
	for _, short := range [][]byte{nil, usb[:5], bt[:60], {0x31}} {
		if _, err := parseDualSense(Bluetooth, short); err == nil {
			t.Errorf("Bluetooth: %d bytes accepted", len(short))
		}
	}
}

func TestDualSenseOutput(t *testing.T) {
	o := Output{R: 1, G: 2, B: 3, Weak: 4, Strong: 5}
	u := o.dualSense(USB, 9, false)
	if len(u) != 63 || !bytes.Equal(u[:5], []byte{0x02, 0x03, 0x04, 4, 5}) || !bytes.Equal(u[45:48], []byte{1, 2, 3}) {
		t.Errorf("USB % x", u)
	}
	b := o.dualSense(Bluetooth, 9, true)
	if len(b) != 78 || !bytes.Equal(b[:7], []byte{0x31, 0x90, 0x10, 0x02, 0x04, 4, 5}) || b[3+38] != 0x04 || !bytes.Equal(b[47:50], []byte{1, 2, 3}) {
		t.Errorf("Bluetooth % x", b)
	}
	if crc := crc32.ChecksumIEEE(append([]byte{0xA2}, b[:74]...)); crc != binary.LittleEndian.Uint32(b[74:]) {
		t.Error("wrong checksum")
	}
	fw := make([]byte, 64)
	fw[44], fw[45] = 20, 2
	old := newVibration("054c:0ce6", fw)
	fw[44] = 21
	if old || !newVibration("054c:0ce6", fw) || !newVibration(edge, nil) || newVibration("054c:0ce6", nil) {
		t.Error("wrong vibration for the firmware")
	}
}

// fakeSwitch answers as a Switch Pro Controller does.
type fakeSwitch struct {
	t       *testing.T
	usb     bool
	silent  bool
	mode    byte
	sent    [][]byte
	replies [][]byte
	closed  bool
}

func (f *fakeSwitch) close() { f.closed = true }

func (f *fakeSwitch) receive(_ context.Context, timeout time.Duration) ([]byte, error) {
	if len(f.replies) == 0 {
		return nil, errDisconnected
	}
	r := f.replies[0]
	f.replies = f.replies[1:]
	return r, nil
}

func (f *fakeSwitch) send(_ context.Context, b []byte) error {
	f.sent = append(f.sent, bytes.Clone(b))
	if f.silent {
		return nil
	}
	r := make([]byte, 64)
	if b[0] == 0x80 {
		if !f.usb {
			f.t.Error("a USB handshake over Bluetooth")
		}
		if b[1] != 4 {
			r[0], r[1] = 0x81, b[1]
			f.replies = append(f.replies, r)
		}
		return nil
	}
	if b[0] != 0x01 {
		return nil
	}
	// Other reports come in between.
	f.replies = append(f.replies, append([]byte{0x3F}, make([]byte, 20)...))
	r[0], r[13], r[14] = 0x21, 0x80, b[10]
	switch b[10] {
	case 0x02:
		copy(r[15:], []byte{4, 0x21, 3, 2, 0x98, 0xB6, 0xE9, 1, 2, 3})
	case 0x03:
		f.mode = b[11]
	case 0x10:
		copy(r[15:], b[11:16])
		switch at := binary.LittleEndian.Uint16(b[11:]); at {
		case 0x8010, 0x603D, 0x8012: // no magic; the factory's
			if at == 0x603D {
				copy(r[20:], []byte{0xE8, 0x83, 0x3E, 0xD0, 0x07, 0x7D, 0xE8, 0x83, 0x3E})
			} // 1000, 1000 above; 2000, 2000; 1000, 1000 below
		case 0x801B:
			r[20], r[21] = 0xB2, 0xA1
		case 0x801D: // center 1600, 1600; below 800, 800; above 1200, 1200
			copy(r[20:], []byte{0x40, 0x06, 0x64, 0x20, 0x03, 0x32, 0xB0, 0x04, 0x4B})
		default:
			f.t.Errorf("reads flash at %#x", at)
		}
	}
	f.replies = append(f.replies, r)
	return nil
}

func TestSwitchPro(t *testing.T) {
	for _, usb := range []bool{true, false} {
		f := &fakeSwitch{t: t, usb: usb}
		id := info{kind: SwitchPro, transport: Bluetooth, address: 0x77}
		if usb {
			id = info{kind: SwitchPro}
		}
		l, err := openSwitch(f, id)
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]uint64{true: 0x98B6E9010203, false: 0x77}[usb]; l.info().address != want {
			t.Errorf("address %x", l.info().address)
		}
		p := l.(*switchPro)
		if f.mode != 0x30 || p.left != [2]axis{{1000, 2000, 3000}, {1000, 2000, 3000}} || p.right != [2]axis{{800, 1600, 2800}, {800, 1600, 2800}} {
			t.Errorf("mode %#x, left %v, right %v", f.mode, p.left, p.right)
		}
		// A, L, ZR, minus; the left stick full right and up, the right at rest.
		f.replies = [][]byte{{0x30, 0, 0x90, 0x88, 0x01, 0x40, 0xB8, 0x8B, 0xBB, 0x40, 0x06, 0x64, 0, 0, 0}}
		s, err := l.read(context.Background())
		want := State{LX: 255, LY: 1, RX: 128, RY: 128, R2: 255, Full: true, Buttons: Circle | R2 | Share | L1,
			Battery: Battery{Percent: 100, Cable: true}}
		if err != nil || s != want {
			t.Errorf("got  %+v, %v\nwant %+v", s, err, want)
		}
		if err := l.write(context.Background(), Output{Strong: 255}); err != nil {
			t.Fatal(err)
		}
		if b := f.sent[len(f.sent)-1]; b[0] != 0x10 || !bytes.Equal(b[2:], []byte{0x00, 0xC9, 0x40, 0x72, 0x00, 0x01, 0x40, 0x40}) {
			t.Errorf("motors % x", b)
		}
	}
	f := &fakeSwitch{t: t, silent: true, usb: true}
	if _, err := openSwitch(f, info{}); err == nil || !f.closed {
		t.Error("a silent one is opened, or left open")
	}
}

func TestXInputState(t *testing.T) {
	s := parseXInput(xstate{Buttons: 0x9001 | 0x0200, LT: 255, RT: 10, LX: -32768, LY: 32767})
	want := State{LX: 0, LY: 0, RX: 128, RY: 127, L2: 255, R2: 10, Full: true, Buttons: Cross | Triangle | Up | R1 | L2}
	if s != want {
		t.Errorf("got  %+v\nwant %+v", s, want)
	}
	if b := xbattery(1, 3); !b.Unknown {
		t.Errorf("wired: %+v", b)
	}
	if b := xbattery(2, 0); b != (Battery{Percent: 5}) {
		t.Errorf("empty: %+v", b)
	}
}

func TestUnclaimed(t *testing.T) {
	a := `\\?\HID#VID_045E&PID_02EA&IG_00#a&1&0&0000#{x}`
	b := `\\?\HID#VID_045E&PID_0B12&IG_00#b&1&0&0000#{x}`
	key := `\\?\HID#VID_1C4F&PID_008F&MI_00#8&1&0&0000#{x}`
	if got := unclaimed([]string{key, a}, nil); got != instanceOf(a) {
		t.Errorf("one: %q", got)
	}
	if got := unclaimed([]string{a, b}, nil); got != "" {
		t.Errorf("guessed %q", got)
	}
	if got := unclaimed([]string{a, b}, []string{instanceOf(a)}); got != instanceOf(b) {
		t.Errorf("second: %q", got)
	}
}

// Every button has a name on every kind.
func TestLabels(t *testing.T) {
	for k := DualShock4; k <= Xbox; k++ {
		for i := range labels[k] {
			if k.Label(i) == "" {
				t.Errorf("%v has no name for %d", k, i)
			}
		}
	}
	if got := SwitchPro.Pressed(Cross | L2); got != "B, ZL" {
		t.Error(got)
	}
}

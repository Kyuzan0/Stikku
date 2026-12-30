package gamepad

import (
	"encoding/binary"
	"hash/crc32"
	"testing"
)

func TestOutputReport(t *testing.T) {
	o := Output{R: 1, G: 2, B: 3, Weak: 4, Strong: 5}
	u := o.report(USB)
	if len(u) != 32 || u[0] != 5 || u[1] != 7 || u[4] != 4 || u[5] != 5 || u[6] != 1 || u[7] != 2 || u[8] != 3 {
		t.Errorf("USB % x", u)
	}
	b := o.report(Bluetooth)
	if len(b) != 78 || b[0] != 0x11 || b[1] != 0xC4 || b[3] != 7 || b[6] != 4 || b[7] != 5 || b[8] != 1 || b[10] != 3 {
		t.Errorf("Bluetooth % x", b)
	}
	if want := crc32.ChecksumIEEE(append([]byte{0xA2}, b[:74]...)); binary.LittleEndian.Uint32(b[74:]) != want {
		t.Error("bad checksum")
	}
}

func TestInstanceOf(t *testing.T) {
	got := instanceOf(`\\?\HID#VID_054C&PID_09CC&MI_03#8&35609097&0&0000#{4d1e55b2-f16f-11cf-88cb-001111000030}`)
	if got != `HID\VID_054C&PID_09CC&MI_03\8&35609097&0&0000` {
		t.Error(got)
	}
	got = instanceOf(`\\?\hid#{00001124-0000-1000-8000-00805f9b34fb}_vid&0002054c_pid&09cc#8&1&0&0000#{4d1e55b2-f16f-11cf-88cb-001111000030}`)
	if got != `HID\{00001124-0000-1000-8000-00805F9B34FB}_VID&0002054C_PID&09CC\8&1&0&0000` {
		t.Error(got)
	}
}

func TestParseAddress(t *testing.T) {
	for s, want := range map[string]uint64{
		"a1b2c3d4e5f6": 0xA1B2C3D4E5F6, "": 0, "a1b2": 0, "zzzzzzzzzzzz": 0,
	} {
		if got := parseAddress(s); got != want {
			t.Errorf("%q: %x", s, got)
		}
	}
	if Disconnect(0) == nil {
		t.Error("disconnected nothing")
	}
}

func TestInterval(t *testing.T) {
	if a, b := (Output{}).report(Bluetooth)[1], (Output{Save: true}).report(Bluetooth)[1]; a != 0xC4 || b != 0xCA {
		t.Errorf("%#x, saving %#x", a, b)
	}
}

// Every output ends the blinking of pairing.
func TestStopsBlinking(t *testing.T) {
	for transport, at := range map[Transport]int{USB: 1, Bluetooth: 3} {
		b := Output{R: 1}.report(transport)
		if b[at]&0x04 == 0 || b[at+8] != 0 || b[at+9] != 0 {
			t.Errorf("%v: % x", transport, b[:at+10])
		}
	}
}

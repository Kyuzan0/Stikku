package vigem

import (
	"bytes"
	"testing"
	"time"
	"unsafe"

	"stikku/internal/pad"

	"golang.org/x/sys/windows"
)

func TestProtocol(t *testing.T) {
	for got, want := range map[uint32]uint32{
		ioctlPlugin: 0x2AA004, ioctlUnplug: 0x2AA008, ioctlVersion: 0x2AA00C, ioctlReady: 0x2AA010,
		ioctlNotification: 0x2AE804, ioctlSubmit: 0x2AA808, ioctlUserIndex: 0x2AE81C,
	} {
		if got != want {
			t.Errorf("code %#x, want %#x", got, want)
		}
	}
	if b := pluginMessage(3); !bytes.Equal(b, []byte{16, 0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0, 0x5E, 4, 0x8E, 2}) {
		t.Errorf("% x", b)
	}
	b := submitMessage(1, pad.Report{Buttons: 0x1234, LT: 5, RT: 6, LX: -1, LY: 1, RX: 2, RY: -32767})
	if !bytes.Equal(b, []byte{20, 0, 0, 0, 1, 0, 0, 0, 0x34, 0x12, 5, 6, 0xFF, 0xFF, 1, 0, 2, 0, 1, 0x80}) {
		t.Errorf("% x", b)
	}
}

// With the driver installed, what is submitted must reach XInput, which is
// what games read, and vibration must come back.
func TestThroughXInput(t *testing.T) {
	if !Installed() {
		t.Skip("ViGEmBus is not installed")
	}
	motors := make(chan [2]uint8, 16)
	p, err := Plug(func(s, w uint8) { motors <- [2]uint8{s, w} })
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	index := -1
	for range 30 {
		if index, err = p.UserIndex(); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	x := windows.NewLazySystemDLL("xinput1_4.dll")
	get, set := x.NewProc("XInputGetState"), x.NewProc("XInputSetState")
	want := pad.Report{Buttons: 0x1101, LT: 7, RT: 250, LX: -32767, LY: 32767, RX: 1234, RY: -4321}
	var got struct {
		Packet uint32
		Pad    pad.Report
	}
	for range 30 {
		if err := p.Submit(want); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
		if get.Call(uintptr(index), uintptr(unsafe.Pointer(&got))); got.Pad == want {
			break
		}
	}
	if got.Pad != want {
		t.Errorf("XInput slot %d reads %+v, want %+v", index, got.Pad, want)
	}
	speeds := [2]uint16{0x8000, 0xFFFF}
	set.Call(uintptr(index), uintptr(unsafe.Pointer(&speeds)))
	deadline := time.After(3 * time.Second)
	for {
		select {
		case m := <-motors:
			if m == [2]uint8{0x80, 0xFF} {
				return
			}
		case <-deadline:
			t.Fatal("no vibration came back")
		}
	}
}

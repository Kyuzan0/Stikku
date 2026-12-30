package gamepad

import (
	"context"
	"testing"
	"time"
	"unsafe"
)

func TestKindOf(t *testing.T) {
	const none = Kind(99)
	const end = `#{4d1e55b2-f16f-11cf-88cb-001111000030}`
	const bt = `\\?\hid#{00001124-0000-1000-8000-00805f9b34fb}_vid&0002`
	for p, want := range map[string]Kind{
		`\\?\HID#VID_054C&PID_09CC&MI_03#a&22c692c7&0&0000` + end: DualShock4,
		bt + `054c_pid&05c4#8&1&0&0000` + end:                     DualShock4,
		`\\?\HID#VID_054C&PID_0CE6&MI_03#a&1&0&0000` + end:        DualSense,
		bt + `054c_pid&0df2#8&1&0&0000` + end:                     DualSense,
		bt + `057e_pid&2009#8&1&0&0000` + end:                     SwitchPro,
		`\\?\HID#VID_1C4F&PID_008F&MI_00#8&1999e495&0&0000` + end: none,
		`\\?\HID#VID_045E&PID_028E&IG_00#a&1&0&0000` + end:        none,
	} {
		got, ok := kindOf(p)
		if ok != (want != none) || ok && got != want {
			t.Errorf("kindOf(%s) = %v, %v", p, got, ok)
		}
	}
	if overBluetooth(`\\?\HID#VID_054C&PID_09CC&MI_03#a`) || !overBluetooth(bt) {
		t.Error("wrong transport")
	}
}

func TestCapsSize(t *testing.T) {
	if n := unsafe.Sizeof(hidpCaps{}); n != 64 {
		t.Errorf("HIDP_CAPS is %d bytes, want 64", n)
	}
}

// Listing works on this machine, and Run stops when asked.
func TestMonitorStops(t *testing.T) {
	paths, err := find()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d controllers present", len(paths))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m := NewMonitor()
	go func() { m.Run(ctx); close(done) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop")
	}
}

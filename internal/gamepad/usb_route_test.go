package gamepad

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"
)

func TestRouteUSBIsolation(t *testing.T) {
	m := NewMonitor()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	c := &audioConnection{id: "usb", usbInstance: "device", pending: make(chan audioRequest, 1), done: make(chan struct{})}
	m.slots[1].audio.Store(c)
	m.slots[0].audio.Store(&audioConnection{id: "bt"})
	if m.RouteUSB(ctx, 0, "bt", "device", true) == nil || m.RouteUSB(ctx, 1, "other", "device", true) == nil || m.RouteUSB(ctx, 1, "usb", "other", true) == nil || len(c.pending) != 0 {
		t.Fatal("wrong device accepted")
	}
	for _, route := range []byte{3, 0} {
		done := make(chan error, 1)
		go func() { done <- m.RouteUSB(ctx, 1, "usb", "device", route == 3) }()
		select {
		case r := <-c.pending:
			if !bytes.Equal(r.report, []byte{0xe0, 0, route}) {
				t.Fatal(r.report)
			}
			r.result <- nil
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if b := usbSpeakerReport(60); b[22] != 60 || b[1] != 0x80 {
		t.Fatal(b)
	}
	if b := usbSpeakerReport(255); b[22] != 79 || b[1] != 0x80 {
		t.Fatal(b)
	}
	if b := usbVolume(); b[1] != 0x80 || b[22] != 20 || b[23] != 0x85 {
		t.Fatal(b)
	}
}

func TestLiveUSBRoute(t *testing.T) {
	if os.Getenv("STIKKU_TEST_USB_ROUTE") != "1" {
		t.Skip("requires one USB DS4 V2")
	}
	paths, err := find()
	if err != nil {
		t.Fatal(err)
	}
	var selected string
	for _, p := range paths {
		if !overBluetooth(p) && product(p) == "054c:09cc" {
			if selected != "" {
				t.Fatal("ambiguous USB device")
			}
			selected = p
		}
	}
	if selected == "" {
		t.Fatal("USB DS4 missing")
	}
	d, err := openHID(selected)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	m := NewMonitor()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); m.follow(ctx, d, 1) }()
	defer func() { cancel(); <-done }()
	for !m.Latest().Players[1].USBRouting() {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(20 * time.Millisecond)
	}
	n := m.Latest().Players[1]
	for _, speaker := range []bool{true, false} {
		if err := m.RouteUSB(ctx, 1, n.ID(), n.Instance, speaker); err != nil {
			t.Fatal(err)
		}
		time.Sleep(150 * time.Millisecond)
		if m.Latest().Players[1].USBSpeaker != speaker {
			t.Fatal("snapshot mismatch")
		}
		t.Log("speaker", speaker)
		if speaker {
			time.Sleep(2 * time.Second)
		}
	}
}

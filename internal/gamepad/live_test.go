package gamepad

import (
	"context"
	"os"
	"testing"
	"time"
)

// STIKKU_LIVE=1 tries the light bar and motors of the controller connected: it
// shows green and shakes briefly, then blue. Close Stikku first.
func TestLive(t *testing.T) {
	if os.Getenv("STIKKU_LIVE") == "" {
		t.Skip("STIKKU_LIVE is not set")
	}
	m := NewMonitor()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for range 50 {
		if m.Latest().Count() > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	check := func(what string) {
		t.Helper()
		n := m.Latest().Players[0]
		t.Logf("%s: connected %v, %v, full %v, battery %+v, rate %d, output error %q",
			what, n.Connected, n.Transport, n.State.Full, n.State.Battery, n.Rate, n.OutputErr)
		if !n.Connected || n.OutputErr != "" {
			t.Error(what, "failed")
		}
	}
	check("found")
	m.SetOutput(0, Output{G: 255, Strong: 160, Weak: 160})
	time.Sleep(600 * time.Millisecond)
	check("green and shaking")
	m.SetOutput(0, Output{B: 255})
	time.Sleep(1500 * time.Millisecond)
	check("blue and still")
}

// STIKKU_LIVE_DISCONNECT=1 disconnects the controller connected by Bluetooth.
func TestLiveDisconnect(t *testing.T) {
	if os.Getenv("STIKKU_LIVE_DISCONNECT") == "" {
		t.Skip("STIKKU_LIVE_DISCONNECT is not set")
	}
	m := NewMonitor()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	wait := func(connected bool) bool {
		for range 60 {
			if (m.Latest().Count() > 0) == connected {
				return true
			}
			time.Sleep(100 * time.Millisecond)
		}
		return false
	}
	if !wait(true) || m.Latest().Players[0].Transport != Bluetooth {
		t.Skip("no controller connected by Bluetooth")
	}
	if m.Latest().Players[0].Address == 0 {
		t.Fatal("no address")
	}
	begun := time.Now()
	if err := Disconnect(m.Latest().Players[0].Address); err != nil {
		t.Fatal(err)
	}
	if !wait(false) {
		t.Fatal("still connected")
	}
	t.Logf("gone after %v", time.Since(begun))
	time.Sleep(3 * time.Second)
	if m.Latest().Count() > 0 {
		t.Error("it came back by itself")
	}
}

// STIKKU_LIVE_RATE=1 measures reports over Bluetooth for several intervals.
func TestLiveRate(t *testing.T) {
	if os.Getenv("STIKKU_LIVE_RATE") == "" {
		t.Skip("STIKKU_LIVE_RATE is not set")
	}
	paths, _ := find()
	for _, p := range paths {
		d, err := openHID(p)
		if err != nil {
			t.Fatal(err)
		}
		defer d.close()
		if d.id.transport != Bluetooth {
			t.Skip("connected by USB")
		}
		for _, ms := range []byte{interval, 1, saveInterval, 20, 40, interval} {
			b := Output{B: 40}.report(Bluetooth)
			b[1] = 0xC0 | ms
			seal(b)
			if len(b) < d.outLen {
				b = append(b, make([]byte, d.outLen-len(b))...)
			}
			begun := time.Now()
			_, err := d.out.Write(context.Background(), b, time.Second)
			took := time.Since(begun)
			ctx, stop := context.WithTimeout(context.Background(), 4*time.Second)
			n, last, gap := 0, time.Now(), time.Duration(0)
			for {
				if _, err := d.read(ctx); err != nil {
					break
				}
				gap, last = max(gap, time.Since(last)), time.Now()
				n++
			}
			stop()
			t.Logf("asked %2d ms: %4d/s, longest gap %v, write %v (%v)", ms, n/4, gap.Round(time.Millisecond), took.Round(10*time.Microsecond), err)
		}
	}
}

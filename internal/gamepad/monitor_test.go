package gamepad

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// hub is a set of pretend controllers by path.
type hub struct {
	mu    sync.Mutex
	paths []string
	links map[string]*fakeLink
	opens int
	asks  int
	log   []Output
	outs  map[string]Output
}

type fakeLink struct {
	h             *hub
	path          string
	address       uint64
	gone          chan struct{}
	deaf          int // requests for full reports to miss, over Bluetooth
	ds4BT         bool
	writeFailures int
}

func (l *fakeLink) info() info {
	in := info{address: l.address, instance: l.path}
	if l.short() || l.ds4BT {
		in.transport = Bluetooth
	}
	if l.ds4BT {
		in.kind = DualShock4
	}
	return in
}
func (l *fakeLink) short() bool { l.h.mu.Lock(); defer l.h.mu.Unlock(); return l.deaf > 0 }
func (l *fakeLink) askFull()    { l.h.mu.Lock(); l.h.asks++; l.h.mu.Unlock() }
func (l *fakeLink) close()      {}
func (l *fakeLink) read(ctx context.Context) (State, error) {
	select {
	case <-ctx.Done():
		return State{}, ctx.Err()
	case <-l.gone:
		return State{}, errors.New("gone")
	case <-time.After(2 * time.Millisecond):
		if l.short() {
			return Parse(Bluetooth, []byte{1, 128, 128, 128, 128, 8, 0, 0, 0, 0})
		}
		return Parse(USB, usbReport())
	}
}
func (l *fakeLink) write(_ context.Context, o Output) error {
	l.h.mu.Lock()
	defer l.h.mu.Unlock()
	if l.writeFailures > 0 {
		l.writeFailures--
		return errors.New("Bluetooth output is not ready")
	}
	l.h.outs[l.path] = o
	l.h.log = append(l.h.log, o)
	return nil
}

func (h *hub) plug(path string, address uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.paths = append(h.paths, path)
	h.links[path] = &fakeLink{h: h, path: path, address: address, gone: make(chan struct{})}
}

func (h *hub) pull(path string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, p := range h.paths {
		if p == path {
			h.paths = append(h.paths[:i:i], h.paths[i+1:]...)
			break
		}
	}
	close(h.links[path].gone)
}

// rig scans by hand, as Run does every second.
func rig(t *testing.T) (*hub, *Monitor, func() string) {
	h := &hub{links: map[string]*fakeLink{}, outs: map[string]Output{}}
	m := NewMonitor()
	m.find = func() ([]string, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		return append([]string(nil), h.paths...), nil
	}
	m.open = func(p string) (link, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.opens++
		return h.links[p], nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	known := map[string]string{}
	t.Cleanup(func() { cancel(); wg.Wait() })
	return h, m, func() string { return m.scan(ctx, &wg, known) }
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no", what)
}

func TestPlayersKeepTheirPlace(t *testing.T) {
	h, m, scan := rig(t)
	h.plug("a", 1)
	h.plug("b", 2)
	scan()
	at := func(i int) uint64 { return m.Latest().Players[i].Address }
	until(t, "two players", func() bool { return at(0) == 1 && at(1) == 2 })

	m.SetOutput(0, Output{R: 9})
	m.SetOutput(1, Output{G: 9})
	until(t, "own outputs", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.outs["a"] == Output{R: 9} && h.outs["b"] == Output{G: 9}
	})

	// Player 1 drops, a newcomer joins, and player 1 returns to its place.
	h.pull("a")
	until(t, "player 1 gone", func() bool { return !m.Latest().Players[0].Connected && !m.following("a", "") })
	h.plug("c", 3)
	scan()
	until(t, "newcomer third", func() bool { return at(2) == 3 && at(1) == 2 })
	h.plug("a2", 1) // on another port
	scan()
	until(t, "player 1 back", func() bool { return at(0) == 1 })
	if n := m.Latest().Count(); n != 3 {
		t.Errorf("%d connected", n)
	}
}

// One controller on both the cable and Bluetooth is one player.
func TestSameControllerTwice(t *testing.T) {
	h, m, scan := rig(t)
	h.plug("bt", 7)
	scan()
	until(t, "player", func() bool { return m.Latest().Count() == 1 })
	h.plug("usb", 7)
	for range 5 {
		scan()
	}
	if h.opens != 2 || m.Latest().Count() != 1 {
		t.Errorf("%d opens, %d players", h.opens, m.Latest().Count())
	}
	h.pull("bt")
	until(t, "Bluetooth gone", func() bool { return !m.following("bt", "") })
	scan()
	until(t, "the cable taking over", func() bool { return m.Latest().Players[0].Connected })
}

func TestTooMany(t *testing.T) {
	h, m, scan := rig(t)
	for i, p := range []string{"a", "b", "c", "d", "e"} {
		h.plug(p, uint64(i+1))
	}
	if scan() == "" {
		t.Error("the fifth controller is ignored in silence")
	}
	until(t, "four players", func() bool { return m.Latest().Count() == 4 })
	h.pull("b")
	until(t, "a free place", func() bool { return !m.full() })
	if p := scan(); p != "" {
		t.Error(p)
	}
	until(t, "the fifth in second place", func() bool { return m.Latest().Players[1].Address == 5 })
}

// Controllers that give no address are told apart by path.
func TestNoAddress(t *testing.T) {
	h, m, scan := rig(t)
	h.plug("a", 0)
	h.plug("b", 0)
	scan()
	until(t, "two players", func() bool { return m.Latest().Count() == 2 })
}

// A controller that keeps sending short reports is asked again, about once
// a second, as the request made on opening can be missed.
func TestAsksForFullReports(t *testing.T) {
	h, m, scan := rig(t)
	h.plug("a", 1)
	h.links["a"].deaf = 1
	h.plug("b", 2) // sends full reports: never asked
	scan()
	time.Sleep(2500 * time.Millisecond)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.asks != 2 {
		t.Errorf("asked %d times in 2.5 s", h.asks)
	}
	if s := m.Latest().Players[0]; !s.Connected || s.State.Full {
		t.Errorf("%+v", s)
	}
}

func TestPulse(t *testing.T) {
	last := time.Duration(0)
	for _, l := range []uint8{1, 64, 128, 200, 255} {
		if on := pulse(l); on <= last {
			t.Errorf("level %d runs %v", l, on)
		} else {
			last = on
		}
	}
	// One motor pulses while the other keeps its level.
	o := Output{Strong: 40, Weak: 100, PulseWeak: true}
	f, next := o.frame(0)
	if f.Strong != 40 || f.Weak != 255 || next != pulse(100) {
		t.Errorf("%+v until %v", f, next)
	}
	if f, next = o.frame(next); f.Strong != 40 || f.Weak != 0 || next != pulsePeriod {
		t.Errorf("%+v until %v", f, next)
	}
	// Both pulse, each for as long as its own level needs.
	o = Output{Strong: 200, Weak: 20, PulseWeak: true, PulseStrong: true}
	f, next = o.frame(pulse(20))
	if f.Strong != 255 || f.Weak != 0 || next != pulse(200) {
		t.Errorf("%+v until %v", f, next)
	}
	for _, o := range []Output{{Strong: 255, PulseStrong: true}, {PulseStrong: true}, {Strong: 9}, {Strong: 9, PulseWeak: true}} {
		if _, next := o.frame(0); next != 0 {
			t.Errorf("%+v rests", o)
		}
	}

	h, m, scan := rig(t)
	h.plug("a", 1)
	m.SetOutput(0, Output{G: 7, Strong: 100, PulseStrong: true})
	scan()
	time.Sleep(400 * time.Millisecond)
	m.SetOutput(0, Output{G: 7, PulseStrong: true})
	time.Sleep(150 * time.Millisecond)
	h.mu.Lock()
	defer h.mu.Unlock()
	n := len(h.log)
	if n < 8 || n > 18 {
		t.Errorf("%d writes", n)
	}
	for i, o := range h.log[:min(n, 6)] {
		if want := uint8(255 * (1 - i%2)); o.Strong != want || o.G != 7 || o.Weak != 0 {
			t.Errorf("write %d: %+v", i, o)
		}
	}
	if h.log[n-1].Strong != 0 {
		t.Error("the motor is left running")
	}
}

func TestDS4BluetoothRetriesSteadyLight(t *testing.T) {
	h, m, scan := rig(t)
	h.plug("bt-ds4", 9)
	h.links["bt-ds4"].ds4BT = true
	h.links["bt-ds4"].writeFailures = 1
	color := Output{R: 40, G: 60, B: 90}
	scan()
	until(t, "DS4 input before choosing a profile", func() bool {
		return m.Latest().Players[0].Connected
	})
	m.SetOutput(0, color)
	m.SetOutput(0, color) // an identical profile must not generate another wake

	until(t, "DS4 input while its output is failing", func() bool {
		n := m.Latest().Players[0]
		return n.Connected && n.State.Full && n.OutputErr == "Bluetooth output is not ready"
	})
	until(t, "DS4 profile reaches the controller and output error clears", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		n := m.Latest().Players[0]
		return n.Connected && n.OutputErr == "" && h.outs["bt-ds4"] == color
	})
}

package engine

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"stikku/internal/config"
	"stikku/internal/gamepad"
	"stikku/internal/pad"
	"stikku/internal/vigem"
)

type world struct {
	mu     sync.Mutex
	view   gamepad.View
	out    [gamepad.MaxPlayers]gamepad.Output
	pads   []*vpad // in the order plugged
	plug   error
	submit error
	hidden []string
	cut    []uint64
}

type vpad struct {
	w      *world
	sent   []pad.Report
	open   bool
	rumble func(s, w uint8)
}

func (p *vpad) Submit(r pad.Report) error {
	p.w.mu.Lock()
	defer p.w.mu.Unlock()
	p.sent = append(p.sent, r)
	return p.w.submit
}
func (p *vpad) Close() {
	p.rumble(9, 9) // the driver may still call it: this must not deadlock
	p.w.mu.Lock()
	p.open = false
	p.w.mu.Unlock()
}
func (w *world) open() (n int) {
	for _, p := range w.pads {
		if p.open {
			n++
		}
	}
	return n
}
func (w *world) Set(i []string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hidden = slices.Clone(i)
	return nil
}
func (w *world) Hidden() int { w.mu.Lock(); defer w.mu.Unlock(); return len(w.hidden) }

func start(t *testing.T, w *world) (*Engine, func()) {
	e := New(Deps{
		Latest:    func() gamepad.View { w.mu.Lock(); defer w.mu.Unlock(); return w.view },
		SetOutput: func(i int, o gamepad.Output) { w.mu.Lock(); w.out[i] = o; w.mu.Unlock() },
		Plug: func(r func(s, w uint8)) (VirtualPad, error) {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.plug != nil {
				return nil, w.plug
			}
			p := &vpad{w: w, open: true, rumble: r}
			w.pads = append(w.pads, p)
			return p, nil
		},
		Hider: w, NoHider: errors.New("no hider"),
		Disconnect: func(a uint64) error { w.mu.Lock(); w.cut = append(w.cut, a); w.mu.Unlock(); return nil },
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	return e, func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Run did not stop")
		}
	}
}

func (w *world) wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 150 {
		w.mu.Lock()
		done := ok()
		w.mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no", what)
}

func settings(emulate, hide bool) config.Config {
	c := config.Default()
	c.Emulate, c.Hide = emulate, hide
	c.Current().Rumble = 0.25 // an eighth of the level, for motors that do not pulse
	return c
}

func connected(instances ...string) (v gamepad.View) {
	for i, s := range instances {
		if s != "" {
			v.Players[i] = gamepad.Snapshot{Connected: true, Instance: s}
		}
	}
	return v
}

// Two play together: buttons and rumble reach only their own player.
func TestTwoPlayers(t *testing.T) {
	w := &world{view: connected("X", "Y")}
	e, stop := start(t, w)
	e.Apply(settings(true, true))
	w.wait(t, "pads", func() bool { return w.open() == 2 && slices.Equal(w.hidden, []string{"X", "Y"}) })

	s := gamepad.State{LX: 128, LY: 128, RX: 128, RY: 128, Buttons: gamepad.Cross}
	e.OnState(1, s)
	e.OnState(1, s) // unchanged: not sent again
	e.OnLost(1)
	w.mu.Lock()
	if got := w.pads[1].sent; !slices.Equal(got, []pad.Report{{Buttons: 0x1000}, {}}) {
		t.Errorf("player 2 sent %+v", got)
	}
	if len(w.pads[0].sent) != 0 {
		t.Errorf("player 1 sent %+v", w.pads[0].sent)
	}
	if w.out[0].B != 255 || w.out[1] != (gamepad.Output{R: 255}) {
		t.Errorf("lights %+v", w.out)
	}
	w.mu.Unlock()

	w.pads[1].rumble(200, 100)
	w.wait(t, "own weaker rumble", func() bool {
		return w.out[1].Strong == 25 && w.out[1].Weak == 13 && w.out[0].Strong == 0
	})

	// A short drop keeps the virtual controller, and the other's too.
	w.mu.Lock()
	w.view = connected("X")
	w.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	w.wait(t, "pads during a drop", func() bool { return w.open() == 2 && len(w.pads) == 2 })

	stop()
	if w.open() != 0 || len(w.hidden) != 0 || w.out[1].Strong != 0 || w.out[1].Weak != 0 {
		t.Errorf("left open %d, hidden %q, output %+v", w.open(), w.hidden, w.out)
	}
}

// Each controller has its own settings, which follow it to another place.
func TestOwnSettings(t *testing.T) {
	w := &world{view: connected("X", "Y")}
	e, stop := start(t, w)
	defer stop()
	c := settings(true, false)
	p := c.Settings("Y", 1)
	p.Color, p.Brightness, p.Rumble, p.Map[1], p.Pulse = [3]uint8{0, 200, 0}, 0.5, 0.1, "Y", true
	c.SetSettings("Y", p)
	e.Apply(c)
	w.wait(t, "own light", func() bool {
		return w.out[1].G == 100 && w.out[1].PulseStrong && w.out[0].B == 255 && !w.out[0].PulseStrong && w.open() == 2
	})
	s := gamepad.State{LX: 128, LY: 128, RX: 128, RY: 128, Buttons: gamepad.Cross}
	e.OnState(0, s)
	e.OnState(1, s)
	w.pads[0].rumble(100, 0)
	w.pads[1].rumble(100, 0)
	w.wait(t, "own rumble and buttons", func() bool {
		return w.out[0].Strong == 13 && w.out[1].Strong == 10 &&
			w.pads[0].sent[0].Buttons == 0x1000 && w.pads[1].sent[0].Buttons == 0x8000
	})
	w.mu.Lock()
	w.view = connected("Y", "X")
	w.mu.Unlock()
	w.wait(t, "settings following", func() bool { return w.out[0].G == 100 && w.out[1].G == 0 })
}

func TestOffByDefaultAndNoDriver(t *testing.T) {
	w := &world{view: connected("X"), plug: vigem.ErrNoDriver}
	e, stop := start(t, w)
	defer stop()
	e.Apply(settings(false, true))
	time.Sleep(150 * time.Millisecond)
	if s := e.Status(); s != (Status{}) || w.Hidden() != 0 {
		t.Errorf("%+v", s)
	}
	e.Apply(settings(true, true))
	w.wait(t, "driver error", func() bool { return e.Status().NoDriver })
	if w.Hidden() != 0 {
		t.Error("hid the controller with nothing in its place")
	}
	e.Apply(settings(false, false))
	w.wait(t, "cleared error", func() bool { return e.Status() == Status{} })
}

func TestRecoversFromDriverError(t *testing.T) {
	w := &world{view: connected("X"), submit: errors.New("gone")}
	e, stop := start(t, w)
	defer stop()
	e.Apply(settings(true, false))
	w.wait(t, "pad", func() bool { return w.open() == 1 && e.Status().Emulating() == 1 })
	e.OnState(0, gamepad.State{})
	w.wait(t, "closed pad", func() bool { return w.open() == 0 && e.Status().PadError == "gone" })
}

func TestRumbleTest(t *testing.T) {
	w := &world{}
	e, stop := start(t, w)
	defer stop()
	e.Apply(settings(false, false))
	e.TestRumble(2)
	w.wait(t, "shake", func() bool { return w.out[2].Strong == 32 && w.out[0].Strong == 0 })
	w.wait(t, "rest", func() bool { return w.out[2].Strong == 0 })
}

func TestSaves(t *testing.T) {
	s := config.NewProfile("")
	saving := false
	for i, c := range []struct {
		percent int
		cable   bool
		want    bool
	}{
		{55, false, false}, {45, false, true}, {55, false, true}, // wavers
		{65, false, false}, {55, false, false}, {5, false, true}, {5, true, false}, {45, false, true},
	} {
		if saving = saves(saving, gamepad.Battery{Percent: c.percent, Cable: c.cable}, &s); saving != c.want {
			t.Errorf("step %d: %v", i, saving)
		}
	}
	s.Save = false
	if saves(true, gamepad.Battery{Percent: 5}, &s) {
		t.Error("saves although turned off")
	}
}

// Only the controller that is low is dimmed, and turned off once idle.
func TestSavingOneController(t *testing.T) {
	v := connected("X", "Y")
	for i, percent := range []int{85, 45} {
		v.Players[i].Transport, v.Players[i].Address = gamepad.Bluetooth, uint64(i+1)
		v.Players[i].State = gamepad.State{Full: true, Battery: gamepad.Battery{Percent: percent}}
	}
	w := &world{view: v}
	e, stop := start(t, w)
	defer stop()
	c := settings(true, false)
	c.Current().Rumble, c.Current().IdleMinutes = 1, 0.5/60
	e.Apply(c)
	w.wait(t, "dimmed light", func() bool {
		return w.out[1].R == 26 && w.out[1].Save && w.out[0].B == 255 && !w.out[0].Save && w.open() == 2
	})
	w.pads[1].rumble(200, 0)
	w.wait(t, "weaker rumble", func() bool { return w.out[1].Strong == 100 })
	for i := range 40 { // in use, for longer than the limit
		e.OnState(1, gamepad.State{LX: uint8(i%2) * 200})
		time.Sleep(20 * time.Millisecond)
	}
	w.mu.Lock()
	if len(w.cut) != 0 {
		t.Error("turned off while in use")
	}
	w.mu.Unlock()
	w.wait(t, "turning off", func() bool { return len(w.cut) > 0 && w.cut[0] == 2 })

	w.mu.Lock()
	w.view.Players[1].State.Battery.Cable = true
	w.mu.Unlock()
	w.wait(t, "full light on the cable", func() bool { return w.out[1].R == 255 && !w.out[1].Save })
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range w.cut {
		if a != 2 {
			t.Error("turned off a charged controller")
		}
	}
}

// A pretend controller shakes as its motors would.
func TestCalibrate(t *testing.T) {
	graded := func(l uint8) float64 { return float64(l) * 15 }
	onOff := func(l uint8) float64 { return float64(min(l, 1)) * 3000 }
	silent := func(uint8) float64 { return 0 }
	for name, c := range map[string]struct {
		strong, weak func(uint8) float64
		large, small Motor
	}{
		"stick 1": {onOff, silent, OnOff, Silent},
		"stick 2": {graded, onOff, Graded, OnOff},
		"genuine": {graded, graded, Graded, Graded},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := &world{view: connected("X")}
			e, stop := start(t, w)
			defer stop()
			e.settle = 60 * time.Millisecond
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() {
				defer close(done)
				for ctx.Err() == nil {
					w.mu.Lock()
					o := w.out[0]
					w.mu.Unlock()
					a := c.strong(o.Strong) + c.weak(o.Weak)
					// Several at once, as a short sleep may take 15 ms.
					for j := range 10 {
						e.OnState(0, gamepad.State{Full: true, Motion: [3]int16{int16(a * float64(j%2*2-1)), 0, 8000}})
					}
					time.Sleep(200 * time.Microsecond)
				}
			}()
			large, small, err := e.Calibrate(0)
			cancel()
			<-done
			if err != nil || large != c.large || small != c.small {
				t.Errorf("large %v, small %v, %v", large, small, err)
			}
			if o := w.out[0]; o.Strong != 0 || o.Weak != 0 {
				t.Error("left shaking")
			}
		})
	}
	w := &world{}
	e, stop := start(t, w)
	defer stop()
	e.settle = time.Millisecond
	if _, _, err := e.Calibrate(0); err == nil {
		t.Error("calibrated nothing")
	}
}

// A controller that games read by themselves gets no second one, also in the
// place of one that had it.
func TestNative(t *testing.T) {
	w := &world{}
	w.view.Players[0] = gamepad.Snapshot{Connected: true, Instance: "ds4"}
	w.view.Players[1] = gamepad.Snapshot{Connected: true, Kind: gamepad.Xbox, Instance: "xbox",
		State: gamepad.State{Full: true, Battery: gamepad.Battery{Percent: 5}}}
	e, stop := start(t, w)
	defer stop()
	e.Apply(settings(true, true))
	w.wait(t, "virtual controller", func() bool { return w.open() == 1 && len(w.hidden) == 1 })
	time.Sleep(3 * tick)
	if st := e.Status(); st.Pads[1] || st.Saving[1] || st.Emulating() != 1 {
		t.Errorf("%+v", st)
	}
	w.mu.Lock()
	w.view.Players[0] = gamepad.Snapshot{Connected: true, Kind: gamepad.Xbox, Instance: "other"}
	w.mu.Unlock()
	w.wait(t, "unplugging", func() bool { return w.open() == 0 && len(w.hidden) == 0 })
}

// Nothing uses the drivers while they are held, and all goes on after.
func TestHold(t *testing.T) {
	w := &world{view: connected("X")}
	e, stop := start(t, w)
	defer stop()
	on := func() bool { return w.open() == 1 && len(w.hidden) == 1 }
	e.Apply(settings(true, true))
	w.wait(t, "virtual controller", on)
	if err := e.Hold(); err != nil {
		t.Fatal(err)
	}
	e.Apply(settings(true, true)) // as a change of the settings meanwhile
	time.Sleep(3 * tick)
	w.mu.Lock()
	if w.open() != 0 || len(w.hidden) != 0 {
		t.Errorf("held, but %d plugged in, %d hidden", w.open(), len(w.hidden))
	}
	w.mu.Unlock()
	e.Release()
	w.wait(t, "going on", on)
}

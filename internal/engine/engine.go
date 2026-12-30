// Package engine joins the controllers, their virtual Xbox 360 controllers
// and the settings.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"stikku/internal/config"
	"stikku/internal/gamepad"
	"stikku/internal/pad"
	"stikku/internal/vigem"
)

// Status is what the engine does for games. It is comparable.
type Status struct {
	Pads      [gamepad.MaxPlayers]bool // players with a virtual controller
	Saving    [gamepad.MaxPlayers]bool // players whose battery is being saved
	NoDriver  bool                     // ViGEmBus is missing
	PadError  string
	Hidden    int  // controllers hidden
	NoHider   bool // HidHide is missing
	HideError string
}

// Emulating returns how many virtual controllers there are.
func (s Status) Emulating() int {
	n := 0
	for _, p := range s.Pads {
		if p {
			n++
		}
	}
	return n
}

// VirtualPad is a controller games see.
type VirtualPad interface {
	Submit(pad.Report) error
	Close()
}

// Hider hides real controllers.
type Hider interface {
	Set(instances []string) error // hides these and no others
	Hidden() int
}

// Deps are the parts the engine drives, replaced in tests.
type Deps struct {
	Latest    func() gamepad.View
	SetOutput func(player int, o gamepad.Output)
	Plug      func(rumble func(strong, weak uint8)) (VirtualPad, error)
	Hider     Hider
	NoHider   error // the error Hider gives without its driver
	// Disconnect turns off a controller on Bluetooth.
	Disconnect func(address uint64) error
}

const (
	tick = 50 * time.Millisecond
	// retry spaces attempts after an error.
	retry = 3 * time.Second

	// While saving the battery: the light bar is what a controller at rest
	// uses most on, so it is held at this brightness.
	saveBrightness = 0.1
	saveRumble     = 0.5
)

// used tells whether somebody moved something. A stick at rest wavers.
func used(a, b gamepad.State) bool {
	moved := func(x, y uint8) bool { return max(x, y)-min(x, y) > 12 }
	return a.Buttons != b.Buttons || moved(a.LX, b.LX) || moved(a.LY, b.LY) || moved(a.RX, b.RX) ||
		moved(a.RY, b.RY) || moved(a.L2, b.L2) || moved(a.R2, b.R2) || a.Touch[0].Active != b.Touch[0].Active
}

// saves tells whether to save the battery, given whether it is saved now.
// The reading rises and falls by a step of 10 % with the load, so that
// saving ends only two steps up, or on the cable.
func saves(now bool, b gamepad.Battery, s *config.Profile) bool {
	if !s.Save || b.Cable || b.Fault || b.Unknown {
		return false
	}
	limit := s.SaveBelow * 100
	if now {
		limit += 10
	}
	return float64(b.Percent) < limit
}

type player struct {
	// mu guards what turns states into reports. The rumble callback must
	// not take it: Close waits for that callback.
	mu       sync.Mutex
	settings pad.Settings
	pad      VirtualPad
	sent     pad.Report
	fresh    bool // sent is what the pad has
	padErr   error
	motion   *[][3]int16   // where to collect the accelerometer, if anywhere
	rest     gamepad.State // what input is compared with to tell activity

	outMu        sync.Mutex
	color        [3]uint8
	brightness   float64
	strength     float64
	pulse, small bool            // which motors pulse, the large and the small one
	trial        *gamepad.Output // drives the motors as they are while calibrating
	saving       bool
	strong, weak uint8 // as the game set them
	test         *time.Timer
	output       func(gamepad.Output)

	// Only Run uses these. The virtual controller is kept while the real
	// one is briefly gone, as many games do not find one that comes back.
	seen     time.Time
	instance string
	link     string // the ID connected, empty while none is

	active atomic.Int64 // when it was last used, in Unix nanoseconds
}

type Engine struct {
	held    atomic.Bool   // the drivers are to be left alone
	passes  atomic.Uint64 // of Run
	settle  time.Duration // for a motor to reach its speed
	d       Deps
	status  atomic.Pointer[Status]
	players [gamepad.MaxPlayers]player

	cfgMu sync.Mutex
	cfg   config.Config
	ids   [gamepad.MaxPlayers]string // whose settings each player has
}

func New(d Deps) *Engine {
	e := &Engine{settle: 450 * time.Millisecond, d: d, cfg: config.Default()}
	for i := range e.players {
		e.players[i].output = func(o gamepad.Output) { d.SetOutput(i, o) }
	}
	return e
}

// Status returns what the engine does now.
func (e *Engine) Status() Status {
	if s := e.status.Load(); s != nil {
		return *s
	}
	return Status{}
}

// Apply uses the settings of c from now on.
func (e *Engine) Apply(c config.Config) {
	e.cfgMu.Lock()
	defer e.cfgMu.Unlock()
	e.cfg = c.Clone()
	for i := range e.players {
		e.use(i)
	}
}

// use gives a player the settings of the controller it has. It needs cfgMu.
func (e *Engine) use(i int) {
	s, p := e.cfg.Settings(e.ids[i], i), &e.players[i]
	p.mu.Lock()
	p.settings = pad.Settings{LeftDeadzone: s.LeftDeadzone, RightDeadzone: s.RightDeadzone,
		TriggerDeadzone: s.TriggerDeadzone, Map: s.Map}
	p.mu.Unlock()
	p.outMu.Lock()
	p.color, p.brightness, p.strength, p.pulse, p.small = s.Color, s.Brightness, s.Rumble, s.Pulse, s.PulseSmall
	p.sendOutput()
	p.outMu.Unlock()
}

// steady returns what to scale a motor with for a strength. One that does
// not pulse reaches most of its shake at a quarter of its level, so that
// strengths are spread over the lower levels.
func steady(strength float64, pulses bool) float64 {
	if pulses {
		return strength
	}
	return math.Pow(strength, 1.5)
}

// sendOutput needs outMu.
func (p *player) sendOutput() {
	strong, weak := p.strong, p.weak
	if p.test != nil {
		strong, weak = 255, 255
	}
	bright, large, small := p.brightness, steady(p.strength, p.pulse), steady(p.strength, p.small)
	if p.saving {
		bright, large, small = min(bright, saveBrightness), large*saveRumble, small*saveRumble
	}
	k := func(v uint8, by float64) uint8 { return uint8(float64(v)*by + 0.5) }
	o := gamepad.Output{R: k(p.color[0], bright), G: k(p.color[1], bright), B: k(p.color[2], bright),
		Strong: k(strong, large), Weak: k(weak, small),
		PulseStrong: p.pulse, PulseWeak: p.small, Save: p.saving}
	if p.trial != nil {
		o.Strong, o.Weak, o.PulseStrong, o.PulseWeak = p.trial.Strong, p.trial.Weak, false, false
	}
	p.output(o)
}

func (p *player) rumble(strong, weak uint8) {
	p.outMu.Lock()
	defer p.outMu.Unlock()
	p.strong, p.weak = strong, weak
	if strong|weak != 0 {
		p.active.Store(time.Now().UnixNano())
	}
	p.sendOutput()
}

// TestRumble shakes a player's controller for a moment.
func (e *Engine) TestRumble(i int) {
	p := &e.players[i]
	p.outMu.Lock()
	defer p.outMu.Unlock()
	if p.test != nil {
		return
	}
	p.test = time.AfterFunc(700*time.Millisecond, func() {
		p.outMu.Lock()
		defer p.outMu.Unlock()
		p.test = nil
		p.sendOutput()
	})
	p.sendOutput()
}

// OnState gives the engine a state of a player's controller.
func (e *Engine) OnState(i int, s gamepad.State) {
	p := &e.players[i]
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.motion != nil && s.Full {
		*p.motion = append(*p.motion, s.Motion)
	}
	if used(p.rest, s) {
		p.rest = s
		p.active.Store(time.Now().UnixNano())
	}
	if p.pad != nil {
		p.submit(pad.Convert(s, &p.settings))
	}
}

// OnLost releases every button as a controller goes, so that a game does
// not go on running into a wall.
func (e *Engine) OnLost(i int) {
	p := &e.players[i]
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pad != nil {
		p.submit(pad.Report{})
	}
}

// submit needs mu.
func (p *player) submit(r pad.Report) {
	if p.fresh && r == p.sent {
		return
	}
	if err := p.pad.Submit(r); err != nil {
		p.padErr, p.fresh = err, false
		return
	}
	p.sent, p.fresh = r, true
}

func (p *player) unplug() {
	p.mu.Lock()
	v := p.pad
	p.pad, p.fresh, p.padErr = nil, false, nil
	p.mu.Unlock()
	if v != nil {
		v.Close()
	}
	p.rumble(0, 0)
}

// save saves the battery of a player's controller if it is low, and turns
// the controller off if nobody uses it meanwhile. Only Run calls it.
func (e *Engine) save(i int, n gamepad.Snapshot, now time.Time) bool {
	p := &e.players[i]
	link := ""
	if n.Connected {
		link = fmt.Sprint(n.Transport, n.ID())
	}
	fresh := link != p.link
	if p.link = link; fresh {
		p.active.Store(now.UnixNano())
	}
	e.cfgMu.Lock()
	s := e.cfg.Settings(e.ids[i], i)
	e.cfgMu.Unlock()

	p.outMu.Lock()
	saving := p.saving && !fresh
	if !n.Connected {
		saving = false
	} else if n.Kind.Native() {
		saving = false // games run it, not this app
	} else if n.State.Full { // else the charge is not known yet
		saving = saves(saving, n.State.Battery, &s)
	}
	if saving != p.saving {
		p.saving = saving
		p.sendOutput()
	}
	p.outMu.Unlock()

	idle := time.Duration(s.IdleMinutes * float64(time.Minute))
	if saving && idle > 0 && n.Transport == gamepad.Bluetooth && now.UnixNano()-p.active.Load() > int64(idle) {
		p.active.Store(now.UnixNano()) // not again at once if it fails
		go func() {
			if err := e.d.Disconnect(n.Address); err != nil {
				log.Println("hemat baterai:", err)
			}
		}()
	}
	return saving
}

// Hold stops using the drivers until Release, so that they can be replaced or
// removed, and waits until nothing is plugged in or hidden.
func (e *Engine) Hold() error {
	e.held.Store(true)
	// The pass under way may not know yet, the next one does.
	from := e.passes.Load()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(tick) {
		if st := e.Status(); e.passes.Load() >= from+2 && st.Emulating() == 0 && st.Hidden == 0 {
			return nil
		}
	}
	e.held.Store(false)
	return errors.New("driver masih dipakai Stikku")
}

// Release goes back to what the settings ask.
func (e *Engine) Release() { e.held.Store(false) }

// Run plugs and hides controllers as the settings ask, until ctx ends. It
// leaves nothing plugged in or hidden.
func (e *Engine) Run(ctx context.Context) {
	defer func() {
		for i := range e.players {
			e.players[i].unplug()
		}
		e.d.Hider.Set(nil)
	}()
	var padRetry, hideRetry time.Time
	var st Status
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now()
		view := e.d.Latest()
		e.cfgMu.Lock()
		emulate, hide := e.cfg.Emulate && !e.held.Load(), e.cfg.Hide
		for i, n := range view.Players {
			if n.Connected && n.ID() != e.ids[i] {
				e.ids[i] = n.ID()
				e.use(i)
			}
		}
		e.cfgMu.Unlock()
		for i, n := range view.Players {
			st.Saving[i] = e.save(i, n, now)
		}
		if !emulate {
			st.NoDriver, st.PadError, padRetry = false, "", time.Time{}
		}

		var instances []string
		// Player 1 first, as XInput numbers controllers in this order.
		for i := range e.players {
			p := &e.players[i]
			if n := view.Players[i]; n.Connected && !n.Kind.Native() {
				p.seen, p.instance = now, n.Instance
			}
			// Games read these by themselves: a second one would double them.
			native := view.Players[i].Connected && view.Players[i].Kind.Native()
			p.mu.Lock()
			plugged, failed := p.pad != nil, p.padErr
			p.mu.Unlock()
			want := emulate && !p.seen.IsZero() && now.Sub(p.seen) < gamepad.Linger && !native
			switch {
			case plugged && failed != nil: // the driver went away
				p.unplug()
				plugged, st.PadError, padRetry = false, failed.Error(), now.Add(retry)
			case plugged && !want:
				p.unplug()
				plugged = false
			case !plugged && want && now.After(padRetry):
				v, err := e.d.Plug(p.rumble)
				st.NoDriver, st.PadError = errors.Is(err, vigem.ErrNoDriver), ""
				if err != nil {
					st.PadError, padRetry = err.Error(), now.Add(retry)
					break
				}
				p.mu.Lock()
				p.pad, p.fresh = v, false
				p.mu.Unlock()
				plugged = true
			}
			st.Pads[i] = plugged
			// Hidden only while games have the virtual controller instead.
			if plugged && hide && p.instance != "" {
				instances = append(instances, p.instance)
			}
		}

		if now.After(hideRetry) {
			err := e.d.Hider.Set(instances)
			st.NoHider, st.HideError = errors.Is(err, e.d.NoHider), ""
			if err != nil {
				st.HideError, hideRetry = err.Error(), now.Add(retry)
			}
		}
		st.Hidden = e.d.Hider.Hidden()
		s := st
		e.status.Store(&s)
		e.passes.Add(1)
	}
}

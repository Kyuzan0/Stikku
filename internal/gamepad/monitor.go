package gamepad

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// MaxPlayers is how many controllers are followed: as many as XInput has.
const MaxPlayers = 4

// Linger is how long a slot waits for the controller that left it.
const Linger = 10 * time.Second

// Snapshot is what is known of one controller at a moment. It is comparable.
type Snapshot struct {
	USBSpeaker bool
	Connected  bool
	Kind       Kind
	Transport  Transport
	Instance   string // the device instance ID
	Address    uint64 // the Bluetooth address, 0 if unknown
	State      State
	Rate       int    // reports in the last second
	OutputErr  string // why the light bar and motors cannot be set
}

// ID tells the controller from others, also when it connects another way,
// if its address is known.
func (s Snapshot) ID() string {
	if s.Address != 0 {
		return fmt.Sprintf("%012x", s.Address)
	}
	return s.Instance
}

// View is every controller, player 1 first. It is comparable.
type View struct {
	Players [MaxPlayers]Snapshot
	Problem string // why a controller that is present is not read
}

// Count returns how many controllers are connected.
func (v View) Count() int {
	n := 0
	for _, p := range v.Players {
		if p.Connected {
			n++
		}
	}
	return n
}

// info is what does not change of an open controller.
type info struct {
	kind      Kind
	transport Transport
	address   uint64 // the Bluetooth address, 0 if unknown
	instance  string // the device instance ID, or what tells it best
}

// errSkip is for a report that is damaged or unrelated. The next one follows.
var errSkip = errors.New("gamepad: report skipped")

// link is an open controller.
type link interface {
	info() info
	read(context.Context) (State, error)
	write(context.Context, Output) error
	askFull()
	close()
}

// slot is a player's place.
type slot struct {
	latest    atomic.Pointer[Snapshot]
	output    atomic.Pointer[Output]
	outputErr atomic.Pointer[string]
	audio     atomic.Pointer[audioConnection]
	wake      chan struct{}

	// The rest is guarded by Monitor.mu.
	busy bool
	key  string // the controller that is, or was last, here
	left time.Time
}

// Monitor follows the controllers connected, across unplugging. Players
// are numbered from 0.
type Monitor struct {
	// OnState gets every report, and OnLost runs as a controller goes. Set
	// them before Run; they run on a goroutine of each player and must be
	// quick.
	OnState func(player int, s State)
	OnLost  func(player int)

	// Virtual tells the XInput slots of controllers that this app made, not
	// to take them for real ones, and whether some are not known yet.
	Virtual func() (slots [MaxPlayers]bool, unsure bool)

	find func() ([]string, error)
	open func(path string) (link, error)

	slots   [MaxPlayers]slot
	problem atomic.Pointer[string]

	mu     sync.Mutex
	active map[string]string // paths followed, to the controllers' keys
}

func NewMonitor() *Monitor {
	m := &Monitor{open: open, active: map[string]string{}}
	m.find = func() ([]string, error) {
		paths, err := find()
		return append(paths, findXInput(m.Virtual)...), err
	}
	for i := range m.slots {
		m.slots[i].wake = make(chan struct{}, 1)
	}
	return m
}

// Latest returns the newest state of every controller.
func (m *Monitor) Latest() View {
	var v View
	for i := range m.slots {
		if s := m.slots[i].latest.Load(); s != nil {
			v.Players[i] = *s
		}
	}
	if p := m.problem.Load(); p != nil {
		v.Problem = *p
	}
	return v
}

// SetOutput sets the light bar and motors of a player's controller, now and
// as another takes its place.
func (m *Monitor) SetOutput(player int, o Output) {
	s := &m.slots[player]
	if old := s.output.Swap(&o); old != nil && *old == o {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run reads controllers until ctx ends.
func (m *Monitor) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	// known holds the controllers behind the paths present, so that one
	// connected by both cable and Bluetooth is not opened again and again.
	known := map[string]string{}
	for ctx.Err() == nil {
		problem := m.scan(ctx, &wg, known)
		m.problem.Store(&problem)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (m *Monitor) scan(ctx context.Context, wg *sync.WaitGroup, known map[string]string) (problem string) {
	paths, err := m.find()
	if err != nil {
		return err.Error()
	}
	present := map[string]bool{}
	for _, p := range paths {
		present[p] = true
	}
	for p := range known {
		if !present[p] {
			delete(known, p)
		}
	}
	for _, p := range paths {
		if m.following(p, known[p]) {
			continue
		}
		if m.full() {
			return fmt.Sprintf("Paling banyak %d controller dipakai bersamaan", MaxPlayers)
		}
		d, err := m.open(p)
		if err != nil {
			problem = fmt.Sprintf("Controller terdeteksi tetapi tidak bisa dibuka: %v", err)
			continue
		}
		in := d.info()
		key := Snapshot{Address: in.address, Instance: in.instance}.ID()
		known[p] = key
		if m.following(p, key) {
			d.close()
			continue
		}
		i := m.take(p, key)
		wg.Go(func() {
			m.follow(ctx, d, i)
			d.close()
			m.leave(p, i)
		})
	}
	return problem
}

func (m *Monitor) following(path, key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.active[path]; ok {
		return true
	}
	for _, k := range m.active {
		if k == key {
			return true
		}
	}
	return false
}

func (m *Monitor) full() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.active) >= MaxPlayers
}

// take gives a controller a slot: the one it had, else the first that waits
// for nobody, else the one waiting longest. One must be free.
func (m *Monitor) take(path, key string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	best := -1
	for i := range m.slots {
		s := &m.slots[i]
		if s.busy {
			continue
		}
		if s.key == key {
			best = i
			break
		}
		waits := time.Since(s.left) < Linger
		if best < 0 || waits && s.left.Before(m.slots[best].left) ||
			!waits && time.Since(m.slots[best].left) < Linger {
			best = i
		}
	}
	m.slots[best].busy, m.slots[best].key = true, key
	m.active[path] = key
	return best
}

func (m *Monitor) leave(path string, i int) {
	m.slots[i].latest.Store(nil)
	if m.OnLost != nil {
		m.OnLost(i)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.slots[i].busy, m.slots[i].left = false, time.Now()
	delete(m.active, path)
}

func (m *Monitor) follow(ctx context.Context, d link, player int) {
	sl := &m.slots[player]
	wctx, stop := context.WithCancel(ctx)
	written := make(chan struct{})
	short := make(chan struct{}, 1)
	var audio *audioConnection
	if d, ok := d.(*device); ok && d.id.kind == DualShock4 && (d.id.transport == Bluetooth || product(d.id.instance) == "054c:09cc") {
		audio = &audioConnection{
			id:      (Snapshot{Address: d.id.address, Instance: d.id.instance}).ID(),
			pending: make(chan audioRequest), done: make(chan struct{}),
		}
		if d.id.transport == USB {
			audio.usbInstance = d.id.instance
		}
		sl.audio.Store(audio)
	}
	go func() {
		defer close(written)
		if audio != nil {
			defer sl.audio.Store(nil)
			defer close(audio.done)
		}
		if audio != nil && audio.usbInstance != "" {
			defer func() {
				if audio.speaker.Load() {
					d.(*device).setUSBRoute(false)
				}
			}()
		}
		sl.write(wctx, d, short, audio)
	}()
	defer func() {
		stop()
		<-written // d must stay open until then
	}()

	in := d.info()
	var rate, count int
	var headphones, mic bool
	since, asked := time.Now(), time.Now()
	for {
		s, err := d.read(ctx)
		if err == errSkip {
			continue
		}
		if err != nil {
			return
		}
		if in.kind == DualShock4 {
			if s.Full {
				headphones, mic = s.Headphones, s.HeadsetMic
			} else {
				s.Headphones, s.HeadsetMic = headphones, mic
			}
		}
		if m.OnState != nil {
			m.OnState(player, s)
		}
		s.Motion = [3]int16{} // it never rests, and would have the window redraw all the time
		if !s.Full && time.Since(asked) >= time.Second {
			asked = time.Now()
			select {
			case short <- struct{}{}:
			default:
			}
		}
		count++
		if e := time.Since(since); e >= time.Second {
			rate = int(float64(count)/e.Seconds() + 0.5)
			count, since = 0, time.Now()
		}
		n := &Snapshot{Connected: true, Kind: in.kind, Transport: in.transport, Instance: in.instance, Address: in.address, State: s, Rate: rate}
		if e := sl.outputErr.Load(); e != nil {
			n.OutputErr = *e
		}
		if audio != nil {
			n.USBSpeaker = audio.speaker.Load()
		}
		sl.latest.Store(n)
	}
}

// write sends the output as it changes, and again while the motors run, as
// the controller stops them by itself. It asks for full reports as short
// tells, too: that may block, which must not hold up the reports.
func (s *slot) write(ctx context.Context, d link, short <-chan struct{}, audio *audioConnection) {
	s.outputErr.Store(nil)
	// Over Bluetooth every write takes air time from the reports, so that a
	// game changing its rumble all the time must not send each change.
	const gap = 10 * time.Millisecond
	in := d.info()
	var sent time.Time
	// A DS4 can accept input before its Bluetooth output is ready. Retry a
	// failed write even when the profile has a steady light and no rumble.
	var retry *time.Timer
	var retryC <-chan time.Time
	retries := 0
	defer func() {
		if retry != nil {
			retry.Stop()
		}
	}()
	send := func(o Output, timed bool) {
		if wait := gap - time.Since(sent); in.transport == Bluetooth && wait > 0 {
			time.Sleep(wait)
			// Newer output may have come. Pulses take it at their own time.
			if n := s.output.Load(); n != nil && !timed {
				if f, next := n.frame(0); next == 0 {
					o = f
				}
			}
		}
		sent = time.Now()
		if err := d.write(ctx, o); err == nil {
			s.outputErr.Store(nil)
			retries = 0
			if retry != nil {
				retry.Stop()
				retryC = nil
			}
		} else if ctx.Err() == nil {
			e := err.Error()
			s.outputErr.Store(&e)
			if in.kind == DualShock4 && in.transport == Bluetooth && !timed && retries < 3 {
				delay := (150 * time.Millisecond) << retries
				if retry == nil {
					retry = time.NewTimer(delay)
				} else {
					retry.Reset(delay)
				}
				retryC = retry.C
			}
		}
	}
	// While pulsing, the timer switches the motors, and changes of strength
	// wait for it, as a game may send them faster than a motor turns.
	pulse := time.NewTimer(time.Hour)
	defer pulse.Stop()
	pulsing, at := false, time.Duration(0)
	step := func() {
		o := s.output.Load()
		if o == nil {
			return
		}
		f, next := o.frame(at)
		if pulsing = next != 0; !pulsing {
			pulse.Stop()
			at = 0
			send(f, false)
			return
		}
		send(f, true)
		pulse.Reset(next - at)
		if at = next; at >= pulsePeriod {
			at = 0
		}
	}
	step()
	again := 2 * time.Second
	if in.kind == SwitchPro {
		again = 50 * time.Millisecond // its motors fall silent soon
	}
	var audioRequests <-chan audioRequest
	if audio != nil {
		audioRequests = audio.pending
	}
	t := time.NewTicker(again)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			// Leave no motor running. This fails if the controller is gone.
			if o := s.output.Load(); o != nil && o.Weak|o.Strong != 0 {
				d.write(context.Background(), o.still())
			}
			return
		case <-pulse.C:
			step()
		case <-retryC:
			retryC = nil
			if !pulsing {
				retries++
				step()
			}
		case <-s.wake:
			retries = 0
			if o := s.output.Load(); pulsing && o.Weak|o.Strong != 0 {
				continue
			}
			step()
		case <-short:
			d.askFull()
		case req := <-audioRequests:
			if audio.usbInstance != "" {
				req.result <- audio.routeUSB(req, d.(*device))
				continue
			}
			o := s.output.Load()
			req.result <- d.(*device).writeDS4Audio(req.ctx, req.report, o != nil && o.Save)
		case <-t.C:
			if o := s.output.Load(); !pulsing && o != nil && o.Weak|o.Strong != 0 {
				step()
			}
		}
	}
}

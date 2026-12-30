package gamepad

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"stikku/internal/win"

	"golang.org/x/sys/windows"
)

var (
	xinputDLL       = windows.NewLazySystemDLL("xinput1_4.dll")
	procXState      = xinputDLL.NewProc("XInputGetState")
	procXSetState   = xinputDLL.NewProc("XInputSetState")
	procXBattery    = xinputDLL.NewProc("XInputGetBatteryInformation")
	errDisconnected = errors.New("gamepad: controller disconnected")
)

type xstate struct {
	Packet         uint32
	Buttons        uint16
	LT, RT         uint8
	LX, LY, RX, RY int16
}

func xinputState(slot int) (s xstate, ok bool) {
	if xinputDLL.Load() != nil {
		return s, false
	}
	r, _, _ := procXState.Call(uintptr(slot), uintptr(unsafe.Pointer(&s)))
	return s, r == 0
}

// A controller read by XInput has a path of its own form.
const xinputPath = "xinput:"

func xinputSlot(path string) (int, bool) {
	n, ok := strings.CutPrefix(path, xinputPath)
	if !ok {
		return 0, false
	}
	return int(n[0] - '0'), true
}

// findXInput lists the slots with a controller that this app did not make.
func findXInput(virtual func() ([MaxPlayers]bool, bool)) []string {
	var here [MaxPlayers]bool
	for i := range here {
		_, here[i] = xinputState(i)
	}
	if virtual != nil {
		// Asked after looking, so that one made meanwhile is told.
		mine, unsure := virtual()
		if unsure {
			return nil // those followed are not lost by this
		}
		for i := range here {
			here[i] = here[i] && !mine[i]
		}
	}
	var out []string
	for i, h := range here {
		if h {
			out = append(out, fmt.Sprint(xinputPath, i))
		}
	}
	return out
}

// xpad is a controller read by XInput.
type xpad struct {
	id     info
	slot   int
	bat    Battery
	batAt  time.Time
	mu     sync.Mutex
	motors [2]uint8
}

// claimed holds the devices behind the slots open. XInput does not tell
// which device has a slot, but the one that is new is likely it.
var (
	claimMu sync.Mutex
	claimed = map[int]string{}
)

func openXInput(slot int) *xpad {
	p := &xpad{slot: slot, id: info{kind: Xbox, instance: fmt.Sprint("XINPUT-", slot+1)}}
	paths, _ := win.Interfaces(&guidHID)
	claimMu.Lock()
	defer claimMu.Unlock()
	var taken []string
	for _, c := range claimed {
		taken = append(taken, c)
	}
	if d := unclaimed(paths, taken); d != "" {
		claimed[slot] = d
		p.id.instance = d
	}
	p.battery()
	return p
}

// unclaimed returns the one device that XInput reads and that is not taken,
// or nothing if several could be meant.
func unclaimed(paths, taken []string) string {
	found := ""
	for _, path := range paths {
		if !strings.Contains(strings.ToLower(path), "ig_") {
			continue
		}
		d := instanceOf(path)
		if slices.Contains(taken, d) {
			continue
		}
		if found != "" {
			return ""
		}
		found = d
	}
	return found
}

func (p *xpad) info() info { return p.id }
func (p *xpad) askFull()   {}
func (p *xpad) close() {
	claimMu.Lock()
	delete(claimed, p.slot)
	claimMu.Unlock()
}

func (p *xpad) battery() {
	p.batAt = time.Now()
	var b struct{ Type, Level uint8 }
	r, _, _ := procXBattery.Call(uintptr(p.slot), 0, uintptr(unsafe.Pointer(&b)))
	p.id.transport = Wireless
	if r != 0 || b.Type == 1 || b.Type == 0 { // wired, or gone
		p.id.transport = USB
	}
	p.bat = xbattery(b.Type, b.Level)
}

// xbattery turns one of four levels into a charge. On a cable none is told.
func xbattery(kind, level uint8) Battery {
	if kind < 2 || kind == 0xFF || level > 3 {
		return Battery{Unknown: true}
	}
	return Battery{Percent: [...]int{5, 25, 60, 100}[level]}
}

// read polls, as XInput does not tell of changes.
func (p *xpad) read(ctx context.Context) (State, error) {
	select {
	case <-ctx.Done():
		return State{}, ctx.Err()
	case <-time.After(8 * time.Millisecond):
	}
	x, ok := xinputState(p.slot)
	if !ok {
		return State{}, errDisconnected
	}
	if time.Since(p.batAt) > 15*time.Second {
		t := p.id.transport
		p.battery()
		p.id.transport = t // of the time it was opened
	}
	s := parseXInput(x)
	s.Battery = p.bat
	return s, nil
}

// xbuttons are the buttons by bit.
var xbuttons = [16]Button{Up, Down, Left, Right, Options, Share, L3, R3, L1, R1, 0, 0, Cross, Circle, Square, Triangle}

func parseXInput(x xstate) State {
	axis := func(v int16) uint8 { return uint8((int(v) + 32768) >> 8) }
	s := State{Full: true, LX: axis(x.LX), LY: 255 - axis(x.LY), RX: axis(x.RX), RY: 255 - axis(x.RY), L2: x.LT, R2: x.RT}
	for i, b := range xbuttons {
		if x.Buttons>>i&1 != 0 {
			s.Buttons |= b
		}
	}
	if x.LT > 30 {
		s.Buttons |= L2
	}
	if x.RT > 30 {
		s.Buttons |= R2
	}
	return s
}

// write sets the motors when they change here, and only then: a game that
// runs them itself must not be stopped.
func (p *xpad) write(_ context.Context, o Output) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := [2]uint8{o.Strong, o.Weak}
	if m == p.motors {
		return nil
	}
	v := [2]uint16{uint16(o.Strong) * 257, uint16(o.Weak) * 257}
	if r, _, _ := procXSetState.Call(uintptr(p.slot), uintptr(unsafe.Pointer(&v))); r != 0 {
		return errDisconnected
	}
	p.motors = m
	return nil
}

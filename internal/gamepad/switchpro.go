package gamepad

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

// switchPro is a Nintendo Switch Pro Controller. It is asked for its
// settings and for full reports by subcommands, each answered by a report.
type switchPro struct {
	wire
	id          info
	count       atomic.Uint32 // numbers the outputs
	left, right [2]axis
}

// wire carries reports: a *device, but in tests.
type wire interface {
	send(context.Context, []byte) error
	receive(ctx context.Context, timeout time.Duration) ([]byte, error)
	close()
}

// axis is the reach of a stick, in raw values.
type axis struct{ min, center, max int }

var errSilent = errors.New("Switch Pro tidak menjawab")

var defaultAxis = axis{500, 2000, 3500}

func openSwitch(d wire, id info) (link, error) {
	p := &switchPro{wire: d, id: id, left: [2]axis{defaultAxis, defaultAxis}, right: [2]axis{defaultAxis, defaultAxis}}
	if err := p.setup(); err != nil {
		d.close()
		return nil, err
	}
	return p, nil
}

func (p *switchPro) setup() error {
	ctx := context.Background()
	if p.id.transport == USB {
		// Shake hands, go faster, and stay on USB.
		for _, c := range []byte{2, 3, 2} {
			if err := p.send(ctx, []byte{0x80, c}); err != nil {
				return err
			}
			p.await(ctx, func(b []byte) bool { return b[0] == 0x81 && b[1] == c })
		}
		if err := p.send(ctx, []byte{0x80, 4}); err != nil {
			return err
		}
	}
	r := p.ask(ctx, 0x02)
	if len(r) < 10 {
		return errSilent // nor would it answer the rest
	}
	if p.id.address == 0 {
		for _, v := range r[4:10] {
			p.id.address = p.id.address<<8 | uint64(v)
		}
	}
	// The user's calibration of a stick, if there is one, else the factory's.
	read := func(user, factory uint16, left bool, to *[2]axis) {
		at := factory
		if m := p.flash(ctx, user, 2); len(m) == 2 && m[0] == 0xB2 && m[1] == 0xA1 {
			at = user + 2
		}
		if a, ok := parseAxes(p.flash(ctx, at, 9), left); ok {
			*to = a
		}
	}
	read(0x8010, 0x603D, true, &p.left)
	read(0x801B, 0x6046, false, &p.right)
	p.ask(ctx, 0x48, 1) // motors on
	p.ask(ctx, 0x30, 1) // the first player light, steady
	if p.ask(ctx, 0x03, 0x30) == nil {
		return errSilent
	}
	return nil
}

func (p *switchPro) await(ctx context.Context, ok func([]byte) bool) []byte {
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); {
		b, err := p.receive(ctx, 300*time.Millisecond)
		if err != nil {
			return nil
		}
		if len(b) >= 15 && ok(b) {
			return b
		}
	}
	return nil
}

// ask sends a subcommand and returns what is answered, nil if nothing is.
func (p *switchPro) ask(ctx context.Context, sub byte, args ...byte) []byte {
	for range 3 {
		if p.send(ctx, p.command(sub, args...)) != nil {
			return nil
		}
		if b := p.await(ctx, func(b []byte) bool { return b[0] == 0x21 && b[14] == sub && b[13]&0x80 != 0 }); b != nil {
			return append([]byte{}, b[15:]...)
		}
	}
	return nil
}

func (p *switchPro) flash(ctx context.Context, at uint16, n byte) []byte {
	r := p.ask(ctx, 0x10, byte(at), byte(at>>8), 0, 0, n)
	if len(r) < 5+int(n) || r[0] != byte(at) || r[1] != byte(at>>8) {
		return nil
	}
	return r[5 : 5+n]
}

func (p *switchPro) next() byte { return byte(p.count.Add(1)-1) & 0x0F }

// still has both motors silent, at 320 and 160 Hz.
var still = [8]byte{0x00, 0x01, 0x40, 0x40, 0x00, 0x01, 0x40, 0x40}

func (p *switchPro) command(sub byte, args ...byte) []byte {
	b := append([]byte{0x01, p.next()}, still[:]...)
	return append(append(b, sub), args...)
}

// askFull does not wait for the answer: reports are being read.
func (p *switchPro) askFull() { p.send(context.Background(), p.command(0x03, 0x30)) }

func (p *switchPro) write(ctx context.Context, o Output) error {
	return p.send(ctx, append([]byte{0x10, p.next()}, o.switchMotors()...))
}

// switchMotors encodes the strengths: the left motor for the large one.
func (o Output) switchMotors() []byte {
	b := append([]byte{}, still[:]...)
	for i, v := range []uint8{o.Strong, o.Weak} {
		// 100 is the most that does not wear the motors out.
		n := byte((int(v)*100 + 254) / 255)
		m := b[4*i:]
		m[1] += 2 * n
		m[2] += n % 2 << 7
		m[3] += n / 2
	}
	return b
}

// pair reads two values of 12 bits.
func pair(b []byte) (int, int) {
	return int(b[0]) | int(b[1]&0x0F)<<8, int(b[1])>>4 | int(b[2])<<4
}

func parseAxes(b []byte, left bool) (a [2]axis, ok bool) {
	if len(b) < 9 {
		return a, false
	}
	above, center, below := b[0:], b[3:], b[6:]
	if !left {
		center, below, above = b[0:], b[3:], b[6:]
	}
	var up, mid, down [2]int
	up[0], up[1] = pair(above)
	mid[0], mid[1] = pair(center)
	down[0], down[1] = pair(below)
	for i := range a {
		a[i] = axis{mid[i] - down[i], mid[i], mid[i] + up[i]}
		if down[i] == 0 || up[i] == 0 || a[i].min < 0 || a[i].max > 4095 {
			return a, false
		}
	}
	return a, true
}

// scale turns a raw value into -127 to 127.
func (a axis) scale(v int) int {
	r := a.max - a.center
	if v < a.center {
		r = a.center - a.min
	}
	return max(-127, min((v-a.center)*127/r, 127))
}

func (p *switchPro) info() info { return p.id }

func (p *switchPro) read(ctx context.Context) (State, error) {
	b, err := p.receive(ctx, 0)
	if err != nil {
		return State{}, err
	}
	return parseSwitch(b, p.left, p.right)
}

func parseSwitch(b []byte, left, right [2]axis) (State, error) {
	if len(b) < 12 {
		return State{}, errSkip
	}
	if b[0] == 0x3F { // the short report, whose sticks have other units
		return State{LX: 128, LY: 128, RX: 128, RY: 128}, nil
	}
	if b[0] != 0x30 && b[0] != 0x21 && b[0] != 0x31 {
		return State{}, errSkip
	}
	s := State{Full: true}
	for i, m := range [3][8]Button{
		{Square, Triangle, Cross, Circle, 0, 0, R1, R2},
		{Share, Options, R3, L3, PS, TouchClick, 0, 0},
		{Down, Up, Right, Left, 0, 0, L1, L2},
	} {
		for bit, button := range m {
			if b[3+i]>>bit&1 != 0 {
				s.Buttons |= button
			}
		}
	}
	if s.Buttons.Has(L2) {
		s.L2 = 255
	}
	if s.Buttons.Has(R2) {
		s.R2 = 255
	}
	x, y := pair(b[6:])
	s.LX, s.LY = uint8(128+left[0].scale(x)), uint8(128-left[1].scale(y))
	x, y = pair(b[9:])
	s.RX, s.RY = uint8(128+right[0].scale(x)), uint8(128-right[1].scale(y))
	// Five levels, of which the low bit tells charging.
	s.Battery = Battery{Percent: [...]int{5, 25, 50, 75, 100, 100, 100, 100}[b[2]>>5], Cable: b[2]&0x10 != 0}
	return s, nil
}

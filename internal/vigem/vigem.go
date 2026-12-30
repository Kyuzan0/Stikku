// Package vigem makes virtual Xbox 360 controllers with the ViGEmBus driver.
// It speaks the driver's protocol, that of ViGEmClient's BusShared.h.
package vigem

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"

	"stikku/internal/pad"
	"stikku/internal/win"

	"golang.org/x/sys/windows"
)

var guidBus = windows.GUID{Data1: 0x96E42B22, Data2: 0xF5E9, Data3: 0x42F8,
	Data4: [8]byte{0xB0, 0x43, 0xED, 0x0F, 0x93, 0x2F, 0x01, 0x4F}}

// ErrNoDriver means that ViGEmBus is not installed.
var ErrNoDriver = errors.New("driver ViGEmBus belum terpasang")

const (
	write     = 2
	readWrite = 3

	ioctlPlugin       = 0x2A<<16 | write<<14 | 0x801<<2
	ioctlUnplug       = 0x2A<<16 | write<<14 | 0x802<<2
	ioctlVersion      = 0x2A<<16 | write<<14 | 0x803<<2
	ioctlReady        = 0x2A<<16 | write<<14 | 0x804<<2
	ioctlNotification = 0x2A<<16 | readWrite<<14 | 0xA01<<2
	ioctlSubmit       = 0x2A<<16 | write<<14 | 0xA02<<2
	ioctlUserIndex    = 0x2A<<16 | readWrite<<14 | 0xA07<<2

	commonVersion = 1
	maxTargets    = 16
	timeout       = 2 * time.Second
)

// message makes a request: its size, the serial and size-8 more bytes.
func message(size int, serial uint32) []byte {
	b := make([]byte, size)
	binary.LittleEndian.PutUint32(b, uint32(size))
	binary.LittleEndian.PutUint32(b[4:], serial)
	return b
}

func pluginMessage(serial uint32) []byte {
	b := message(16, serial)
	// The type at 8 is 0, an Xbox 360 controller.
	binary.LittleEndian.PutUint16(b[12:], 0x045E)
	binary.LittleEndian.PutUint16(b[14:], 0x028E)
	return b
}

func submitMessage(serial uint32, r pad.Report) []byte {
	b := message(20, serial)
	binary.LittleEndian.PutUint16(b[8:], r.Buttons)
	b[10], b[11] = r.LT, r.RT
	for i, v := range []int16{r.LX, r.LY, r.RX, r.RY} {
		binary.LittleEndian.PutUint16(b[12+2*i:], uint16(v))
	}
	return b
}

// Installed reports whether the driver is there.
func Installed() bool {
	p, err := win.Interfaces(&guidBus)
	return err == nil && len(p) > 0
}

// taken are the XInput slots of the virtual controllers there are, for Slots.
var taken struct {
	sync.Mutex
	pads   map[*Pad]int // the slot, -1 while it is not known
	busy   int          // being plugged in
	closed time.Time    // when the last one went
}

// Slots tells which XInput slots have controllers made here. While unsure,
// some may have one that is not told.
func Slots() (slots [4]bool, unsure bool) {
	taken.Lock()
	defer taken.Unlock()
	// XInput still has a controller for a moment after it went.
	unsure = taken.busy > 0 || time.Since(taken.closed) < 3*time.Second
	for _, i := range taken.pads {
		if i < 0 || i >= len(slots) {
			unsure = true
		} else {
			slots[i] = true
		}
	}
	return slots, unsure
}

func (p *Pad) at(slot int) {
	taken.Lock()
	defer taken.Unlock()
	if _, ok := taken.pads[p]; ok {
		taken.pads[p] = slot
	}
}

// learnSlot asks for the slot until it is given.
func (p *Pad) learnSlot(ctx context.Context) {
	o, err := win.NewIO(p.h)
	if err != nil {
		return
	}
	defer o.Close()
	for ctx.Err() == nil {
		b := message(12, p.serial)
		if _, err := o.Control(ctx, ioctlUserIndex, b, b, timeout); err == nil {
			p.at(int(binary.LittleEndian.Uint32(b[8:])))
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// Pad is a virtual controller, plugged in until Close.
type Pad struct {
	h      windows.Handle
	io     *win.IO
	serial uint32
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// Plug plugs in a controller. rumble gets the motors' speeds as games set
// them, on a goroutine of its own.
func Plug(rumble func(strong, weak uint8)) (*Pad, error) {
	taken.Lock()
	taken.busy++
	taken.Unlock()
	p, err := plug(rumble)
	taken.Lock()
	defer taken.Unlock()
	taken.busy--
	if err != nil {
		return nil, err
	}
	if taken.pads == nil {
		taken.pads = map[*Pad]int{}
	}
	taken.pads[p] = -1
	p.wg.Go(func() { p.learnSlot(p.ctx) })
	return p, nil
}

func plug(rumble func(strong, weak uint8)) (*Pad, error) {
	paths, err := win.Interfaces(&guidBus)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, ErrNoDriver
	}
	name, err := windows.UTF16PtrFromString(paths[0])
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_NO_BUFFERING|windows.FILE_FLAG_WRITE_THROUGH|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, fmt.Errorf("ViGEmBus tidak bisa dibuka: %w", err)
	}
	p := &Pad{h: h}
	if p.io, err = win.NewIO(h); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	nio, err := win.NewIO(h)
	if err == nil {
		err = p.plug()
	}
	if err != nil {
		if nio != nil {
			nio.Close()
		}
		p.io.Close()
		windows.CloseHandle(h)
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.ctx, p.cancel = ctx, cancel
	p.wg.Go(func() {
		defer nio.Close()
		for {
			b := message(12, p.serial)
			if _, err := nio.Control(ctx, ioctlNotification, b, b, 0); err != nil {
				return
			}
			rumble(b[8], b[9])
		}
	})
	return p, nil
}

func (p *Pad) call(code uint32, b []byte) error {
	_, err := p.io.Control(context.Background(), code, b, b, timeout)
	return err
}

func (p *Pad) plug() error {
	if err := p.call(ioctlVersion, message(8, commonVersion)); err != nil {
		return fmt.Errorf("versi ViGEmBus tidak cocok: %w", err)
	}
	var err error
	for p.serial = 1; p.serial <= maxTargets; p.serial++ { // others may hold slots
		if err = p.call(ioctlPlugin, pluginMessage(p.serial)); err != nil {
			continue
		}
		// Drivers before 1.17 do not know this request.
		if e := p.call(ioctlReady, message(8, p.serial)); e != nil && !errors.Is(e, windows.ERROR_INVALID_PARAMETER) {
			p.call(ioctlUnplug, message(8, p.serial))
			return fmt.Errorf("controller virtual tidak siap: %w", e)
		}
		return nil
	}
	return fmt.Errorf("controller virtual tidak bisa dibuat: %w", err)
}

// Submit sends the controller's state. Calls must not overlap.
func (p *Pad) Submit(r pad.Report) error { return p.call(ioctlSubmit, submitMessage(p.serial, r)) }

// UserIndex returns the controller's XInput slot.
func (p *Pad) UserIndex() (int, error) {
	b := message(12, p.serial)
	err := p.call(ioctlUserIndex, b)
	return int(binary.LittleEndian.Uint32(b[8:])), err
}

// Close unplugs the controller. It waits for rumble to return.
func (p *Pad) Close() {
	p.call(ioctlUnplug, message(8, p.serial))
	p.cancel()
	p.wg.Wait()
	p.io.Close()
	windows.CloseHandle(p.h)
	taken.Lock()
	delete(taken.pads, p)
	taken.closed = time.Now()
	taken.Unlock()
}

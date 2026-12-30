package gamepad

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unsafe"

	"stikku/internal/win"

	"golang.org/x/sys/windows"
)

var (
	hidDLL            = windows.NewLazySystemDLL("hid.dll")
	procGetPreparsed  = hidDLL.NewProc("HidD_GetPreparsedData")
	procFreePreparsed = hidDLL.NewProc("HidD_FreePreparsedData")
	procGetCaps       = hidDLL.NewProc("HidP_GetCaps")
	procGetFeature    = hidDLL.NewProc("HidD_GetFeature")

	guidHID = windows.GUID{Data1: 0x4D1E55B2, Data2: 0xF16F, Data3: 0x11CF,
		Data4: [8]byte{0x88, 0xCB, 0x00, 0x11, 0x11, 0x00, 0x00, 0x30}}
)

// edge is the DualSense Edge.
const edge = "054c:0df2"

// models are the controllers read as HID devices, by vendor and product.
var models = map[string]Kind{
	"054c:05c4": DualShock4, "054c:09cc": DualShock4,
	"054c:0ce6": DualSense, edge: DualSense,
	"057e:2009": SwitchPro,
}

var pathIDs = regexp.MustCompile(`vid(?:_|&[0-9a-f]{4})([0-9a-f]{4})[_&]pid[_&]([0-9a-f]{4})`)

// kindOf tells a controller by its interface path, so that no other HID
// device, such as a keyboard, is ever opened. Bluetooth paths write
// "vid&0002054c_pid&09cc" and USB ones "vid_054c&pid_09cc".
func kindOf(path string) (Kind, bool) {
	k, ok := models[product(path)]
	return k, ok
}

func product(path string) string {
	m := pathIDs.FindStringSubmatch(strings.ToLower(path))
	if m == nil {
		return ""
	}
	return m[1] + ":" + m[2]
}

// overBluetooth tells the HID service of Bluetooth in the path.
func overBluetooth(path string) bool {
	return strings.Contains(strings.ToLower(path), "{00001124-")
}

// find lists the interface paths of the controllers read as HID devices.
func find() ([]string, error) {
	all, err := win.Interfaces(&guidHID)
	var out []string
	for _, p := range all {
		if _, ok := kindOf(p); ok {
			out = append(out, p)
		}
	}
	return out, err
}

// instanceOf turns an interface path, \\?\HID#a#b#{class}, into the device
// instance ID, HID\a\b.
func instanceOf(path string) string {
	p := strings.TrimPrefix(path, `\\?\`)
	if i := strings.LastIndex(p, "#{"); i >= 0 {
		p = p[:i]
	}
	return strings.ToUpper(strings.ReplaceAll(p, "#", `\`))
}

// hidpCaps is HIDP_CAPS.
type hidpCaps struct {
	Usage, UsagePage                uint16
	InputLen, OutputLen, FeatureLen uint16
	_                               [17]uint16
	_                               [10]uint16
}

// device is a controller read as a HID device.
type device struct {
	h       windows.Handle
	in, out *win.IO
	id      info
	buf     []byte
	outLen  int
	// featureLen is for askFull.
	featureLen   int
	seq          byte // of outputs to a DualSense
	audioPlaying bool // accessed only by the output writer
	begun        bool // its light bar is set up
	newer        bool // its motors run the newer way
}

func open(path string) (link, error) {
	if slot, ok := xinputSlot(path); ok {
		return openXInput(slot), nil
	}
	d, err := openHID(path)
	if err != nil {
		return nil, err
	}
	if d.id.kind == SwitchPro {
		return openSwitch(d, d.id)
	}
	return d, nil
}

func openHID(path string) (*device, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, share, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		h, err = windows.CreateFile(p, windows.GENERIC_READ, share, nil,
			windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	}
	if err != nil {
		return nil, err
	}
	d := &device{h: h}
	caps, err := capsOf(h)
	if err == nil {
		d.in, err = win.NewIO(h)
	}
	if err == nil {
		d.out, err = win.NewIO(h)
	}
	if err != nil {
		d.close()
		return nil, err
	}
	d.buf, d.outLen = make([]byte, caps.InputLen), int(caps.OutputLen)
	d.featureLen = max(int(caps.FeatureLen), 64)
	d.id = info{instance: instanceOf(path)}
	d.id.kind, _ = kindOf(path)
	if overBluetooth(path) {
		d.id.transport = Bluetooth
		d.id.address = addressOf(h)
		d.askFull()
	} else if id := map[Kind]byte{DualShock4: 0x12, DualSense: 0x09}[d.id.kind]; id != 0 {
		// Over USB the address is in a report instead, last byte first.
		if f := d.feature(id); f != nil {
			for i := range 6 {
				d.id.address |= uint64(f[1+i]) << (8 * i)
			}
		}
	}
	if d.id.kind == DualSense {
		d.newer = newVibration(product(path), d.feature(0x20))
	}
	return d, nil
}

// feature reads a feature report, nil if that fails.
func (d *device) feature(id byte) []byte {
	f := make([]byte, d.featureLen)
	f[0] = id
	if r, _, _ := procGetFeature.Call(uintptr(d.h), uintptr(unsafe.Pointer(&f[0])), uintptr(len(f))); r&0xFF == 0 {
		return nil
	}
	return f
}

// askFull has a controller on Bluetooth send full reports, which it does
// once a calibration report is read. Until then it sends short ones, with
// neither battery nor touchpad. It fails at times as a controller connects.
func (d *device) askFull() {
	if d.id.kind.Sony() && d.feature(0x05) == nil {
		d.feature(0x02)
	}
}

func (d *device) info() info { return d.id }

func capsOf(h windows.Handle) (hidpCaps, error) {
	var c hidpCaps
	var pre uintptr
	if r, _, err := procGetPreparsed.Call(uintptr(h), uintptr(unsafe.Pointer(&pre))); r&0xFF == 0 {
		return c, fmt.Errorf("gamepad: preparsed data: %w", err)
	}
	defer procFreePreparsed.Call(pre)
	const success = 0x00110000
	if r, _, _ := procGetCaps.Call(pre, uintptr(unsafe.Pointer(&c))); uint32(r) != success {
		return c, fmt.Errorf("gamepad: capabilities: status %#x", r)
	}
	if c.InputLen == 0 {
		return c, errors.New("gamepad: the device sends no input")
	}
	return c, nil
}

func (d *device) close() {
	if d.in != nil {
		d.in.Close()
	}
	if d.out != nil {
		d.out.Close()
	}
	windows.CloseHandle(d.h)
}

// receive waits for the next report. The slice is valid until the next one.
func (d *device) receive(ctx context.Context, timeout time.Duration) ([]byte, error) {
	n, err := d.in.Read(ctx, d.buf, timeout)
	return d.buf[:n], err
}

func (d *device) read(ctx context.Context) (State, error) {
	b, err := d.receive(ctx, 0)
	if err != nil {
		return State{}, err
	}
	parse := Parse
	if d.id.kind == DualSense {
		parse = parseDualSense
	}
	s, err := parse(d.id.transport, b)
	if err != nil {
		return State{}, errSkip
	}
	return s, nil
}

// send writes a report, as long as Windows takes them: the longest length.
func (d *device) send(ctx context.Context, b []byte) error {
	if len(b) < d.outLen {
		b = append(b, make([]byte, d.outLen-len(b))...)
	}
	_, err := d.out.Write(ctx, b, time.Second)
	return err
}

func (d *device) next() byte { d.seq++; return d.seq & 0x0F }

func (d *device) write(ctx context.Context, o Output) error {
	if d.id.kind == DualSense {
		if !d.begun {
			if err := d.send(ctx, lightSetup(d.id.transport, d.next())); err != nil {
				return err
			}
			d.begun = true
		}
		return d.send(ctx, o.dualSense(d.id.transport, d.next(), d.newer))
	}
	report := o.report(d.id.transport)
	if d.audioPlaying {
		report[2] = 0xA0
		seal(report)
	}
	return d.send(ctx, report)
}

// Package win holds the Windows calls the device packages share.
package win

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	cfgmgr       = windows.NewLazySystemDLL("cfgmgr32.dll")
	procListSize = cfgmgr.NewProc("CM_Get_Device_Interface_List_SizeW")
	procList     = cfgmgr.NewProc("CM_Get_Device_Interface_ListW")
)

// ErrTimeout is returned by IO that did not finish in time.
var ErrTimeout = errors.New("perangkat tidak merespons")

// Interfaces lists the paths of the device interfaces of a class present.
func Interfaces(class *windows.GUID) ([]string, error) {
	const crBufferSmall = 0x1A
	for range 4 { // the list may grow between the two calls
		var n uint32
		if r, _, _ := procListSize.Call(uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(class)), 0, 0); r != 0 {
			return nil, fmt.Errorf("list devices: CONFIGRET %#x", r)
		}
		if n == 0 {
			return nil, nil
		}
		buf := make([]uint16, n)
		r, _, _ := procList.Call(uintptr(unsafe.Pointer(class)), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(n), 0)
		if r == crBufferSmall {
			continue
		}
		if r != 0 {
			return nil, fmt.Errorf("list devices: CONFIGRET %#x", r)
		}
		return split(buf), nil
	}
	return nil, errors.New("list devices: the list keeps changing")
}

// split cuts a list of NUL-terminated strings, ended by an empty one.
func split(buf []uint16) []string {
	var out []string
	for len(buf) > 0 && buf[0] != 0 {
		end := 0
		for end < len(buf) && buf[end] != 0 {
			end++
		}
		out = append(out, windows.UTF16ToString(buf[:end]))
		buf = buf[min(end+1, len(buf)):]
	}
	return out
}

// IO is one overlapped operation at a time on a handle.
type IO struct {
	h, event windows.Handle
	ov       *windows.Overlapped
}

func NewIO(h windows.Handle) (*IO, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	return &IO{h: h, event: ev, ov: &windows.Overlapped{}}, nil
}

// Close frees the event. The handle stays open.
func (o *IO) Close() { windows.CloseHandle(o.event) }

// Read reads into b. A timeout of 0 waits until ctx ends.
func (o *IO) Read(ctx context.Context, b []byte, timeout time.Duration) (int, error) {
	return o.do(ctx, timeout, b, nil, func(n *uint32) error { return windows.ReadFile(o.h, b, n, o.ov) })
}

// Write writes b.
func (o *IO) Write(ctx context.Context, b []byte, timeout time.Duration) (int, error) {
	return o.do(ctx, timeout, b, nil, func(n *uint32) error { return windows.WriteFile(o.h, b, n, o.ov) })
}

// Control calls DeviceIoControl; in and out may be the same memory.
func (o *IO) Control(ctx context.Context, code uint32, in, out []byte, timeout time.Duration) (int, error) {
	ptr := func(b []byte) *byte {
		if len(b) == 0 {
			return nil
		}
		return &b[0]
	}
	return o.do(ctx, timeout, in, out, func(n *uint32) error {
		return windows.DeviceIoControl(o.h, code, ptr(in), uint32(len(in)), ptr(out), uint32(len(out)), n, o.ov)
	})
}

func (o *IO) do(ctx context.Context, timeout time.Duration, a, b []byte, start func(n *uint32) error) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err // operations may never stop succeeding
	}
	*o.ov = windows.Overlapped{HEvent: o.event}
	windows.ResetEvent(o.event)
	n := new(uint32)
	if err := start(n); err != nil && !errors.Is(err, windows.ERROR_IO_PENDING) {
		return 0, err
	}
	begun := time.Now()
	for {
		r, werr := windows.WaitForSingleObject(o.event, 100)
		if r == windows.WAIT_OBJECT_0 {
			break
		}
		var stop error
		switch {
		case ctx.Err() != nil:
			stop = ctx.Err()
		case r != uint32(windows.WAIT_TIMEOUT):
			stop = fmt.Errorf("wait: %w", werr)
		case timeout > 0 && time.Since(begun) >= timeout:
			stop = ErrTimeout
		}
		if stop != nil {
			// The system owns the buffers until the canceled call ends.
			windows.CancelIoEx(o.h, o.ov)
			windows.GetOverlappedResult(o.h, o.ov, n, true)
			runtime.KeepAlive(a)
			runtime.KeepAlive(b)
			return 0, stop
		}
	}
	err := windows.GetOverlappedResult(o.h, o.ov, n, false)
	runtime.KeepAlive(a)
	runtime.KeepAlive(b)
	return int(*n), err
}

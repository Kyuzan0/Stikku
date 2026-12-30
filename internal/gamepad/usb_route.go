package gamepad

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"unsafe"
)

var setFeatureUSB = windows.NewLazySystemDLL("hid.dll").NewProc("HidD_SetFeature")

func (n Snapshot) USBRouting() bool {
	return n.Connected && n.Kind == DualShock4 && n.Transport == USB && product(n.Instance) == "054c:09cc"
}

func (m *Monitor) RouteUSB(ctx context.Context, player int, id, instance string, speaker bool) error {
	if player < 0 || player >= len(m.slots) || instance == "" {
		return errors.New("pilih DS4 V2 USB")
	}
	c := m.slots[player].audio.Load()
	if c == nil || c.usbInstance != instance || c.id != id {
		return errors.New("DS4 USB yang dipilih tidak tersedia")
	}
	route := byte(0)
	if speaker {
		route = 3
	}
	return c.write(ctx, []byte{0xe0, 0, route})
}

func usbVolume() []byte {
	// Only speaker volume is valid. Preserve light, rumble and headset.
	b := make([]byte, 32)
	b[0], b[1], b[22], b[23] = 5, 0x80, 20, 0x85
	return b
}

func (c *audioConnection) routeUSB(req audioRequest, d *device) error {
	if err := req.ctx.Err(); err != nil {
		return err
	}
	speaker := req.report[2] == 3
	if speaker {
		if err := d.writeAudioReport(req.ctx, usbVolume()); err != nil {
			return fmt.Errorf("volume speaker USB: %w", err)
		}
	}
	if err := d.setUSBRoute(speaker); err != nil {
		return err
	}
	c.speaker.Store(speaker)
	return nil
}

func (d *device) setUSBRoute(speaker bool) error {
	b := make([]byte, max(3, d.featureLen))
	b[0] = 0xe0
	if speaker {
		b[2] = 3
	}
	var err error
	for _, size := range []int{3, len(b)} {
		var ok uintptr
		ok, _, err = setFeatureUSB.Call(uintptr(d.h), uintptr(unsafe.Pointer(&b[0])), uintptr(size))
		if ok != 0 {
			return nil
		}
	}
	return fmt.Errorf("pengalihan audio USB gagal: %w", err)
}

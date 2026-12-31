package audio

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/moutend/go-wca/pkg/wca"
	"stikku/internal/gamepad"
)

func TestUSBSourceGuard(t *testing.T) {
	if validMirror("usb", "usb", "") == nil || validMirror("pc", "usb", "old") == nil || validMirror("pc", "usb", "pc") != nil {
		t.Fatal("unsafe mirror selection")
	}
}
func TestUSBMix(t *testing.T) {
	in := []int16{3000, 0, 0, 3000, -20000, -20000}
	out := make([]int16, len(in))
	mixUSB(out, in, true, 1)
	if !slices.Equal(out, []int16{0, 1500, 0, 1500, 0, -20000}) {
		t.Fatal(out)
	}
	mixUSB(out, in, false, .5)
	if !slices.Equal(out, []int16{1500, 0, 0, 1500, -10000, -10000}) {
		t.Fatal(out)
	}
}
func TestUSBControlChanges(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var routes []bool
	var levels []float32
	count := 0
	session := USBSession{
		Route: func(_ context.Context, speaker bool, level byte) error {
			if level != 20 {
				t.Fatal("direct output must use original level")
			}
			routes = append(routes, speaker)
			return nil
		},
		Settings: func() (USBSettings, error) {
			count++
			if count == 5 {
				return USBSettings{}, context.Canceled
			}
			return USBSettings{Speaker: count != 3, Level: float32(count) / 10}, nil
		}}
	err := session.control(ctx, nil, "USB", func(v float32) error { levels = append(levels, v); return nil }, nil)
	if !errors.Is(err, context.Canceled) || !slices.Equal(routes, []bool{true, false, true, false}) || !slices.Equal(levels, []float32{0, .1, .2, 0, .3, 0, .4, 0}) {
		t.Fatal(err, routes, levels)
	}
}
func TestLiveSilentUSBMirror(t *testing.T) {
	if os.Getenv("STIKKU_USB_MIRROR_TEST") != "1" {
		t.Skip("requires USB DS4 V2")
	}
	devices, err := gamepad.DS4AudioDevices()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range devices {
		if d.Bluetooth || d.Product != "054c:09cc" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		ready := false
		session := USBSession{Mirror: true, Settings: func() (USBSettings, error) { return USBSettings{}, nil }, Route: func(context.Context, bool, byte) error { return nil }, Status: func(s string) { t.Log(s); ready = true }}
		if id := os.Getenv("STIKKU_TEST_ENDPOINT"); id != "" {
			session.Mirror = false
			session.CableID = id
		}
		err = session.Play(ctx, d.Instance)
		if !ready || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("USB DS4 V2 required")
}

// This opt-in check briefly lowers the USB endpoint and verifies restoration.
// It never starts playback or changes the default Windows device.
func TestLiveUSBVolumeRestore(t *testing.T) {
	if os.Getenv("STIKKU_USB_VOLUME_TEST") != "1" {
		t.Skip("requires one idle USB DS4 V2")
	}
	devices, err := gamepad.DS4AudioDevices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || devices[0].Bluetooth || devices[0].Product != "054c:09cc" {
		t.Fatal("connect one USB DS4 V2")
	}
	instance := devices[0].Instance
	level := func() float32 {
		var value float32
		err := withUSB(instance, func(_ *wca.IMMDeviceEnumerator, d *wca.IMMDevice, _ string) error {
			v, e := endpointVolume(d)
			if e != nil {
				return e
			}
			defer v.Release()
			return v.GetMasterVolumeLevelScalar(&value)
		})
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := level()
	if before < .05 {
		t.Skip("already near silent")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var during float32
	s := USBSession{Settings: func() (USBSettings, error) { return USBSettings{Level: before / 2}, nil },
		Route:  func(context.Context, bool, byte) error { return nil },
		Status: func(string) { during = level(); cancel() }}
	err = s.Play(ctx, instance)
	after := level()
	t.Logf("initial %.3f, active %.3f, restored %.3f", before, during, after)
	if !errors.Is(err, context.Canceled) || during >= before || during == 0 || after != before {
		t.Fatal("USB volume did not follow session", err)
	}
}

func TestCableSpeakerCleanup(t *testing.T) {
	var routes []bool
	s := USBSession{CableID: "cable", Settings: func() (USBSettings, error) { return USBSettings{Speaker: true, Level: 1}, nil },
		Route: func(_ context.Context, speaker bool, level byte) error {
			if level != 60 {
				t.Fatal("lost cable route")
			}
			routes = append(routes, speaker)
			return nil
		}}
	stop := errors.New("device removed")
	err := s.control(context.Background(), nil, "USB", nil, func(USBSettings) error { return stop })
	if !errors.Is(err, stop) || !slices.Equal(routes, []bool{true, false}) {
		t.Fatal(err, routes)
	}
}

func TestUSBBoost(t *testing.T) {
	p := USBSettings{Speaker: true, Level: 1}
	if p.hardwareLevel(true) != 60 || p.hardwareLevel(false) != 20 {
		t.Fatal("default changed")
	}
	p.Boost = true
	if p.hardwareLevel(true) != 79 || p.hardwareLevel(false) != 79 {
		t.Fatal("boost missing")
	}
	var proc usbSpeakerProcessor
	in := []int16{3000, 3000, 32767, 32767, -32768, -32768, 0, 0}
	dst := make([]int16, len(in))
	proc.mix(dst, in, p, 1)
	if dst[1] <= 0 || dst[3] <= 0 || dst[5] >= 0 {
		t.Fatal(dst)
	}
	p.Speaker = false
	proc.mix(dst, in, p, 1)
	if dst[0] != 3000 || dst[1] != 3000 || proc != (usbSpeakerProcessor{}) {
		t.Fatal(dst)
	}
	p.Speaker = true
	p.Level = 0
	proc.mix(dst, in, p, 1)
	if !slices.Equal(dst, make([]int16, len(in))) {
		t.Fatal(dst)
	}
}

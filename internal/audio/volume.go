package audio

import (
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

// As with IAudioClient, pass CLSCTX by value.
func endpointVolume(device *wca.IMMDevice) (*wca.IAudioEndpointVolume, error) {
	var v *wca.IAudioEndpointVolume
	hr, _, _ := syscall.SyscallN(device.VTable().Activate, uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(wca.IID_IAudioEndpointVolume)), wca.CLSCTX_ALL, 0, uintptr(unsafe.Pointer(&v)))
	if hr != 0 {
		return nil, ole.NewError(hr)
	}
	return v, nil
}

func readLevel(v *wca.IAudioEndpointVolume) (float32, error) {
	// GetMute writes a four-byte Windows BOOL. The binding takes a Go bool.
	var mute int32
	hr, _, _ := syscall.SyscallN(v.VTable().GetMute, uintptr(unsafe.Pointer(v)), uintptr(unsafe.Pointer(&mute)))
	if hr != 0 {
		return 0, ole.NewError(hr)
	}
	if mute != 0 {
		return 0, nil
	}
	var level float32
	if err := v.GetMasterVolumeLevelScalar(&level); err != nil {
		return 0, err
	}
	return max(0, min(1, level)), nil
}

// Track the keyboard's default output independently of a pinned virtual source.
type volumeControls struct {
	source, master *wca.IAudioEndpointVolume
	masterID       string
}

func (v *volumeControls) close() {
	if v.master != nil {
		v.master.Release()
	}
	v.source.Release()
}
func (v *volumeControls) refresh(e *wca.IMMDeviceEnumerator, sourceID string) error {
	var d *wca.IMMDevice
	if err := e.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &d); err != nil {
		return err
	}
	defer d.Release()
	var id string
	if err := d.GetId(&id); err != nil {
		return err
	}
	if id == v.masterID {
		return nil
	}
	var next *wca.IAudioEndpointVolume
	if id != sourceID {
		var err error
		next, err = endpointVolume(d)
		if err != nil {
			return err
		}
	}
	if v.master != nil {
		v.master.Release()
	}
	v.master, v.masterID = next, id
	return nil
}
func (v *volumeControls) gain() (float32, error) {
	g, err := readLevel(v.source)
	if err != nil || v.master == nil {
		return g, err
	}
	master, err := readLevel(v.master)
	return g * master, err
}

// Preserve the previous curve through 20. Higher levels use hardware gain only.
func sliderGain(level byte) float32 { return float32(min(level, 20)) / 20 }

// Soft-limit peaks before conversion to 16-bit PCM, including boosted USB audio.
func limitedSample(v int16, gain float32) int16 {
	x := float32(v) * gain
	const knee = 29000
	if x > knee {
		d := x - knee
		x = knee + d/(1+d/3000)
	}
	if x < -knee {
		d := -x - knee
		x = -knee - d/(1+d/3000)
	}
	return int16(x)
}

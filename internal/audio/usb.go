package audio

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"golang.org/x/sys/windows"

	"stikku/internal/gamepad"
)

var cfgmgr = windows.NewLazySystemDLL("cfgmgr32.dll")
var locateNode = cfgmgr.NewProc("CM_Locate_DevNodeW")
var getNodeProperty = cfgmgr.NewProc("CM_Get_DevNode_PropertyW")

// DEVPKEY_Device_ContainerId identifies functions of the same physical device.
func containerID(instance string) (windows.GUID, error) {
	var node uint32
	var id windows.GUID
	name, err := windows.UTF16PtrFromString(instance)
	if err != nil || instance == "" {
		return id, fmt.Errorf("identitas perangkat kosong atau tidak valid")
	}
	rc, _, _ := locateNode.Call(uintptr(unsafe.Pointer(&node)), uintptr(unsafe.Pointer(name)), 0)
	if rc != 0 {
		return id, fmt.Errorf("CM_Locate_DevNode: %x", rc)
	}
	key := windows.DEVPROPKEY{FmtID: windows.DEVPROPGUID{Data1: 0x8c7ed206, Data2: 0x3f8a, Data3: 0x4827, Data4: [8]byte{0xb3, 0xab, 0xae, 0x9e, 0x1f, 0xae, 0xfc, 0x6c}}, PID: 2}
	var kind windows.DEVPROPTYPE
	size := uint32(unsafe.Sizeof(id))
	rc, _, _ = getNodeProperty.Call(uintptr(node), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&size)), 0)
	if rc != 0 || kind != windows.DEVPROP_TYPE_GUID || size != 16 || id == (windows.GUID{}) || id.String() == "{00000000-0000-0000-FFFF-FFFFFFFFFFFF}" {
		return windows.GUID{}, fmt.Errorf("Container ID tidak tersedia (%x)", rc)
	}
	return id, nil
}

var ErrUSBEndpointMissing = fmt.Errorf("output USB untuk DS4 yang dipilih tidak ditemukan")

func TestUSBHeadset(ctx context.Context) error { return TestUSBDevice(ctx, "") }
func TestUSBDevice(ctx context.Context, selectedInstance string) error {
	return withUSB(selectedInstance, func(_ *wca.IMMDeviceEnumerator, d *wca.IMMDevice, _ string) error { return renderUSBTone(ctx, d, 1) })
}

func CheckUSB(instance string) error {
	return withUSB(instance, func(_ *wca.IMMDeviceEnumerator, _ *wca.IMMDevice, _ string) error { return nil })
}
func withUSB(selectedInstance string, use func(*wca.IMMDeviceEnumerator, *wca.IMMDevice, string) error) error {
	devices, err := gamepad.DS4AudioDevices()
	if err != nil {
		return err
	}
	countUSB := 0
	var instance string
	for _, d := range devices {
		if !d.Bluetooth && d.Product == "054c:09cc" && (selectedInstance == "" || strings.EqualFold(selectedInstance, d.Instance)) {
			instance = d.Instance
			countUSB++
		}
	}
	if countUSB != 1 {
		return fmt.Errorf("DS4 V2 USB tidak ditemukan atau pilihan stik tidak unik")
	}
	target, err := containerID(instance)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if status, ok := err.(*ole.OleError); !ok || status.Code() != 1 {
			return err
		}
	}
	defer ole.CoUninitialize()

	var enumerator *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL,
		wca.IID_IMMDeviceEnumerator, &enumerator); err != nil {
		return err
	}
	defer enumerator.Release()
	var endpoints *wca.IMMDeviceCollection
	if err := enumerator.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &endpoints); err != nil {
		return err
	}
	defer endpoints.Release()

	var count uint32
	if err := endpoints.GetCount(&count); err != nil {
		return err
	}
	var selected *wca.IMMDevice
	var label string
	for i := range count {
		var endpoint *wca.IMMDevice
		if err := endpoints.Item(i, &endpoint); err != nil {
			return err
		}
		defer endpoint.Release()
		name, err := endpointName(endpoint)
		if err != nil {
			continue
		}
		var id string
		if endpoint.GetId(&id) != nil {
			continue
		}
		container, err := containerID("SWD\\MMDEVAPI\\" + id)
		if err == nil && container == target {
			if selected != nil {
				return fmt.Errorf("multiple active controller audio outputs; connect only the DS4 under test")
			}
			selected, label = endpoint, name
		}
	}
	if selected == nil {
		return ErrUSBEndpointMissing
	}
	return use(enumerator, selected, label)
}

func endpointName(endpoint *wca.IMMDevice) (string, error) {
	var store *wca.IPropertyStore
	if err := endpoint.OpenPropertyStore(wca.STGM_READ, &store); err != nil {
		return "", err
	}
	defer store.Release()
	return readAudioProperty(store, &wca.PKEY_Device_FriendlyName)
}

func renderUSBTone(ctx context.Context, endpoint *wca.IMMDevice, level float32) error {
	const rate = 48000
	client, err := activateAudioClient(endpoint)
	if err != nil {
		return err
	}
	defer client.Release()
	format := wca.WAVEFORMATEX{
		WFormatTag: wca.WAVE_FORMAT_PCM, NChannels: 2, NSamplesPerSec: rate,
		NAvgBytesPerSec: rate * 4, NBlockAlign: 4, WBitsPerSample: 16,
	}
	if err := client.Initialize(wca.AUDCLNT_SHAREMODE_SHARED,
		wca.AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM|wca.AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY,
		5_000_000, 0, &format, nil); err != nil {
		return err
	}
	var renderer *wca.IAudioRenderClient
	if err := client.GetService(wca.IID_IAudioRenderClient, &renderer); err != nil {
		return err
	}
	defer renderer.Release()

	var capacity uint32
	if err := client.GetBufferSize(&capacity); err != nil {
		return err
	}
	length := min(capacity, rate*35/100)
	if length == 0 {
		return fmt.Errorf("Windows provided an empty playback buffer")
	}
	var data *byte
	if err := renderer.GetBuffer(length, &data); err != nil {
		return err
	}
	pcm := unsafe.Slice((*int16)(unsafe.Pointer(data)), length*2)
	for i := range length {
		fade := min(1, float64(min(i, length-1-i))/480)
		value := int16(2000 * float64(level) * fade * math.Sin(2*math.Pi*440*float64(i)/rate))
		pcm[2*i], pcm[2*i+1] = value, value
	}
	if err := renderer.ReleaseBuffer(length, 0); err != nil {
		return err
	}
	if err := client.Start(); err != nil {
		return err
	}
	defer client.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("USB playback did not finish")
		case <-tick.C:
			var queued uint32
			if err := client.GetCurrentPadding(&queued); err != nil {
				return err
			}
			if queued == 0 {
				return nil
			}
		}
	}
}

func activateAudioClient(endpoint *wca.IMMDevice) (*wca.IAudioClient, error) {
	var client *wca.IAudioClient
	// go-wca v0.3.0 passes the class context by address. Activate takes it by value.
	hr, _, _ := syscall.SyscallN(endpoint.VTable().Activate, uintptr(unsafe.Pointer(endpoint)), uintptr(unsafe.Pointer(wca.IID_IAudioClient)), wca.CLSCTX_ALL, 0, uintptr(unsafe.Pointer(&client)))
	if hr != 0 {
		return nil, ole.NewError(hr)
	}
	return client, nil
}

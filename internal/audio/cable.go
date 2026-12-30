package audio

import (
	"errors"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"golang.org/x/sys/windows"
)

// CableEndpoint is an enabled VB-CABLE playback device. ID is the Windows
// endpoint ID, which stays stable when the user renames the device.
type CableEndpoint struct {
	ID, Name string
}

func virtualCableName(friendly, adapter string) bool {
	for _, name := range []string{friendly, adapter} {
		name = strings.ToLower(name)
		if strings.Contains(name, "vb-audio") && strings.Contains(name, "cable") {
			return true
		}
	}
	return false
}

func cableLabel(endpoint *wca.IMMDevice) (string, bool, error) {
	var store *wca.IPropertyStore
	if err := endpoint.OpenPropertyStore(wca.STGM_READ, &store); err != nil {
		return "", false, err
	}
	defer store.Release()
	friendly, err := readAudioProperty(store, &wca.PKEY_Device_FriendlyName)
	if err != nil {
		return "", false, err
	}
	adapter, err := readAudioProperty(store, &wca.PKEY_DeviceInterface_FriendlyName)
	if err != nil && !virtualCableName(friendly, "") {
		return "", false, err
	}
	return friendly, virtualCableName(friendly, adapter), nil
}

func readAudioProperty(store *wca.IPropertyStore, key *wca.PROPERTYKEY) (string, error) {
	var value wca.PROPVARIANT
	if err := store.GetValue(key, &value); err != nil {
		return "", err
	}
	if value.VT != ole.VT_LPWSTR || value.Val == 0 {
		clear := windows.NewLazySystemDLL("ole32.dll").NewProc("PropVariantClear")
		clear.Call(uintptr(unsafe.Pointer(&value)))
		return "", errors.New("property is not an audio device name")
	}
	return value.String(), nil // go-wca frees the allocated LPWSTR.
}

// CableOutputs enumerates enabled playback endpoints for supported virtual
// cables. Physical speakers and headset endpoints are omitted.
func CableOutputs() ([]CableEndpoint, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if status, ok := err.(*ole.OleError); !ok || status.Code() != 1 {
			return nil, err
		}
	}
	defer ole.CoUninitialize()

	var enumerator *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL,
		wca.IID_IMMDeviceEnumerator, &enumerator); err != nil {
		return nil, err
	}
	defer enumerator.Release()
	var outputs []CableEndpoint
	var inspectionErr error
	err := walkPlayback(enumerator, func(endpoint *wca.IMMDevice) (bool, error) {
		name, supported, err := cableLabel(endpoint)
		if err != nil {
			inspectionErr = err
			return false, nil
		}
		if !supported {
			return false, nil
		}
		var id string
		if err := endpoint.GetId(&id); err != nil {
			return false, err
		}
		outputs = append(outputs, CableEndpoint{ID: id, Name: name})
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	if len(outputs) == 0 && inspectionErr != nil {
		return nil, inspectionErr
	}
	slices.SortFunc(outputs, func(a, b CableEndpoint) int {
		if order := strings.Compare(a.Name, b.Name); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return outputs, nil
}

func walkPlayback(enumerator *wca.IMMDeviceEnumerator, visit func(*wca.IMMDevice) (bool, error)) error {
	var devices *wca.IMMDeviceCollection
	if err := enumerator.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &devices); err != nil {
		return err
	}
	defer devices.Release()
	var count uint32
	if err := devices.GetCount(&count); err != nil {
		return err
	}
	for i := range count {
		var endpoint *wca.IMMDevice
		if err := devices.Item(i, &endpoint); err != nil {
			return err
		}
		done, err := visit(endpoint)
		endpoint.Release()
		if done || err != nil {
			return err
		}
	}
	return nil
}

func openCable(enumerator *wca.IMMDeviceEnumerator, id string) (*wca.IMMDevice, error) {
	// Search only active playback endpoints. Endpoint IDs are opaque and
	// go-wca v0.3.0 leaves IMMDeviceEnumerator.GetDevice unimplemented.
	var selected *wca.IMMDevice
	err := walkPlayback(enumerator, func(endpoint *wca.IMMDevice) (bool, error) {

		var currentID string
		if err := endpoint.GetId(&currentID); err != nil {
			return false, err
		}
		if currentID != id {
			return false, nil
		}
		_, supported, err := cableLabel(endpoint)
		if err != nil || !supported {
			return false, err
		}
		endpoint.AddRef()
		selected = endpoint
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	if selected == nil {
		return nil, errors.New("output VB-CABLE tidak aktif atau tidak tersedia")
	}
	return selected, nil
}

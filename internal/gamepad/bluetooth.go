package gamepad

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	bthprops           = windows.NewLazySystemDLL("bthprops.cpl")
	procFindFirstRadio = bthprops.NewProc("BluetoothFindFirstRadio")
	procFindNextRadio  = bthprops.NewProc("BluetoothFindNextRadio")
	procFindRadioClose = bthprops.NewProc("BluetoothFindRadioClose")
	procSerial         = hidDLL.NewProc("HidD_GetSerialNumberString")
)

// parseAddress reads the Bluetooth address a controller gives as its serial
// number, twelve hex digits. It returns 0 for anything else.
func parseAddress(s string) uint64 {
	if len(s) != 12 {
		return 0
	}
	a, err := strconv.ParseUint(s, 16, 64)
	if err != nil {
		return 0
	}
	return a
}

func addressOf(h windows.Handle) uint64 {
	var b [127]uint16
	if r, _, _ := procSerial.Call(uintptr(h), uintptr(unsafe.Pointer(&b[0])), unsafe.Sizeof(b)); r&0xFF == 0 {
		return 0
	}
	return parseAddress(windows.UTF16ToString(b[:]))
}

// Disconnect ends the Bluetooth connection of the controller with an
// address, which turns the controller off. It stays paired: its PS button
// connects it again.
func Disconnect(address uint64) error {
	if address == 0 {
		return errors.New("alamat Bluetooth controller tidak diketahui")
	}
	const ioctlDisconnect = 0x41000C // IOCTL_BTH_DISCONNECT_DEVICE
	params := struct{ size uint32 }{4}
	var radio windows.Handle
	find, _, err := procFindFirstRadio.Call(uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&radio)))
	if find == 0 {
		return fmt.Errorf("adaptor Bluetooth tidak ditemukan: %w", err)
	}
	defer procFindRadioClose.Call(find)
	var in [8]byte
	binary.LittleEndian.PutUint64(in[:], address)
	for {
		var n uint32
		err := windows.DeviceIoControl(radio, ioctlDisconnect, &in[0], uint32(len(in)), nil, 0, &n, nil)
		windows.CloseHandle(radio)
		if err == nil {
			return nil
		}
		// The controller may be on another radio.
		if r, _, _ := procFindNextRadio.Call(find, uintptr(unsafe.Pointer(&radio))); r == 0 {
			return fmt.Errorf("controller tidak bisa diputuskan: %w", err)
		}
	}
}

// HasRadio tells whether there is a Bluetooth radio that is on.
func HasRadio() bool {
	params := struct{ size uint32 }{4}
	var radio windows.Handle
	find, _, _ := procFindFirstRadio.Call(uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&radio)))
	if find == 0 {
		return false
	}
	windows.CloseHandle(radio)
	procFindRadioClose.Call(find)
	return true
}

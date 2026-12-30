package setup

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procShellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	hwnd       windows.HWND
	verb, file *uint16
	params     *uint16
	dir        *uint16
	show       int32
	inst       windows.Handle
	idList     uintptr
	class      *uint16
	key        windows.Handle
	hotKey     uint32
	icon       windows.Handle
	process    windows.Handle
}

// lock opens a file to read; meanwhile others can only read it too.
func lock(path string) (*os.File, error) {
	n, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(n, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

// runElevated runs a program as administrator, which Windows asks the user
// about, and waits for its exit code.
func runElevated(exe, args string) (uint32, error) {
	return runVerb("runas", exe, args)
}

func runVerb(verb, exe, args string) (uint32, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE) == nil {
		defer windows.CoUninitialize()
	}
	const noCloseProcess, noAsync, noUI = 0x40, 0x100, 0x400
	i := shellExecuteInfo{mask: noCloseProcess | noAsync | noUI, hwnd: ownWindow()}
	i.size = uint32(unsafe.Sizeof(i))
	for s, to := range map[string]**uint16{verb: &i.verb, exe: &i.file, args: &i.params} {
		p, err := windows.UTF16PtrFromString(s)
		if err != nil {
			return 0, err
		}
		*to = p
	}
	if r, _, err := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&i))); r == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return 0, ErrDeclined
		}
		return 0, fmt.Errorf("pemasang tidak bisa dijalankan: %w", err)
	}
	if i.process == 0 {
		return 0, errors.New("pemasang tidak bisa dipantau")
	}
	defer windows.CloseHandle(i.process)
	if _, err := windows.WaitForSingleObject(i.process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	err := windows.GetExitCodeProcess(i.process, &code)
	return code, err
}

// ownWindow is the app's window if it is in front. Without it the question
// for permission may wait in the taskbar.
func ownWindow() windows.HWND {
	w := windows.GetForegroundWindow()
	var pid uint32
	if w == 0 {
		return 0
	}
	windows.GetWindowThreadProcessId(w, &pid)
	if pid != windows.GetCurrentProcessId() {
		return 0
	}
	return w
}

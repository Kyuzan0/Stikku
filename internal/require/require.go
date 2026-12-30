// Package require looks for what the app needs of the computer. It only
// reads: nothing is installed or changed.
package require

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unsafe"

	"stikku/internal/audio"
	"stikku/internal/gamepad"
	"stikku/internal/hidhide"
	"stikku/internal/setup"
	"stikku/internal/vigem"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// State is that of a driver.
type State uint8

const (
	Missing State = iota
	Stopped       // installed, but it does not run
	Ready
)

// Report is what was found. It is comparable.
type Report struct {
	Windows        string // its name and build
	XInput         bool   // Windows can read Xbox controllers
	Bluetooth      bool   // there is a radio, and it is on
	ViGEm, HidHide State
	VBCable        State
	VBCableError   string
	VBCableVersion string
	// What is installed of the two, to update or remove.
	ViGEmProduct, HidHideProduct setup.Product
	Conflict                     string // a running program that drives controllers too
}

// Check looks at the computer. It takes some milliseconds.
func Check() Report {
	r := Report{Windows: windowsName(windows.RtlGetVersion().BuildNumber),
		XInput: windows.NewLazySystemDLL("xinput1_4.dll").Load() == nil, Bluetooth: gamepad.HasRadio()}
	installed, _ := service("ViGEmBus")
	r.ViGEm = stateOf(installed, vigem.Installed())
	installed, running := service("HidHide")
	// Its tool is what hides, so without that the driver is of no use.
	r.HidHide = stateOf(installed || hidhide.Installed(), running && hidhide.Installed())
	r.ViGEmProduct, r.HidHideProduct = setup.ViGEmBus.Installed(), setup.HidHide.Installed()
	cableInstalled, _ := service("VBAudioVACMME")
	if cableInstalled {
		r.VBCableVersion = cableVersion()
	}
	cables, err := audio.CableOutputs()
	r.VBCable = stateOf(cableInstalled, len(cables) != 0)
	if err != nil {
		r.VBCableError = err.Error()
	}
	r.Conflict = conflict(processes())
	return r
}

func windowsName(build uint32) string {
	v := "10"
	if build >= 22000 { // it still calls itself version 10
		v = "11"
	}
	return fmt.Sprintf("Windows %s (build %d)", v, build)
}

func stateOf(installed, works bool) State {
	switch {
	case works:
		return Ready
	case installed:
		return Stopped
	}
	return Missing
}

// service tells whether a driver is installed and runs.
func service(name string) (installed, running bool) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, false
	}
	defer windows.CloseServiceHandle(m)
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false, false
	}
	s, err := windows.OpenService(m, n, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST), false
	}
	defer windows.CloseServiceHandle(s)
	var st windows.SERVICE_STATUS
	if windows.QueryServiceStatus(s, &st) != nil {
		return true, false
	}
	return true, st.CurrentState == windows.SERVICE_RUNNING
}

// rivals set the lights and motors of controllers as this app does, or give
// games a virtual one for each.
var rivals = []string{"DS4Windows", "DSX", "BetterJoy", "BetterJoyForCemu", "reWASD"}

func conflict(running []string) string {
	for _, r := range rivals {
		if slices.ContainsFunc(running, func(p string) bool { return strings.EqualFold(p, r+".exe") }) {
			return r
		}
	}
	return ""
}

func processes() (names []string) {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)
	e := windows.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(h, &e); err == nil; err = windows.Process32Next(h, &e) {
		names = append(names, windows.UTF16ToString(e.ExeFile[:]))
	}
	return names
}

// Follow the service's PnP instance to its driver class entry.
func cableVersion() string {
	read := func(path, name string) string {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
		if err != nil {
			return ""
		}
		defer k.Close()
		v, _, _ := k.GetStringValue(name)
		return v
	}
	const root = "SYSTEM\\CurrentControlSet\\"
	instance := read(root+"Services\\VBAudioVACMME\\Enum", "0")
	if instance == "" {
		return ""
	}
	driver := read(root+"Enum\\"+instance, "Driver")
	if driver == "" {
		return ""
	}
	return read(root+"Control\\Class\\"+driver, "DriverVersion")
}

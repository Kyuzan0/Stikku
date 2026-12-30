package require

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestStates(t *testing.T) {
	if stateOf(false, false) != Missing || stateOf(true, false) != Stopped || stateOf(true, true) != Ready {
		t.Error("wrong state")
	}
	if a, b := windowsName(19045), windowsName(26100); a != "Windows 10 (build 19045)" || b != "Windows 11 (build 26100)" {
		t.Error(a, b)
	}
	if conflict([]string{"explorer.exe", "ds4windows.EXE"}) != "DS4Windows" || conflict([]string{"notDSX.exe"}) != "" {
		t.Error("wrong conflict")
	}
}

// The calls work on this machine: a driver every Windows has runs, and this
// test is among the processes.
func TestThisMachine(t *testing.T) {
	if i, r := service("Tcpip"); !i || !r {
		t.Errorf("Tcpip: installed %v, running %v", i, r)
	}
	if i, r := service("StikkuNoSuchDriver"); i || r {
		t.Errorf("no such driver: installed %v, running %v", i, r)
	}
	me := filepath.Base(os.Args[0])
	if !slices.ContainsFunc(processes(), func(p string) bool { return strings.EqualFold(p, me) }) {
		t.Errorf("%s is not among the processes", me)
	}
	t.Logf("%+v", Check())
}

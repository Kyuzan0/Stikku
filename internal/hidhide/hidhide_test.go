package hidhide

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type fake struct {
	state string
	calls []string
	fail  string
}

func (f *fake) run(args ...string) (string, error) {
	c := strings.Join(args, " ")
	if c == "--cloak-state" {
		return f.state, nil
	}
	f.calls = append(f.calls, c)
	if f.fail != "" && strings.Contains(c, f.fail) {
		return "", errors.New("failed")
	}
	return "", nil
}

func TestSet(t *testing.T) {
	file := filepath.Join(t.TempDir(), "d", "hidden.json")
	f := &fake{state: "--cloak-off"}
	h := &Hider{file: file, exe: "me.exe", run: f.run}
	for _, want := range [][]string{nil, {"a"}, {"a"}, {"a", "b"}, {"b"}} {
		if err := h.Set(want); err != nil || h.Hidden() != len(want) {
			t.Fatal(want, err)
		}
	}
	// A crash here: the next run undoes it.
	h2 := &Hider{file: file, exe: "me.exe", run: f.run}
	if err := h2.Recover(); err != nil || h2.Hidden() != 0 {
		t.Fatal(err)
	}
	want := []string{
		"--app-reg me.exe --dev-hide a --cloak-on",
		"--app-reg me.exe --dev-hide b --cloak-on",
		"--app-reg me.exe --dev-unhide a --cloak-on",
		"--dev-unhide b --cloak-off",
	}
	if !reflect.DeepEqual(f.calls, want) {
		t.Errorf("%q", f.calls)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the record is left")
	}
}

// Hiding the user turned on for other devices stays on.
func TestKeepsCloak(t *testing.T) {
	f := &fake{state: "--cloak-on"}
	h := &Hider{file: filepath.Join(t.TempDir(), "h"), run: f.run}
	h.Set([]string{"a"})
	h.Set(nil)
	if last := f.calls[len(f.calls)-1]; last != "--dev-unhide a" {
		t.Error(last)
	}
}

func TestFailureIsRetried(t *testing.T) {
	f := &fake{state: "--cloak-off", fail: "--dev-hide"}
	h := &Hider{file: filepath.Join(t.TempDir(), "h"), run: f.run}
	if h.Set([]string{"a"}) == nil {
		t.Fatal("no error")
	}
	f.fail = ""
	if err := h.Set([]string{"a"}); err != nil || len(f.calls) != 2 {
		t.Errorf("%v, calls %q", err, f.calls)
	}
	f.fail = "--dev-unhide"
	if h.Set(nil) == nil {
		t.Fatal("no error")
	}
	f.fail = ""
	if err := h.Set(nil); err != nil || h.Hidden() != 0 {
		t.Errorf("%v", err)
	}
}

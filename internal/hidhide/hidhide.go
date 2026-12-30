// Package hidhide hides a controller from other programs with HidHide,
// through its command line tool.
package hidhide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

// ErrNoDriver means that HidHide is not installed.
var ErrNoDriver = errors.New("HidHide belum terpasang")

func tool() (string, error) {
	var dirs []string
	const vendor = `SOFTWARE\Nefarius Software Solutions e.U.\`
	for _, at := range []struct {
		root registry.Key
		path string
	}{
		{registry.CLASSES_ROOT, vendor + `Nefarius Software Solutions e.U. HidHide`}, // as its README says
		{registry.LOCAL_MACHINE, vendor + `HidHide`},
	} {
		k, err := registry.OpenKey(at.root, at.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if p, _, err := k.GetStringValue("Path"); err == nil {
			dirs = append(dirs, p)
		}
		k.Close()
	}
	dirs = append(dirs, filepath.Join(os.Getenv("ProgramFiles"), `Nefarius Software Solutions\HidHide`))
	for _, d := range dirs {
		for _, sub := range []string{"x64", ""} {
			p := filepath.Join(d, sub, "HidHideCLI.exe")
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
		}
	}
	return "", ErrNoDriver
}

// Installed reports whether HidHide is there.
func Installed() bool {
	_, err := tool()
	return err == nil
}

func runTool(args ...string) (string, error) {
	p, err := tool()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, p, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := c.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("HidHide: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// record is what Set changed, kept in a file so that a crash of the app does
// not leave controllers hidden for good.
type record struct {
	Instances []string
	CloakOn   bool // the app turned hiding on
}

// Hider hides controllers.
type Hider struct {
	file  string // where to keep the record
	exe   string
	run   func(args ...string) (string, error)
	now   record
	dirty bool // the last change failed half way
}

// New returns a Hider for this program, which goes on seeing what it hides.
func New(file string) (*Hider, error) {
	exe, err := os.Executable()
	return &Hider{file: file, exe: exe, run: runTool}, err
}

// Recover undoes what an earlier run left hidden.
func (h *Hider) Recover() error {
	b, err := os.ReadFile(h.file)
	if err != nil {
		return nil
	}
	var r record
	if json.Unmarshal(b, &r) != nil {
		return os.Remove(h.file)
	}
	h.now, h.dirty = r, true
	return h.Set(nil)
}

// Hidden returns how many devices are hidden.
func (h *Hider) Hidden() int { return len(h.now.Instances) }

// Set hides these device instances, and no others it hid before, from every
// program but this one.
func (h *Hider) Set(want []string) error {
	if !h.dirty && slices.Equal(h.now.Instances, want) {
		return nil
	}
	next := record{Instances: slices.Clone(want), CloakOn: h.now.CloakOn}
	if len(h.now.Instances) == 0 && len(want) > 0 {
		state, err := h.run("--cloak-state")
		if err != nil {
			return err
		}
		next.CloakOn = !strings.Contains(state, "--cloak-on")
	}
	var args []string
	all := record{Instances: slices.Clone(h.now.Instances), CloakOn: next.CloakOn}
	for _, i := range h.now.Instances {
		if !slices.Contains(want, i) {
			args = append(args, "--dev-unhide", i)
		}
	}
	for _, i := range want {
		if !slices.Contains(h.now.Instances, i) {
			all.Instances = append(all.Instances, i)
		}
		if h.dirty || !slices.Contains(h.now.Instances, i) {
			args = append(args, "--dev-hide", i)
		}
	}
	if len(want) > 0 {
		args = append([]string{"--app-reg", h.exe}, append(args, "--cloak-on")...)
	} else if next.CloakOn {
		args = append(args, "--cloak-off")
	}
	// Written first: a crash right after hiding must be recoverable.
	if err := h.save(all); err != nil {
		return err
	}
	h.now, h.dirty = all, true
	if len(args) > 0 {
		if _, err := h.run(args...); err != nil && !(len(want) == 0 && errors.Is(err, ErrNoDriver)) {
			return err // the record stays, to try again
		}
	}
	h.now, h.dirty = next, false
	if len(want) == 0 {
		h.now = record{}
		return os.Remove(h.file)
	}
	return h.save(next)
}

func (h *Hider) save(r record) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.file), 0o700); err != nil {
		return err
	}
	return os.WriteFile(h.file, b, 0o600)
}

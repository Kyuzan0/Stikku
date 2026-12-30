package setup

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Product is an installed package. It is comparable, and zero if there is
// none.
type Product struct {
	Code    string // of Windows Installer, {…}
	Version string
}

const publisher = "Nefarius"

var productCode = regexp.MustCompile(`^\{[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}\}$`)

// Installed finds the package among the programs installed.
func (p Package) Installed() Product {
	const at = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`
	var best Product
	for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		if f := p.find(registry.LOCAL_MACHINE, at, view); older(best.Version, f.Version) || best.Code == "" {
			best = f
		}
	}
	return best
}

func (p Package) find(root registry.Key, at string, view uint32) (best Product) {
	k, err := registry.OpenKey(root, at, registry.ENUMERATE_SUB_KEYS|view)
	if err != nil {
		return best
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	for _, code := range names {
		if !productCode.MatchString(code) {
			continue // not of Windows Installer
		}
		s, err := registry.OpenKey(k, code, registry.QUERY_VALUE|view)
		if err != nil {
			continue
		}
		name, _, _ := s.GetStringValue("DisplayName")
		by, _, _ := s.GetStringValue("Publisher")
		version, _, _ := s.GetStringValue("DisplayVersion")
		s.Close()
		if (name == p.Name || strings.HasPrefix(name, p.Name+" ")) && strings.Contains(by, publisher) &&
			(best.Code == "" || older(best.Version, version)) {
			best = Product{code, version}
		}
	}
	return best
}

// Outdated tells whether p is newer than what is installed.
func (p Package) Outdated(i Product) bool { return i.Code != "" && older(i.Version, p.Version) }

// older compares versions such as 1.5.230 by their numbers.
func older(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		n := func(s []string) int {
			if i >= len(s) {
				return 0
			}
			v, _ := strconv.Atoi(s[i])
			return v
		}
		if n(x) != n(y) {
			return n(x) < n(y)
		}
	}
	return false
}

// Uninstall removes the package. restart tells that Windows must be
// restarted to finish.
func Uninstall(_ context.Context, p Package) (restart bool, err error) {
	return uninstall(p.Installed(), runElevated)
}

func uninstall(i Product, run func(exe, args string) (uint32, error)) (bool, error) {
	if !productCode.MatchString(i.Code) {
		return false, errors.New("tidak ada di daftar program Windows")
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return false, err
	}
	code, err := run(filepath.Join(dir, "msiexec.exe"), "/x "+i.Code+" /qn /norestart")
	if err != nil {
		return false, err
	}
	if code == uint32(windows.ERROR_UNKNOWN_PRODUCT) { // it went meanwhile
		return false, nil
	}
	return outcome(code)
}

// Package setup installs, updates and removes the drivers the app can use: it downloads their
// official installers, checks them, and runs them as administrator.
package setup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// Package is an installer. Its checksum is fixed here, so that nothing but
// the file looked at when this was written is ever run.
type Package struct {
	Name, Version string // as in the programs installed
	URL, SHA256   string
	Size          int64
}

// The checksums are also those in Microsoft's winget-pkgs.
var (
	ViGEmBus = Package{
		Name: "ViGEm Bus Driver", Version: "1.22.0",
		URL:    "https://github.com/nefarius/ViGEmBus/releases/download/v1.22.0/ViGEmBus_1.22.0_x64_x86_arm64.exe",
		SHA256: "89220a7865076b342892f98865f3499fb7c4cfd673159e89d352c360fd014c6a", Size: 6278576,
	}
	HidHide = Package{
		Name: "HidHide", Version: "1.5.230",
		URL:    "https://github.com/nefarius/HidHide/releases/download/v1.5.230.0/HidHide_1.5.230_x64.exe",
		SHA256: "f4bbbcb82e6258641b887c74bc81c4c5f66e4aa811808dfc304347687b7605f6", Size: 8078016,
	}
)

// arguments install without questions, and never restart the computer.
const arguments = "/exenoui /qn /norestart"

var (
	// ErrDeclined means that the user did not allow it.
	ErrDeclined = errors.New("izin admin tidak diberikan")
	errChanged  = errors.New("berkasnya tidak sama dengan yang resmi, jadi tidak dijalankan")
)

// Install installs p. It tells how much is downloaded, in percent, and then
// 100 while the installer runs. restart tells that Windows must be restarted.
func Install(ctx context.Context, p Package, progress func(percent int)) (restart bool, err error) {
	return p.install(ctx, progress, runElevated)
}

func (p Package) install(ctx context.Context, progress func(int), run func(exe, args string) (uint32, error)) (bool, error) {
	dir, err := os.MkdirTemp("", "stikku-setup-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	exe := filepath.Join(dir, path.Base(p.URL))
	if err := p.download(ctx, exe, progress); err != nil {
		return false, err
	}
	// Held open so that nobody can replace what was checked before it ends.
	f, err := lock(exe)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	if hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return false, errChanged
	}
	progress(100)
	code, err := run(exe, arguments)
	if err != nil {
		return false, err
	}
	return outcome(code)
}

// outcome reads the exit code of Windows Installer.
func outcome(code uint32) (restart bool, err error) {
	switch code {
	case 0:
		return false, nil
	case 1641, 3010:
		return true, nil
	case 1602, uint32(windows.ERROR_CANCELLED):
		return false, ErrDeclined
	case 1618:
		return false, errors.New("Windows sedang memasang program lain. Coba lagi setelah selesai")
	}
	return false, fmt.Errorf("pemasang berhenti dengan kode %d", code)
}

func (p Package) download(ctx context.Context, to string, progress func(int)) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("tidak bisa mengunduh: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("tidak bisa mengunduh: server menjawab %s", res.Status)
	}
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	defer f.Close()
	last := -1
	n, err := io.Copy(f, &meter{r: io.LimitReader(res.Body, p.Size+1), read: func(n int64) {
		if v := int(min(n*99/p.Size, 99)); v != last {
			last = v
			progress(v)
		}
	}})
	if err != nil {
		return fmt.Errorf("unduhan terputus: %w", err)
	}
	if n != p.Size {
		return errChanged
	}
	return f.Close()
}

// meter tells how much was read in all.
type meter struct {
	r    io.Reader
	n    int64
	read func(int64)
}

func (m *meter) Read(b []byte) (int, error) {
	n, err := m.r.Read(b)
	m.n += int64(n)
	m.read(m.n)
	return n, err
}

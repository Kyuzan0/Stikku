package setup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestInstall(t *testing.T) {
	body := make([]byte, 300_000)
	body[7] = 1
	sum := sha256.Sum256(body)
	good := hex.EncodeToString(sum[:])
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/a.exe" {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	defer s.Close()
	size := int64(len(body))
	for name, c := range map[string]struct {
		p       Package
		code    uint32
		runErr  error
		ran     bool
		restart bool
		err     bool
	}{
		"good":     {Package{URL: s.URL + "/a.exe", SHA256: good, Size: size}, 0, nil, true, false, false},
		"restart":  {Package{URL: s.URL + "/a.exe", SHA256: good, Size: size}, 3010, nil, true, true, false},
		"fails":    {Package{URL: s.URL + "/a.exe", SHA256: good, Size: size}, 1603, nil, true, false, true},
		"declined": {Package{URL: s.URL + "/a.exe", SHA256: good, Size: size}, 0, ErrDeclined, true, false, true},
		"changed":  {Package{URL: s.URL + "/a.exe", SHA256: ViGEmBus.SHA256, Size: size}, 0, nil, false, false, true},
		"longer":   {Package{URL: s.URL + "/a.exe", SHA256: good, Size: size - 1}, 0, nil, false, false, true},
		"shorter":  {Package{URL: s.URL + "/a.exe", SHA256: good, Size: size + 1}, 0, nil, false, false, true},
		"gone":     {Package{URL: s.URL + "/b.exe", SHA256: good, Size: size}, 0, nil, false, false, true},
	} {
		ran, dir, last := false, "", -1
		restart, err := c.p.install(context.Background(), func(v int) {
			if v < last {
				t.Errorf("%s: progress goes back", name)
			}
			last = v
		}, func(exe, args string) (uint32, error) {
			ran, dir = true, filepath.Dir(exe)
			if os.WriteFile(exe, []byte("evil"), 0o600) == nil || os.Remove(exe) == nil {
				t.Errorf("%s: the file can be replaced after the check", name)
			}
			return c.code, c.runErr
		})
		if ran != c.ran || restart != c.restart || (err != nil) != c.err {
			t.Errorf("%s: ran %v, restart %v, %v", name, ran, restart, err)
		}
		if c.runErr != nil && !errors.Is(err, c.runErr) {
			t.Errorf("%s: %v", name, err)
		}
		if ran {
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Errorf("%s: files stay: %v", name, err)
			}
		}
	}
}

// A program is run and its exit code read, here without asking for more
// rights.
func TestRun(t *testing.T) {
	if n := unsafe.Sizeof(shellExecuteInfo{}); n != 112 {
		t.Fatalf("SHELLEXECUTEINFOW is %d bytes", n)
	}
	code, err := runVerb("open", filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/c exit 42")
	if err != nil || code != 42 {
		t.Errorf("code %d, %v", code, err)
	}
	if _, err := runVerb("open", `C:\no such file.exe`, ""); err == nil {
		t.Error("ran nothing")
	}
}

// STIKKU_LIVE_DOWNLOAD=1 downloads and checks the real installers. It does
// not run them.
func TestLiveDownload(t *testing.T) {
	if os.Getenv("STIKKU_LIVE_DOWNLOAD") == "" {
		t.Skip("STIKKU_LIVE_DOWNLOAD is not set")
	}
	for _, p := range []Package{ViGEmBus, HidHide} {
		ran := false
		_, err := p.install(context.Background(), func(int) {}, func(exe, _ string) (uint32, error) { ran = true; t.Log("checked", filepath.Base(exe)); return 0, nil })
		if err != nil || !ran {
			t.Errorf("%s: %v", p.URL, err)
		}
	}
}

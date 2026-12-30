package setup

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestOlder(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.21.442", "1.22.0", true}, {"1.22.0", "1.22.0", false}, {"1.22.0.0", "1.22", false},
		{"1.5.230", "1.5.99", false}, {"1.4.186.0", "1.5.230", true}, {"2.0", "1.22.0", false}, {"", "1.0", true},
	} {
		if older(c.a, c.b) != c.want {
			t.Errorf("older(%q, %q) = %v", c.a, c.b, !c.want)
		}
	}
	if ViGEmBus.Outdated(Product{}) {
		t.Error("an update for what is not installed")
	}
}

// Reads a list made here, in the user's part of the registry.
func TestFind(t *testing.T) {
	const at = `Software\StikkuTest`
	const a, b, c, d = "{00000000-0000-0000-0000-00000000000A}", "{00000000-0000-0000-0000-00000000000B}", "{00000000-0000-0000-0000-00000000000C}", "{00000000-0000-0000-0000-00000000000D}"
	keys := map[string][3]string{
		a:                      {"ViGEm Bus Driver", "Nefarius Software Solutions e.U.", "1.21.442"},
		b:                      {"ViGEm Bus Driver", "Nefarius Software Solutions e.U.", "1.22.0"},
		c:                      {"ViGEm Bus Driver", "Somebody", "9.0"},
		d:                      {"HidHideous", "Nefarius Software Solutions e.U.", "9.0"},
		"ViGEm Bus Driver 9.0": {"ViGEm Bus Driver", "Nefarius Software Solutions e.U.", "9.0"},
	}
	t.Cleanup(func() {
		for k := range keys {
			registry.DeleteKey(registry.CURRENT_USER, at+`\`+k)
		}
		registry.DeleteKey(registry.CURRENT_USER, at)
	})
	for code, v := range keys {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, at+`\`+code, registry.SET_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		for i, n := range []string{"DisplayName", "Publisher", "DisplayVersion"} {
			if err := k.SetStringValue(n, v[i]); err != nil {
				t.Fatal(err)
			}
		}
		k.Close()
	}
	if got := ViGEmBus.find(registry.CURRENT_USER, at, 0); got != (Product{b, "1.22.0"}) {
		t.Errorf("%+v", got)
	}
	if got := HidHide.find(registry.CURRENT_USER, at, 0); got != (Product{}) {
		t.Errorf("%+v", got)
	}
}

func TestUninstall(t *testing.T) {
	const code = "{00000000-0000-0000-0000-00000000000A}"
	for exit, want := range map[uint32][2]bool{0: {false, false}, 3010: {true, false}, 1605: {false, false}, 1603: {false, true}, 1618: {false, true}} {
		restart, err := uninstall(Product{Code: code}, func(exe, args string) (uint32, error) {
			if !strings.HasSuffix(strings.ToLower(exe), `system32\msiexec.exe`) || args != "/x "+code+" /qn /norestart" {
				t.Errorf("runs %s %s", exe, args)
			}
			return exit, nil
		})
		if restart != want[0] || (err != nil) != want[1] {
			t.Errorf("exit code %d: %v, %v", exit, restart, err)
		}
	}
	for _, bad := range []string{"", code + " /i evil.msi"} {
		if _, err := uninstall(Product{Code: bad}, func(string, string) (uint32, error) { t.Error("ran"); return 0, nil }); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

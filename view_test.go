package main

import (
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"stikku/assets"
	"stikku/internal/config"
	"stikku/internal/engine"
	"stikku/internal/gamepad"
	"stikku/internal/require"
	"stikku/internal/setup"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func sample() gamepad.View {
	n := gamepad.Snapshot{Connected: true, Rate: 250, State: gamepad.State{
		LX: 40, LY: 200, RX: 128, RY: 128, L2: 128, R2: 255, Full: true,
		Buttons: gamepad.Cross | gamepad.L1 | gamepad.R2 | gamepad.R3 | gamepad.Up,
		Battery: gamepad.Battery{Percent: 55, Cable: true},
	}}
	n.State.Touch[0] = gamepad.Touch{Active: true, X: 1919, Y: 941}
	return gamepad.View{Players: [gamepad.MaxPlayers]gamepad.Snapshot{n}}
}

// testApp makes an app whose last settings are in the pointer returned.
func testApp(latest func() gamepad.View, st engine.Status) (*app, *config.Config) {
	got := &config.Config{}
	f := newForm(config.Default(), false, func(c config.Config) { *got = c.Clone() }, func(config.Config) {})
	return newApp(deps{latest: latest, engineStatus: func() engine.Status { return st },
		testRumble: func(int) {}, setLogin: func(bool) error { return errors.New("ditolak") },
		check: func() require.Report { return allReady }, setTheme: func(string) {}, openData: func() error { return nil }, version: "1.2.3"}, f), got
}

func tester(t *testing.T, a *app, tab int) *ui.Tester {
	a.tab.Set(tab)
	tt := ui.NewTester(a.view, 780, 1500)
	t.Cleanup(func() {
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("untracked reads: %v", u)
		}
	})
	return tt
}

func click(t *testing.T, tt *ui.Tester, what string) {
	t.Helper()
	if err := tt.Click(what); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
}

func TestStates(t *testing.T) {
	for _, c := range []struct {
		n    gamepad.View
		want []string
	}{
		{gamepad.View{}, []string{"Menunggu controller…", "Tidak ada controller"}},
		{gamepad.View{Problem: "akses ditolak"}, []string{"Ada masalah", "akses ditolak"}},
		{sample(), []string{"DualShock 4 terhubung", "Silang, L1, R2, R3, Atas"}},
	} {
		a, _ := testApp(func() gamepad.View { return c.n }, engine.Status{})
		tt := tester(t, a, monitorTab)
		for _, w := range c.want {
			if !tt.HasText(w) {
				t.Errorf("no %q in %q", w, tt.Texts())
			}
		}
	}
}

// A controller plugged in, then pulled out, reaches the open window.
func TestFollowsController(t *testing.T) {
	var cur atomic.Pointer[gamepad.View]
	cur.Store(&gamepad.View{})
	a, _ := testApp(func() gamepad.View { return *cur.Load() }, engine.Status{})
	tt := tester(t, a, monitorTab)
	wait := func(text string) {
		t.Helper()
		for range 100 {
			tt.Advance(16 * time.Millisecond)
			if tt.HasText(text) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("no %q in %q", text, tt.Texts())
	}
	n := sample()
	cur.Store(&n)
	wait("DualShock 4 terhubung")
	cur.Store(&gamepad.View{})
	wait("Menunggu controller…")
}

func TestProfiles(t *testing.T) {
	a, got := testApp(two, engine.Status{})
	tt := tester(t, a, controlTab)
	f := a.form
	f.bright.Set(40)
	f.nick.Set("Hitam")
	f.pulse.Set(true)
	tt.Advance(time.Second)
	click(t, tt, "Simpan sebagai profil")
	if !tt.HasText("Isi nama profilnya dulu") {
		t.Error("saved without a name")
	}
	f.saveAs.Set("Balap")
	click(t, tt, "Simpan sebagai profil")
	a.chosen.Set(1)
	tt.Advance(time.Second)
	click(t, tt, "Terapkan ke stick ini")
	click(t, tt, "Save")
	if p := got.Settings(two().Players[1].ID(), 1); p.Brightness != 0.4 || p.Name != "" || p.Pulse {
		t.Errorf("player 2 has %+v", p)
	}
	click(t, tt, "Hapus profil")
	if len(got.Profiles) != 1 || f.profile.Peek() != "Default" {
		t.Errorf("after removing: %+v", got.Profiles)
	}
}

// Each controller is set on its own, and shows its own values when chosen.
func TestOwnSettings(t *testing.T) {
	a, got := testApp(two, engine.Status{})
	tt := tester(t, a, 0)
	first, second := two().Players[0].ID(), two().Players[1].ID()
	before := config.Default()
	click(t, tt, "Atur Stick 2")
	f := a.form
	if a.tab.Peek() != controlTab || f.color.Peek() != s.RGB(255, 0, 0) {
		t.Fatalf("tab %d, color %v", a.tab.Peek(), f.color.Peek())
	}
	f.nick.Set("Merah")
	f.color.Set(s.RGB(1, 2, 3))
	f.bright.Set(30)
	f.rumble.Set(20)
	f.left.Set(25)
	f.keys[1].Set("Y")
	tt.Advance(time.Second)
	if len(got.Devices) != 0 {
		t.Error("saved before Save")
	}
	click(t, tt, "Save")
	p := got.Settings(second, 1)
	if p.Color != [3]uint8{1, 2, 3} || p.Brightness != 0.3 || p.Rumble != 0.2 || p.LeftDeadzone != 0.25 || p.Map[1] != "Y" {
		t.Errorf("saved %+v", p)
	}
	if got.Settings(first, 0) != before.Settings(first, 0) || len(got.Devices) != 1 {
		t.Errorf("player 1 changed too: %+v", got.Devices)
	}
	if !tt.HasText("Stick 2 · Merah") {
		t.Errorf("no name in %q", tt.Texts())
	}
	click(t, tt, "Stick 1")
	if f.bright.Peek() != 100 || f.keys[1].Peek() != "A" || f.nick.Peek() != "" {
		t.Errorf("player 1 shows %v, %q, %q", f.bright.Peek(), f.keys[1].Peek(), f.nick.Peek())
	}
	click(t, tt, "Stick 2 · Merah")
	if f.bright.Peek() != 30 || len(got.Devices) != 1 {
		t.Errorf("player 2 shows %v; %+v", f.bright.Peek(), got.Devices)
	}
}

var allReady = require.Report{Windows: "Windows 11 (build 26100)", XInput: true, Bluetooth: true, ViGEm: require.Ready, HidHide: require.Ready}

// settingsTester opens the tab and waits for the check.
func settingsTester(t *testing.T, a *app) *ui.Tester {
	t.Helper()
	tt := tester(t, a, settingTab)
	for range 200 {
		tt.Advance(16 * time.Millisecond)
		if a.found.Peek().done {
			tt.Advance(100 * time.Millisecond)
			return tt
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the check does not end")
	return nil
}

// The app's settings wait for Save as those of controllers do.
func TestAppSettings(t *testing.T) {
	a, got := testApp(sample, engine.Status{})
	theme, logins := "none", 0
	a.setTheme = func(s string) { theme = s }
	a.setLogin = func(bool) error { logins++; return nil }
	tt := settingsTester(t, a)
	f := a.form
	edit := func() {
		click(t, tt, "Tampil sebagai controller Xbox 360")
		click(t, tt, "Sembunyikan stick asli dari game")
		click(t, tt, "Jalankan saat Windows dimulai")
		click(t, tt, "Tetap berjalan di tray saat jendela ditutup")
		f.low.Set(35)
		click(t, tt, "Gelap")
		if theme != "dark" || len(got.Profiles) != 0 || logins != 0 || !f.appDirty.Peek() {
			t.Fatalf("theme %q, saved %+v, logins %d", theme, got, logins)
		}
	}
	edit()
	click(t, tt, "Reset")
	if theme != "" || f.emulate.Peek() || f.low.Peek() != 20 || f.appDirty.Peek() {
		t.Errorf("not reset: theme %q", theme)
	}
	for _, leave := range []func(){func() { a.tab.Set(0) }, func() { a.leave() }} {
		edit()
		leave()
		tt.Advance(time.Second)
		if theme != "" || f.emulate.Peek() || f.login.Peek() || f.appDirty.Peek() || len(got.Profiles) != 0 {
			t.Error("edits stay after leaving")
		}
		a.tab.Set(settingTab)
		tt.Advance(time.Second)
	}
	edit()
	click(t, tt, "Save")
	if !got.Emulate || !got.Hide || got.CloseToTray || got.LowBelow != 0.35 || got.Theme != "dark" || logins != 1 || f.appDirty.Peek() {
		t.Errorf("saved %+v, logins %d", got, logins)
	}
	if !tt.HasText("Stikku 1.2.3") {
		t.Error("no version")
	}
}

// What Windows refuses goes back, and the rest is saved.
func TestLoginRefused(t *testing.T) {
	a, got := testApp(sample, engine.Status{})
	tt := settingsTester(t, a)
	click(t, tt, "Jalankan saat Windows dimulai")
	click(t, tt, "Tetap berjalan di tray saat jendela ditutup")
	click(t, tt, "Save")
	if !tt.HasText("ditolak") || a.form.login.Peek() || a.form.appDirty.Peek() || got.CloseToTray || len(got.Profiles) == 0 {
		t.Errorf("login %v, dirty %v, saved %+v", a.form.login.Peek(), a.form.appDirty.Peek(), got)
	}
}

func TestNeeds(t *testing.T) {
	a, _ := testApp(sample, engine.Status{})
	a.check = func() require.Report {
		return require.Report{Windows: "Windows 11 (build 26100)", XInput: true, HidHide: require.Stopped, Conflict: "DS4Windows"}
	}
	tt := settingsTester(t, a)
	for _, w := range []string{"3 belum siap", "Tidak ditemukan", "Belum terpasang", "Buka halaman resmi ViGEmBus", "Belum aktif", "Restart komputer dulu", "DS4Windows sedang berjalan", "Butuh ViGEmBus. Klik Install di Cek kebutuhan."} {
		if !tt.HasText(w) {
			t.Errorf("no %q in %q", w, tt.Texts())
		}
	}
	if tt.HasText("Buka halaman resmi HidHide") {
		t.Error("offers what is installed")
	}
	tt.Click("Tampil sebagai controller Xbox 360")
	tt.Advance(time.Second)
	if a.form.emulate.Peek() {
		t.Error("turned on without the driver")
	}
	if n := needOf(2, require.Report{}, true, false); n.grade != bad {
		t.Error("a driver in use that is missing is no problem")
	}
	if n := needOf(2, allReady, true, true); n.grade != met || n.get {
		t.Errorf("%+v", n)
	}
}

// With the driver gone, what is on can still be turned off.
func TestTurnOffWithoutDriver(t *testing.T) {
	a, got := testApp(sample, engine.Status{PadError: "driver ViGEmBus belum terpasang"})
	a.form.cfg.Emulate = true
	a.form.emulate.Set(true)
	a.check = func() require.Report { return require.Report{} }
	tt := settingsTester(t, a)
	if !tt.HasText("driver ViGEmBus belum terpasang") {
		t.Errorf("no error in %q", tt.Texts())
	}
	click(t, tt, "Tampil sebagai controller Xbox 360")
	click(t, tt, "Save")
	if got.Emulate || len(got.Profiles) == 0 {
		t.Error("still on")
	}
}

// Opening the window changes no setting, neither the app's nor Windows'.
func TestOpeningChangesNothing(t *testing.T) {
	for _, login := range []bool{false, true} {
		c := config.Default()
		c.Emulate, c.Hide = true, true
		f := newForm(c, login, func(config.Config) { t.Error("settings changed") },
			func(config.Config) { t.Error("settings previewed") })
		a := newApp(deps{latest: sample, engineStatus: func() engine.Status { return engine.Status{} },
			testRumble: func(int) {}, setLogin: func(bool) error { t.Error("login item changed"); return nil },
			check: func() require.Report { return require.Report{} }, setTheme: func(string) { t.Error("theme changed") }}, f)
		for tab := range 5 {
			tt := tester(t, a, tab)
			tt.Advance(time.Second)
		}
	}
}

func TestStore(t *testing.T) {
	st := &store{path: filepath.Join(t.TempDir(), "c.json")}
	c := config.Default()
	c.Emulate = true
	st.save(c)
	st.flush()
	if got, err := config.Load(st.path); err != nil || !reflect.DeepEqual(got, c) {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestLowBattery(t *testing.T) {
	var l lowBattery
	at := func(p int, cable bool) gamepad.Snapshot {
		return gamepad.Snapshot{Connected: true, State: gamepad.State{Full: true, Battery: gamepad.Battery{Percent: p, Cable: cable}}}
	}
	for i, c := range []struct {
		n    gamepad.Snapshot
		want bool
	}{
		{at(55, false), false}, {at(15, false), true}, {at(5, false), false}, {gamepad.Snapshot{}, false},
		{at(25, false), false}, {at(15, false), false}, // the reading wavers
		{at(15, true), false}, {at(15, false), true},
	} {
		if got := l.check(c.n, 20); got != c.want {
			t.Errorf("step %d: %v", i, got)
		}
	}
}

// DS4_SHOT=dir draws each tab to a file there.
func TestShot(t *testing.T) {
	dir := os.Getenv("DS4_SHOT")
	if dir == "" {
		t.Skip("DS4_SHOT is not set")
	}
	for n := range 5 * (int(gamepad.Xbox) + 1) {
		tab, kind := n%5, gamepad.Kind(n/5)
		a, _ := testApp(func() gamepad.View { return ofKind(kind) }, engine.Status{Pads: [gamepad.MaxPlayers]bool{true, true}, Saving: [gamepad.MaxPlayers]bool{false, true}})
		a.tab.Set(tab)
		a.form.cfg.Emulate = true
		a.form.emulate.Set(true)
		a.form.cfg.SetSettings(two().Players[1].ID(), config.Profile{Name: "Stick merah", Color: [3]uint8{255, 0, 0}, Brightness: 0.4, Rumble: 0.6, Save: true, SaveBelow: 0.5, IdleMinutes: 10, Map: config.Default().Profiles[0].Map})
		a.chosen.Set(1)
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("kind%d-tab%d.png", kind, tab)))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, ui.Render(a.view, 744, 660, 1)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

func TestDisconnect(t *testing.T) {
	a, _ := testApp(func() gamepad.View { return two() }, engine.Status{})
	got := make(chan uint64, 1)
	a.disconnect = func(address uint64) error { got <- address; return errors.New("radio mati") }
	tt := tester(t, a, 0)
	if tt.Click("Putuskan Stick 1") == nil {
		t.Error("offered over USB")
	}
	click(t, tt, "Putuskan Stick 2")
	if address := <-got; address != 0xA1B2 {
		t.Errorf("address %x", address)
	}
	for range 100 {
		tt.Advance(16 * time.Millisecond)
		if tt.HasText("Gagal memutuskan Stick 2: radio mati") && !a.busy[1].Peek() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("the failure is not shown: %q", tt.Texts())
}

// two has player 1 on a cable and player 2 on Bluetooth.
func two() gamepad.View {
	v := sample()
	v.Players[0].Address = 0xC3
	p := v.Players[0]
	p.Transport, p.Address, p.Rate = gamepad.Bluetooth, 0xA1B2, 75
	p.State.Buttons, p.State.Battery = gamepad.Triangle, gamepad.Battery{Percent: 35}
	v.Players[1] = p
	return v
}

func TestList(t *testing.T) {
	a, _ := testApp(two, engine.Status{})
	shaken := -1
	a.testRumble = func(i int) { shaken = i }
	tt := tester(t, a, 0)
	for _, w := range []string{"2 controller terhubung", "Stick 1", "55% · Sedang di-charge", "Stick 2", "DualShock 4 · Bluetooth · 75/detik", "35% · Tidak di-charge"} {
		if !tt.HasText(w) {
			t.Errorf("no %q in %q", w, tt.Texts())
		}
	}
	if !tt.HasText("Stick 4") || !tt.HasText("Kosong") || tt.Click("Atur Stick 3") == nil {
		t.Error("free places are not shown as such")
	}
	a.tab.Set(monitorTab)
	tt.Advance(500 * time.Millisecond)
	click(t, tt, "Stick 2")
	if !tt.HasText("Tombol: Segitiga") {
		t.Errorf("player 2 is not shown: %q", tt.Texts())
	}
	a.tab.Set(0)
	tt.Advance(500 * time.Millisecond)
	click(t, tt, "Getarkan Stick 2")
	if shaken != 1 {
		t.Errorf("shook %d", shaken)
	}
	// The one shown goes: the other is shown.
	if v := sample(); shown(v, 1) != 0 {
		t.Error("shows nobody")
	}
}

// The app opens on the list, with every place there before any controller is.
func TestListWhileEmpty(t *testing.T) {
	a, _ := testApp(func() gamepad.View { return gamepad.View{} }, engine.Status{})
	tt := ui.NewTester(a.view, 780, 700)
	for _, w := range []string{"Daftar controller", "Stick 1", "Stick 4", "Kosong", "Menyambungkan stick"} {
		if !tt.HasText(w) {
			t.Errorf("no %q in %q", w, tt.Texts())
		}
	}
}

func TestChargeText(t *testing.T) {
	for want, st := range map[string]gamepad.State{
		"Membaca baterai…":              {},
		"100% · Penuh, masih di-charge": {Full: true, Battery: gamepad.Battery{Percent: 100, Cable: true, Full: true}},
		"Gangguan pengisian":            {Full: true, Battery: gamepad.Battery{Cable: true, Fault: true}},
		"5% · Tidak di-charge":          {Full: true, Battery: gamepad.Battery{Percent: 5}},
	} {
		if got := chargeText(gamepad.Snapshot{Connected: true, State: st}); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// Edits show on the controller at once, but only Save keeps them.
func TestPreview(t *testing.T) {
	id := two().Players[0].ID()
	for name, leave := range map[string]func(*testing.T, *app, *ui.Tester){
		"reset":       func(t *testing.T, a *app, tt *ui.Tester) { click(t, tt, "Reset") },
		"other tab":   func(t *testing.T, a *app, tt *ui.Tester) { a.tab.Set(0) },
		"other stick": func(t *testing.T, a *app, tt *ui.Tester) { click(t, tt, "Stick 2") },
		"close":       func(t *testing.T, a *app, tt *ui.Tester) { a.leave() },
	} {
		t.Run(name, func(t *testing.T) {
			a, got := testApp(two, engine.Status{})
			var used config.Config
			a.form.preview = func(c config.Config) { used = c.Clone() }
			tt := tester(t, a, controlTab)
			f := a.form
			f.bright.Set(40)
			tt.Advance(time.Second)
			if used.Settings(id, 0).Brightness != 0.4 || len(got.Profiles) != 0 {
				t.Fatalf("not previewed, or saved: %+v", used.Devices)
			}
			// The keys belong to the same settings.
			a.tab.Set(keysTab)
			tt.Advance(time.Second)
			f.keys[1].Set("Y")
			tt.Advance(time.Second)
			if p := used.Settings(id, 0); p.Brightness != 0.4 || p.Map[1] != "Y" {
				t.Errorf("lost edits: %+v", p)
			}
			leave(t, a, tt)
			tt.Advance(time.Second)
			if p := used.Settings(id, 0); p.Brightness != 1 || p.Map[1] != "A" || f.dirty.Peek() || len(got.Profiles) != 0 {
				t.Errorf("not back: %+v", p)
			}
			if name != "other stick" && f.bright.Peek() != 100 {
				t.Errorf("the slider shows %v", f.bright.Peek())
			}
		})
	}
}

// What was saved is what a later reset goes back to.
func TestResetAfterSave(t *testing.T) {
	a, got := testApp(two, engine.Status{})
	tt := tester(t, a, controlTab)
	a.form.bright.Set(40)
	tt.Advance(time.Second)
	click(t, tt, "Save")
	a.form.bright.Set(70)
	tt.Advance(time.Second)
	click(t, tt, "Reset")
	if a.form.bright.Peek() != 40 || got.Settings(two().Players[0].ID(), 0).Brightness != 0.4 {
		t.Errorf("shows %v, saved %+v", a.form.bright.Peek(), got.Devices)
	}
}

func TestIconsForState(t *testing.T) {
	at := func(b gamepad.Battery) gamepad.Snapshot {
		return gamepad.Snapshot{Connected: true, State: gamepad.State{Full: true, Battery: b}}
	}
	for want, n := range map[*ui.SVG]gamepad.Snapshot{
		batteryIcons[1]: at(gamepad.Battery{Percent: 25}), batteryIcons[3]: at(gamepad.Battery{Percent: 75}),
		batteryIcons[4]: at(gamepad.Battery{Percent: 95}), iconCharging: at(gamepad.Battery{Percent: 5, Cable: true}),
	} {
		if batteryIcon(n) != want {
			t.Errorf("wrong icon for %+v", n.State.Battery)
		}
	}
	tray := func(n ...gamepad.Snapshot) *byte {
		var v gamepad.View
		copy(v.Players[:], n)
		return &trayIcon(v, 20)[0]
	}
	low, fine := at(gamepad.Battery{Percent: 15}), at(gamepad.Battery{Percent: 75})
	if tray() != &assets.TrayIdle[0] || tray(fine) != &assets.TrayOn[0] || tray(fine, low) != &assets.TrayLow[0] ||
		tray(at(gamepad.Battery{Percent: 15, Cable: true})) != &assets.TrayOn[0] {
		t.Error("wrong icon in the tray")
	}
}

func TestMeasure(t *testing.T) {
	a, got := testApp(two, engine.Status{})
	a.calibrate = func(i int) (engine.Motor, engine.Motor, error) {
		if i != 1 {
			t.Errorf("measured %d", i)
		}
		return engine.Graded, engine.OnOff, nil
	}
	tt := tester(t, a, controlTab)
	a.chosen.Set(1)
	tt.Advance(time.Second)
	click(t, tt, "Sesuaikan otomatis")
	for range 100 {
		if tt.Advance(16 * time.Millisecond); !a.measuring.Peek() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.form.pulse.Peek() || !a.form.small.Peek() || !tt.HasText("motor kecil hanya bisa nyala/mati") {
		t.Errorf("%q", tt.Texts())
	}
	click(t, tt, "Save")
	if p := got.Settings(two().Players[1].ID(), 1); p.Pulse || !p.PulseSmall {
		t.Errorf("%+v", p)
	}
}

// ofKind has player 2 with another kind of controller.
func ofKind(k gamepad.Kind) gamepad.View {
	v := two()
	p := &v.Players[1]
	p.Kind = k
	if k == gamepad.Xbox {
		p.Transport, p.Address, p.Instance = gamepad.Wireless, 0, "XINPUT-2"
		p.State.Battery = gamepad.Battery{Unknown: true}
	}
	return v
}

// Only what a controller can do is offered, with the names on its buttons.
func TestKinds(t *testing.T) {
	const light, pulse, deadzone = "Warna lampu", "Mode pulsa motor besar", "Deadzone"
	native := "Game membaca controller Xbox langsung"
	for _, c := range []struct {
		kind      gamepad.Kind
		has, not  []string
		keys      []string
		otherKeys []string
	}{
		{gamepad.DualShock4, []string{light, pulse, deadzone}, []string{native}, []string{"Silang", "Share"}, []string{"Create", "ZL"}},
		{gamepad.DualSense, []string{light, pulse, deadzone}, []string{native}, []string{"Silang", "Create"}, []string{"ZL"}},
		{gamepad.SwitchPro, []string{deadzone, "Kekuatan getaran"}, []string{native, light, pulse}, []string{"ZL", "Capture"}, []string{"Silang"}},
		{gamepad.Xbox, []string{native, "Nama stick"}, []string{light, pulse, deadzone, "Kekuatan getaran"}, []string{native}, []string{"Silang", "LB"}},
	} {
		a, got := testApp(func() gamepad.View { return ofKind(c.kind) }, engine.Status{})
		a.chosen.Set(1)
		tt := tester(t, a, controlTab)
		check := func(has, not []string) {
			t.Helper()
			for _, w := range has {
				if !tt.HasText(w) {
					t.Errorf("%v: no %q in %q", c.kind, w, tt.Texts())
				}
			}
			for _, w := range not {
				if tt.HasText(w) {
					t.Errorf("%v: offers %q", c.kind, w)
				}
			}
		}
		check(c.has, c.not)
		// What is not shown is not changed by saving the rest.
		a.form.nick.Set("Baru")
		tt.Advance(time.Second)
		click(t, tt, "Save")
		want := (&config.Config{Profiles: config.Default().Profiles}).Settings("", 1)
		want.Name = "Baru"
		if p := got.Settings(ofKind(c.kind).Players[1].ID(), 1); p != want {
			t.Errorf("%v: saved %+v", c.kind, p)
		}
		a.tab.Set(keysTab)
		tt.Advance(time.Second)
		check(c.keys, c.otherKeys)
	}
}

// The settings are drawn as on a computer without the drivers.
func TestShotSettings(t *testing.T) {
	dir := os.Getenv("DS4_SHOT")
	if dir == "" {
		t.Skip("DS4_SHOT is not set")
	}
	a, _ := testApp(two, engine.Status{})
	a.tab.Set(settingTab)
	a.found.Set(found{true, require.Report{Windows: allReady.Windows, XInput: true, Bluetooth: true,
		ViGEm: require.Ready, ViGEmProduct: setup.Product{Code: "x", Version: "1.21.442"}}})
	a.confirming.Set(2)
	f, err := os.Create(filepath.Join(dir, "settings.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, ui.Render(a.view, 744, 1350, 1)); err != nil {
		t.Fatal(err)
	}
}

func TestInstallDriver(t *testing.T) {
	var ready atomic.Bool
	a, _ := testApp(sample, engine.Status{})
	a.check = func() require.Report {
		r := allReady
		if !ready.Load() {
			r.ViGEm = require.Missing
		}
		return r
	}
	var fail error
	step := make(chan int)
	a.install = func(i int, progress func(int)) (bool, error) {
		if i != 2 || drivers[i].URL == "" {
			t.Errorf("installs %d", i)
		}
		progress(<-step)
		progress(<-step)
		<-step
		ready.Store(fail == nil)
		return false, fail
	}
	tt := settingsTester(t, a)
	wait := func(text string) {
		t.Helper()
		for range 200 {
			if tt.Advance(16 * time.Millisecond); tt.HasText(text) {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("no %q in %q", text, tt.Texts())
	}
	if tt.Click("Install HidHide") == nil {
		t.Error("offers what is there")
	}
	for _, fail = range []error{errors.New("izin admin tidak diberikan"), nil} {
		click(t, tt, "Install ViGEmBus")
		step <- 40
		wait("Mengunduh 40%")
		tt.Click("Install ViGEmBus") // does nothing meanwhile
		step <- 100
		wait("Pilih Yes kalau Windows meminta izin")
		step <- 0
		if fail != nil {
			wait("ViGEmBus gagal dipasang: izin admin tidak diberikan.")
		}
	}
	wait("ViGEmBus terpasang.")
	if tt.Click("Install ViGEmBus") == nil {
		t.Error("still offered")
	}
	// The switch it was needed for is within reach.
	click(t, tt, "Tampil sebagai controller Xbox 360")
	if !a.form.emulate.Peek() {
		t.Error("the switch stays locked")
	}
}

func TestUpdateAndRemoveDriver(t *testing.T) {
	const code = "{00000000-0000-0000-0000-00000000000A}"
	var now atomic.Pointer[require.Report]
	set := func(change func(*require.Report)) {
		r := allReady
		r.ViGEmProduct = setup.Product{Code: code, Version: "1.21.442"}
		change(&r)
		now.Store(&r)
	}
	set(func(*require.Report) {})
	a, got := testApp(sample, engine.Status{})
	a.form.cfg.Emulate, a.form.cfg.Hide = true, true
	a.form.appShow(a.form.appSaved())
	a.check = func() require.Report { return *now.Load() }
	a.install = func(i int, _ func(int)) (bool, error) {
		set(func(r *require.Report) { r.ViGEmProduct.Version = drivers[i].Version })
		return false, nil
	}
	var fail error
	removed := 0
	a.uninstall = func(i int) (bool, error) {
		if removed++; i != 2 {
			t.Errorf("removes %d", i)
		}
		if fail == nil {
			set(func(r *require.Report) { r.ViGEm, r.ViGEmProduct = require.Missing, setup.Product{} })
		}
		return true, fail
	}
	tt := settingsTester(t, a)
	wait := func(text string) {
		t.Helper()
		for range 200 {
			if tt.Advance(16 * time.Millisecond); tt.HasText(text) {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("no %q in %q", text, tt.Texts())
	}
	wait("Versi 1.21.442, tersedia 1.22.0.")
	if tt.Click("Hapus HidHide") == nil {
		t.Error("offers to remove what Windows does not list")
	}
	click(t, tt, "Update ViGEmBus")
	wait("Versi 1.22.0.")
	if tt.Click("Update ViGEmBus") == nil {
		t.Error("an update of the newest")
	}
	click(t, tt, "Hapus ViGEmBus")
	if !tt.HasText("Hapus ViGEmBus dari komputer?") {
		t.Error("does not ask")
	}
	click(t, tt, "Batal")
	if removed != 0 || tt.HasText("Hapus ViGEmBus dari komputer?") {
		t.Error("goes on after Batal")
	}
	fail = errors.New("izin admin tidak diberikan")
	click(t, tt, "Hapus ViGEmBus")
	click(t, tt, "Ya, hapus ViGEmBus")
	wait("ViGEmBus gagal dihapus: izin admin tidak diberikan.")
	if !a.form.cfg.Emulate || len(got.Profiles) != 0 {
		t.Error("turned off though the driver stays")
	}
	fail = nil
	click(t, tt, "Hapus ViGEmBus")
	click(t, tt, "Ya, hapus ViGEmBus")
	wait("ViGEmBus dihapus. Restart komputer")
	if got.Emulate || !got.Hide || a.form.emulate.Peek() || a.form.appDirty.Peek() || len(got.Profiles) == 0 {
		t.Errorf("after removing: %+v, dirty %v", got, a.form.appDirty.Peek())
	}
	if tt.Click("Hapus ViGEmBus") == nil || tt.Click("Install ViGEmBus") != nil {
		t.Error("wrong buttons after removing")
	}
}

func TestVBCableInRequirements(t *testing.T) {
	a, _ := testApp(func() gamepad.View { return sample() }, engine.Status{})
	r := allReady
	a.check = func() require.Report { return r }
	tt := tester(t, a, settingTab)
	a.found.Set(found{true, r})
	tt.Advance(time.Second)
	for _, label := range []string{"VB-CABLE", "Unduh VB-CABLE", "Belum terpasang"} {
		if !tt.HasText(label) {
			t.Errorf("VB-CABLE setup option missing %q", label)
		}
	}
	click(t, tt, "Install VB-CABLE")
	if !reflect.DeepEqual(tt.OpenedURLs(), []string{cableDownload}) {
		t.Fatal(tt.OpenedURLs())
	}
	r.VBCable = require.Stopped
	a.found.Set(found{true, r})
	tt.Advance(time.Second)
	if tt.HasText("Unduh VB-CABLE") || !tt.HasText("Belum aktif") {
		t.Error("installed but inactive VB-CABLE should be checked or restarted")
	}
	click(t, tt, "Update VB-CABLE")
	click(t, tt, "Uninstall VB-CABLE")
	if !reflect.DeepEqual(tt.OpenedURLs(), []string{cableDownload, vbCableURL, windowsApps}) {
		t.Fatal(tt.OpenedURLs())
	}
	tt.FailOpenURL(errors.New("unavailable"))
	click(t, tt, "Uninstall VB-CABLE")
	if !a.installed.Get().failed {
		t.Fatal("missing Windows settings error")
	}
	r.VBCable = require.Ready
	a.found.Set(found{true, r})
	tt.Advance(time.Second)
	if tt.HasText("Unduh VB-CABLE") || needOf(cableNeed, r, false, false).grade != met {
		t.Error("active VB-CABLE should be ready without another installation")
	}
	var states [gamepad.MaxPlayers]audioStatus
	states[0].Running = true
	a.audioState.Set(states)
	tt.Advance(time.Second)
	if tt.Click("Uninstall VB-CABLE") == nil || tt.Click("Update VB-CABLE") == nil {
		t.Fatal("active audio must block driver changes")
	}
	a.audioState.Set([gamepad.MaxPlayers]audioStatus{})
	r.VBCableError = "endpoint unavailable"
	a.found.Set(found{true, r})
	tt.Advance(time.Second)
	if tt.Click("Install VB-CABLE") == nil || tt.Click("Uninstall VB-CABLE") == nil {
		t.Fatal("unknown state must not offer changes")
	}
}

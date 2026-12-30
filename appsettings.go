package main

import (
	"fmt"
	"math"
	"time"

	"stikku/internal/engine"
	"stikku/internal/require"
	"stikku/internal/setup"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	vigemURL   = "https://github.com/nefarius/ViGEmBus/releases/tag/v1.22.0"
	hidhideURL = "https://github.com/nefarius/HidHide/releases/latest"
	vbCableURL = "https://vb-audio.com/Cable/"
)

// themes are config.Config's, in the order offered.
var themes = []string{"", "light", "dark"}

// appSettings are those of the app itself, as in the form.
type appSettings struct {
	emulate, hide, tray, battery, login bool
	low                                 float64 // percent
	theme                               int     // in themes
}

func (f *form) appSaved() appSettings {
	a := appSettings{emulate: f.cfg.Emulate, hide: f.cfg.Hide, tray: f.cfg.CloseToTray, battery: f.cfg.LowBattery,
		login: f.loginNow, low: math.Round(f.cfg.LowBelow * 100)}
	for i, t := range themes {
		if t == f.cfg.Theme {
			a.theme = i
		}
	}
	return a
}

func (f *form) appRead() appSettings {
	return appSettings{f.emulate.Get(), f.hide.Get(), f.tray.Get(), f.battery.Get(), f.login.Get(), f.low.Get(), f.theme.Get()}
}

func (f *form) appShow(a appSettings) {
	f.emulate.Set(a.emulate)
	f.hide.Set(a.hide)
	f.tray.Set(a.tray)
	f.battery.Set(a.battery)
	f.login.Set(a.login)
	f.low.Set(a.low)
	f.theme.Set(a.theme)
}

// appWatch follows edits. Only the theme shows before it is saved.
func (f *form) appWatch(setTheme func(string)) {
	ui.Watch(f.appRead, func(a, _ appSettings) { f.appDirty.Set(a != f.appSaved()) })
	shown := f.theme.Peek()
	ui.Watch(f.theme.Get, func(i, _ int) {
		if i != shown {
			shown = i
			setTheme(themes[i])
		}
	})
}

func (f *form) appReset() {
	if f.appDirty.Peek() {
		f.appShow(f.appSaved())
	}
	f.loginErr.Set("")
}

func (f *form) appSave(setLogin func(bool) error) {
	a := f.appRead()
	f.loginErr.Set("")
	if a.login != f.loginNow {
		if err := setLogin(a.login); err != nil {
			f.loginErr.Set("Mulai bersama Windows tidak bisa diubah: " + err.Error())
			f.login.Set(f.loginNow)
		} else {
			f.loginNow = a.login
		}
	}
	f.cfg.Emulate, f.cfg.Hide, f.cfg.CloseToTray, f.cfg.LowBattery = a.emulate, a.hide, a.tray, a.battery
	f.cfg.LowBelow, f.cfg.Theme = a.low/100, themes[a.theme]
	f.appDirty.Set(false)
	f.bump()
	f.changed(f.cfg)
	if f.dirty.Peek() {
		f.preview(f.withDraft())
	}
}

// lowPercent is the charge from which a battery is low.
func (f *form) lowPercent() int {
	f.rev.Get()
	return int(math.Round(f.cfg.LowBelow * 100))
}

// saveBar has the buttons to keep or drop edits.
func saveBar(dirty *ui.Signal[bool], reset, save func()) {
	clean := func() bool { return !dirty.Get() }
	ui.Row().Style(line, s.NoShrink(true)).Children(func() {
		ui.Text(func() string {
			if dirty.Get() {
				return "Belum disimpan. Kembali seperti semula kalau ditinggalkan."
			}
			return "Semua setelan tersimpan"
		}).Style(muted, s.Grow(1), s.Width(0))
		button(iconReset, "Reset", "Reset").Disabled(clean).OnClick(reset)
		primaryButton(iconSave, "Save").Disabled(clean).OnClick(save)
	})
}

// found is what the check of the computer gave, once done.
type found struct {
	done bool
	require.Report
}

// grade is how a need is met.
type grade uint8

const (
	met grade = iota
	unmet
	bad // unmet, and something turned on needs it
)

// need is one line of the check.
type need struct {
	grade          grade
	status, detail string
	get            bool // it can be installed
}

func driverNeed(st require.State, used bool, what string) need {
	n := need{detail: what}
	switch st {
	case require.Ready:
		n.status = "Siap"
		return n
	case require.Stopped:
		n.status, n.detail = "Belum aktif", what+" Restart komputer dulu."
	default:
		n.status, n.get = "Belum terpasang", true
	}
	n.grade = unmet
	if used {
		n.grade = bad
	}
	return n
}

const (
	cableNeed = 4
	needs     = 5
)

var needNames = [needs]string{"Windows", "Bluetooth", "ViGEmBus", "HidHide", "VB-CABLE"}

// drivers are the needs that can be installed.
var drivers = map[int]setup.Package{2: setup.ViGEmBus, 3: setup.HidHide}

// needPages are the official pages of what can be installed.
var needPages = [needs]string{2: vigemURL, 3: hidhideURL, cableNeed: vbCableURL}

// needOf tells of the need i, given which settings are on.
func needOf(i int, r require.Report, emulate, hide bool) need {
	switch i {
	case 0:
		if !r.XInput {
			return need{unmet, "Kurang", r.Windows + ". Stick Xbox tidak bisa dibaca karena XInput tidak ada.", false}
		}
		return need{met, "Siap", r.Windows, false}
	case 1:
		if !r.Bluetooth {
			return need{unmet, "Tidak ditemukan", "Adaptor tidak ada atau sedang mati. Hanya perlu untuk stick tanpa kabel.", false}
		}
		return need{met, "Siap", "Untuk stick tanpa kabel", false}
	case 2:
		return driverNeed(r.ViGEm, emulate, "Driver untuk tampil sebagai controller Xbox 360.")
	case cableNeed:
		purpose := "Opsional untuk mode Output Windows di tab Audio."
		if r.VBCableVersion != "" {
			purpose += " Driver " + r.VBCableVersion + "."
		}
		if r.VBCableError != "" {
			return need{unmet, "Tidak bisa diperiksa", purpose + " " + r.VBCableError, false}
		}
		switch r.VBCable {
		case require.Ready:
			return need{met, "Siap", purpose, false}
		case require.Stopped:
			return need{unmet, "Belum aktif", purpose + " Setelah memasang, restart Windows. Jika sudah restart, periksa apakah CABLE Input aktif di pengaturan suara.", false}
		}
		return need{unmet, "Belum terpasang", purpose + " Unduh paket resmi, ekstrak ZIP, jalankan VBCABLE_Setup_x64.exe sebagai administrator, lalu restart Windows.", true}
	}
	return driverNeed(r.HidHide, emulate && hide, "Driver untuk menyembunyikan stick asli dari game.")
}

// checkAgain looks at the computer while the tab is shown, so that a driver
// just installed is noticed.
func (a *app) checkAgain() {
	c := ui.Current()
	stop := make(chan struct{})
	ui.OnCleanup(func() { close(stop) })
	go func() {
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for {
			r := found{true, a.check()}
			c.Post(func() {
				if a.installed.Peek().i == cableNeed && a.found.Peek().VBCable != r.VBCable {
					a.installed.Set(installNote{})
				}
				a.found.Set(r)
			})
			select {
			case <-stop:
				return
			case <-t.C:
			}
		}
	}()
}

// product returns what is installed of the driver i.
func product(i int, r require.Report) setup.Product {
	switch i {
	case 2:
		return r.ViGEmProduct
	case 3:
		return r.HidHideProduct
	}
	return setup.Product{}
}

// installNote tells how changing the driver i goes.
type installNote struct {
	i      int
	text   string
	failed bool
}

// changeDriver installs or removes the driver i. One runs at a time, as
// Windows allows no more.
func (a *app) changeDriver(i int, start, failed string, do func(tell func(string)) (bool, error), done func(restart bool, r require.Report) installNote) {
	c := ui.Current()
	a.confirming.Set(-1)
	a.installing.Set(true)
	a.installed.Set(installNote{i, start, false})
	go func() {
		restart, err := do(func(text string) {
			c.Post(func() { a.installed.Set(installNote{i, text, false}) })
		})
		r := found{true, a.check()}
		c.Post(func() {
			a.installing.Set(false)
			a.found.Set(r)
			if err != nil {
				a.installed.Set(installNote{i, failed + ": " + err.Error() + ".", true})
				return
			}
			a.installed.Set(done(restart, r.Report))
		})
	}()
}

const askAdmin = " Pilih Yes kalau Windows meminta izin."

// setupDriver installs the driver i, or its newer version.
func (a *app) setupDriver(i int) {
	name := needNames[i]
	a.changeDriver(i, "Menghubungi server…", name+" gagal dipasang", func(tell func(string)) (bool, error) {
		return a.install(i, func(percent int) {
			if percent < 100 {
				tell(fmt.Sprintf("Mengunduh %d%%", percent))
			} else {
				tell("Memasang…" + askAdmin)
			}
		})
	}, func(restart bool, r require.Report) installNote {
		switch {
		case restart:
			return installNote{i, name + " terpasang. Restart komputer untuk mengaktifkannya.", false}
		case needOf(i, r, false, false).get:
			return installNote{i, "Pemasang selesai, tapi " + name + " belum ditemukan. Coba restart komputer.", true}
		}
		return installNote{i, name + " terpasang.", false}
	})
}

// removeDriver removes the driver i and turns off what needs it.
func (a *app) removeDriver(i int) {
	name, f := needNames[i], a.form
	a.changeDriver(i, "Menghapus…"+askAdmin, name+" gagal dihapus", func(func(string)) (bool, error) {
		return a.uninstall(i)
	}, func(restart bool, _ require.Report) installNote {
		on, sig := &f.cfg.Emulate, f.emulate
		if i == 3 {
			on, sig = &f.cfg.Hide, f.hide
		}
		sig.Set(false)
		if *on {
			*on = false
			f.changed(f.cfg)
			if f.dirty.Peek() {
				f.preview(f.withDraft())
			}
		}
		f.appDirty.Set(f.appRead() != f.appSaved())
		if restart {
			return installNote{i, name + " dihapus. Restart komputer untuk menuntaskannya.", false}
		}
		return installNote{i, name + " dihapus.", false}
	})
}

// removeText tells what removing the driver i does.
func removeText(i int) string {
	what := "Tampil sebagai controller Xbox 360"
	if i == 3 {
		what = "Sembunyikan stick asli"
	}
	return "Hapus " + needNames[i] + " dari komputer? Setelan \"" + what + "\" ikut mati, dan aplikasi lain yang memakai driver ini (misalnya DS4Windows) juga terpengaruh."
}

// driverButtons offers what can be done with the driver i.
func (a *app) driverButtons(i int) {
	name := needNames[i]
	has := func() setup.Product { return product(i, a.found.Get().Report) }
	ui.Show(func() bool { return needOf(i, a.found.Get().Report, false, false).get }, func() {
		button(iconDownload, "Install", "Install "+name).Disabled(a.installing.Get).OnClick(func() { a.setupDriver(i) })
	})
	ui.Show(func() bool { return drivers[i].Outdated(has()) }, func() {
		button(iconDownload, "Update", "Update "+name).Disabled(a.installing.Get).OnClick(func() { a.setupDriver(i) })
	})
	ui.Show(func() bool { return has().Code != "" }, func() {
		button(iconTrash, "Hapus", "Hapus "+name).Disabled(func() bool { return a.installing.Get() || a.confirming.Get() == i }).
			OnClick(func() { a.confirming.Set(i) })
	})
}

func (a *app) needsCard() {
	f := a.form
	get := func(i int) need {
		f.appDirty.Get() // what is saved may have changed
		return needOf(i, a.found.Get().Report, f.cfg.Emulate, f.cfg.Hide)
	}
	ui.Column().Style(section).Children(func() {
		titled(iconCheck, "Cek kebutuhan")
		ui.Text(func() string {
			if !a.found.Get().done {
				return "Memeriksa komputer…"
			}
			open := 0
			for i := range needs {
				if i != cableNeed && get(i).grade != met {
					open++
				}
			}
			if open == 0 {
				return "Semua kebutuhan terpenuhi."
			}
			return fmt.Sprintf("%d belum siap. Fitur lain tetap bisa dipakai. Diperiksa ulang otomatis.", open)
		}).Style(muted)
		ui.Show(func() bool { return a.found.Get().done }, func() {
			for i, name := range needNames {
				ui.Divider()
				ui.Row().Label(name).Style(line).Children(func() {
					look := s.Dynamic(func() s.Attr {
						switch get(i).grade {
						case met:
							return good
						case bad:
							return danger
						}
						return muted
					})
					ui.Icon(func() *ui.SVG {
						if get(i).grade == met {
							return iconCheck
						}
						return iconWarning
					}).Style(look, size(18))
					ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(2)).Children(func() {
						ui.Text(name).Style(s.FontWeight(s.Bold))
						ui.Text(func() string {
							detail, p := get(i).detail, product(i, a.found.Get().Report)
							switch {
							case p.Code == "":
								return detail
							case drivers[i].Outdated(p):
								return detail + " Versi " + p.Version + ", tersedia " + drivers[i].Version + "."
							}
							return detail + " Versi " + p.Version + "."
						}).Style(muted)
						ui.Show(func() bool { return get(i).get }, func() {
							if i == cableNeed {
								ui.Link("Unduh VB-CABLE", vbCableURL)
							} else {
								ui.Link("Buka halaman resmi "+name, needPages[i])
							}
						})
						ui.Show(func() bool { n := a.installed.Get(); return n.i == i && n.text != "" }, func() {
							ui.Text(func() string { return a.installed.Get().text }).Style(s.Dynamic(func() s.Attr {
								if a.installed.Get().failed {
									return danger
								}
								return s.FontSize(13)
							}))
						})
					})
					ui.Text(func() string { return get(i).status }).Style(look, s.NoWrap(true))
					if i == cableNeed {
						a.cableButtons()
					} else if _, ok := drivers[i]; ok {
						a.driverButtons(i)
					}
				})
				if i == cableNeed {
					continue
				}
				ui.Show(func() bool { return a.confirming.Get() == i }, func() {
					ui.Row().Style(line).Children(func() {
						ui.Text(removeText(i)).Style(s.FontSize(13), s.Grow(1), s.Width(0))
						button(iconTrash, "Ya, hapus", "Ya, hapus "+name).OnClick(func() { a.removeDriver(i) })
						button(iconReset, "Batal", "Batal").OnClick(func() { a.confirming.Set(-1) })
					})
				})
			}
			ui.Show(func() bool { return a.found.Get().Conflict != "" }, func() {
				ui.Divider()
				ui.Text(func() string {
					return a.found.Get().Conflict + " sedang berjalan. Dua aplikasi bisa berebut stick yang sama; tutup salah satu."
				}).Style(danger)
			})
		})
	})
}

// padStatus tells what games see. pending is an edit not saved yet.
func padStatus(connected, emulate, pending bool, st engine.Status) string {
	switch {
	case pending:
		return "Berlaku setelah Save."
	case !emulate:
		return "Game yang hanya mendukung Xbox akan mengenali stick PlayStation dan Switch kalau ini aktif."
	case st.PadError != "":
		return st.PadError
	case st.Emulating() > 0:
		return fmt.Sprintf("Aktif: game melihat %d controller Xbox 360", st.Emulating())
	case !connected:
		return "Aktif setelah stick PlayStation atau Switch tersambung"
	}
	return "Menyiapkan…"
}

func (a *app) gameCard() {
	f := a.form
	pending := func(sig *ui.Signal[bool], saved *bool) bool {
		f.appDirty.Get()
		return sig.Get() != *saved
	}
	// A switch is out of reach without its driver, but can be turned off.
	lacks := func(st func(require.Report) require.State) bool {
		r := a.found.Get()
		return r.done && st(r.Report) != require.Ready
	}
	ui.Column().Style(section).Children(func() {
		titled(iconGame, "Dipakai main game")
		ui.Switch(f.emulate, "Tampil sebagai controller Xbox 360").Disabled(func() bool {
			return !f.emulate.Get() && lacks(func(r require.Report) require.State { return r.ViGEm })
		})
		ui.Text(func() string {
			if !f.emulate.Get() && lacks(func(r require.Report) require.State { return r.ViGEm }) {
				return "Butuh ViGEmBus. Klik Install di Cek kebutuhan."
			}
			return padStatus(a.snap.Get().Count() > 0, f.emulate.Get(), pending(f.emulate, &f.cfg.Emulate), a.status.Get())
		}).Style(s.Dynamic(func() s.Attr {
			switch st := a.status.Get(); {
			case pending(f.emulate, &f.cfg.Emulate):
				return muted
			case st.PadError != "":
				return danger
			case st.Emulating() > 0:
				return good
			}
			return muted
		}))
		ui.Divider()
		ui.Switch(f.hide, "Sembunyikan stick asli dari game").Disabled(func() bool {
			return !f.hide.Get() && (!f.emulate.Get() || lacks(func(r require.Report) require.State { return r.HidHide }))
		})
		ui.Text(func() string {
			switch st := a.status.Get(); {
			case pending(f.hide, &f.cfg.Hide):
				return "Berlaku setelah Save."
			case st.HideError != "":
				return st.HideError
			case st.Hidden > 0:
				return "Stick asli tersembunyi. Game yang sudah terbuka perlu dibuka ulang."
			case !f.hide.Get() && lacks(func(r require.Report) require.State { return r.HidHide }):
				return "Mencegah satu tombol terbaca dua kali. Butuh HidHide. Klik Install di Cek kebutuhan."
			}
			return "Mencegah satu tombol terbaca dua kali. Hanya bekerja bersama setelan di atas."
		}).Style(s.Dynamic(func() s.Attr {
			if !pending(f.hide, &f.cfg.Hide) && a.status.Get().HideError != "" {
				return danger
			}
			return muted
		}))
	})
}

func (a *app) settingsPane() {
	f := a.form
	a.checkAgain()
	ui.Column().Style(pane).Children(func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Gap(16)).Children(func() {
			a.needsCard()
			a.gameCard()
			ui.Column().Style(section).Children(func() {
				titled(iconWindow, "Aplikasi")
				ui.Row().Style(line).Children(func() {
					ui.Text("Tema").Style(s.Width(150))
					ui.Segmented(f.theme, "Ikuti Windows", "Terang", "Gelap").Label("Tema")
				})
				ui.Switch(f.login, "Jalankan saat Windows dimulai")
				ui.Show(func() bool { return f.loginErr.Get() != "" }, func() { ui.Text(f.loginErr).Style(danger) })
				ui.Switch(f.tray, "Tetap berjalan di tray saat jendela ditutup")
			})
			ui.Column().Style(section).Children(func() {
				titled(iconBell, "Notifikasi")
				ui.Switch(f.battery, "Beri tahu saat baterai stick lemah")
				slider("Dianggap lemah", f.low, 10, 50, 5, func(v float64) string { return fmt.Sprintf("%.0f%%", v) })
				ui.Text("Batas ini juga dipakai untuk warna merah di daftar dan ikon tray.").Style(muted)
			})
			ui.Column().Style(section).Children(func() {
				titled(iconInfo, "Tentang")
				ui.Row().Style(line).Children(func() {
					ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(2)).Children(func() {
						ui.Text("Stikku " + a.version).Style(s.FontWeight(s.Bold))
						ui.Text("Setelan dan profil disimpan di komputer ini.").Style(muted)
					})
					button(iconFolder, "Buka folder data", "Buka folder data").OnClick(func() {
						if err := a.openData(); err != nil {
							a.problem.Set("Folder data tidak bisa dibuka: " + err.Error())
						}
					})
				})
			})
		})
		saveBar(f.appDirty, f.appReset, func() { f.appSave(a.setLogin) })
	})
}

const cableDownload = "https://download.vb-audio.com/Download_CABLE/VBCABLE_Driver_Pack46.zip"
const windowsApps = "ms-settings:appsfeatures"

// VB-CABLE uses the publisher's standalone setup, never the Nefarius MSI path.
func (a *app) cableButtons() {
	c := ui.Current()
	report := func() require.Report { return a.found.Get().Report }
	busy := func() bool {
		for _, st := range a.audioState.Get() {
			if st.Running {
				return true
			}
		}
		return false
	}
	open := func(url, guide string) {
		a.confirming.Set(-1)
		a.installed.Set(installNote{cableNeed, guide, false})
		c.OpenURLThen(url, func(err error) {
			if err != nil && a.installed.Peek().text == guide {
				a.installed.Set(installNote{cableNeed, "Gagal membuka " + url + ". " + guide, true})
			}
		})
	}
	ui.Show(func() bool { return report().VBCableError == "" }, func() {
		ui.Show(func() bool { return report().VBCable == require.Missing }, func() {
			button(iconDownload, "Install", "Install VB-CABLE").Disabled(a.installing.Get).OnClick(func() {
				open(cableDownload, "Ekstrak semua file ZIP. Jalankan VBCABLE_Setup_x64.exe sebagai administrator, pilih Install Driver, lalu restart Windows.")
			})
		}, func() {
			ui.Show(busy, func() { ui.Text("Hentikan audio dulu.").Style(muted) }, func() {
				button(iconDownload, "Update", "Update VB-CABLE").Disabled(a.installing.Get).OnClick(func() {
					open(vbCableURL, "Periksa paket terbaru di situs VB-Audio. Untuk mengganti driver, unduh dan ekstrak ZIP, jalankan setup sebagai administrator, pilih Remove Driver, restart, lalu Install Driver dan restart lagi.")
				})
				button(iconTrash, "Uninstall", "Uninstall VB-CABLE").Disabled(a.installing.Get).OnClick(func() {
					open(windowsApps, "Di Aplikasi terinstal, cari VB-CABLE atau VB-Audio Virtual Cable, pilih Uninstall, lalu restart. Jika tidak terdaftar, jalankan VBCABLE_Setup_x64.exe sebagai administrator dan pilih Remove Driver. Semua aplikasi yang memakai kabel ini akan terpengaruh.")
				})
			})
		})
	})
}

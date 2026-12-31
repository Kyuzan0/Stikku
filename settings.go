package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"stikku/internal/config"
	"stikku/internal/engine"
	"stikku/internal/gamepad"
	"stikku/internal/pad"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// target is the controller whose settings the form shows. ID is empty for
// none.
type target struct {
	id     string
	player int
}

// form holds the settings in signals. cfg is the truth; the signals of a
// controller's values follow it as another one is chosen.
type form struct {
	cfg     config.Config
	changed func(config.Config) // to use and to save
	preview func(config.Config) // only to use, until saved
	draft   config.Profile      // the target's settings as edited, while dirty
	dirty   *ui.Signal[bool]
	target  target
	rev     *ui.Signal[int] // counts changes of the controllers' settings

	profiles                                  *ui.Signal[[]string]
	profile, saveAs, saveErr                  *ui.Signal[string]
	nick                                      *ui.Signal[string]
	pulse, small                              *ui.Signal[bool] // which motors pulse
	saver                                     *ui.Signal[bool]
	saveBelow, idle                           *ui.Signal[float64]
	color                                     *ui.Signal[s.Color]
	bright, rumble                            *ui.Signal[float64]
	left, right, trigger                      *ui.Signal[float64]
	keys                                      [pad.Buttons]*ui.Signal[string]
	emulate, hide, tray, battery              *ui.Signal[bool]
	low                                       *ui.Signal[float64]
	theme                                     *ui.Signal[int]
	appDirty                                  *ui.Signal[bool] // the app's own settings are edited
	login                                     *ui.Signal[bool]
	loginErr                                  *ui.Signal[string]
	speakerVolume, headsetVolume              *ui.Signal[float64]
	audioOutput, audioSource                  *ui.Signal[string]
	audioNotifications, audioResume, usbBoost *ui.Signal[bool]
	audioMode, usbMode, usbSource             *ui.Signal[int]
	audioCable                                *ui.Signal[string]
	loginNow                                  bool // what Windows has
}

func newForm(c config.Config, login bool, changed, preview func(config.Config)) *form {
	f := &form{
		cfg: c.Clone(), changed: changed, preview: preview, dirty: ui.NewSignal(false),
		rev:      ui.NewSignal(0),
		profiles: ui.NewSignalFunc(c.Names(), slices.Equal),
		profile:  ui.NewSignal(c.Active), saveAs: ui.NewSignal(""), saveErr: ui.NewSignal(""),
		nick: ui.NewSignal(""), color: ui.NewSignal(s.Color{}),
		bright: ui.NewSignal(0.0), rumble: ui.NewSignal(0.0), pulse: ui.NewSignal(false), small: ui.NewSignal(false),
		saver: ui.NewSignal(false), saveBelow: ui.NewSignal(0.0), idle: ui.NewSignal(0.0),
		left: ui.NewSignal(0.0), right: ui.NewSignal(0.0), trigger: ui.NewSignal(0.0),
		emulate: ui.NewSignal(c.Emulate), hide: ui.NewSignal(c.Hide),
		tray: ui.NewSignal(c.CloseToTray), battery: ui.NewSignal(c.LowBattery),
		low: ui.NewSignal(0.0), theme: ui.NewSignal(0), appDirty: ui.NewSignal(false),
		speakerVolume: ui.NewSignal(10.0), headsetVolume: ui.NewSignal(10.0),
		audioOutput: ui.NewSignal(audioOutputNames[0]), audioSource: ui.NewSignal(audioSourceNames[0]),
		audioNotifications: ui.NewSignal(false), audioResume: ui.NewSignal(false), usbBoost: ui.NewSignal(false),
		audioMode: ui.NewSignal(0), usbMode: ui.NewSignal(1), usbSource: ui.NewSignal(0), audioCable: ui.NewSignal(""),
		login: ui.NewSignal(login), loginErr: ui.NewSignal(""), loginNow: login,
	}
	for i := range f.keys {
		f.keys[i] = ui.NewSignal("")
	}
	f.appShow(f.appSaved())
	return f
}

// show puts settings in the signals.
func (f *form) show(p config.Profile) {
	percent := func(v float64) float64 { return math.Round(v * 100) }
	f.nick.Set(p.Name)
	f.speakerVolume.Set(float64(p.Audio.SpeakerVolume))
	f.headsetVolume.Set(float64(p.Audio.HeadsetVolume))
	index := max(0, slices.Index(audioOutputValues, p.Audio.Output))
	f.audioOutput.Set(audioOutputNames[index])
	f.audioSource.Set(audioSourceNames[0])
	if p.Audio.Communications {
		f.audioSource.Set(audioSourceNames[1])
	}
	f.audioNotifications.Set(p.Audio.Notifications)
	f.audioResume.Set(p.Audio.Resume)
	f.usbBoost.Set(p.Audio.USBBoost)
	f.usbSource.Set(max(0, slices.Index(usbSources, p.Audio.USBSource)))
	f.usbMode.Set(1)
	if p.Audio.USBMirror {
		f.usbMode.Set(0)
	}
	f.audioMode.Set(0)
	if p.Audio.WindowsOutput {
		f.audioMode.Set(1)
	}
	f.audioCable.Set(p.Audio.CableID)
	f.color.Set(s.RGB(p.Color[0], p.Color[1], p.Color[2]))
	f.bright.Set(percent(p.Brightness))
	f.rumble.Set(percent(p.Rumble))
	f.pulse.Set(p.Pulse)
	f.small.Set(p.PulseSmall)
	f.saver.Set(p.Save)
	f.saveBelow.Set(percent(p.SaveBelow))
	f.idle.Set(p.IdleMinutes)
	f.left.Set(percent(p.LeftDeadzone))
	f.right.Set(percent(p.RightDeadzone))
	f.trigger.Set(percent(p.TriggerDeadzone))
	for i, t := range p.Map {
		f.keys[i].Set(string(t))
	}
}

// read is the reverse of show.
func (f *form) read() config.Profile {
	c := f.color.Get()
	p := config.Profile{
		Name: f.nick.Get(), Color: [3]uint8{c.R, c.G, c.B},
		Brightness: f.bright.Get() / 100, Rumble: f.rumble.Get() / 100,
		LeftDeadzone: f.left.Get() / 100, RightDeadzone: f.right.Get() / 100,
		TriggerDeadzone: f.trigger.Get() / 100, Pulse: f.pulse.Get(), PulseSmall: f.small.Get(),
		Audio: f.readAudio(),
		Save:  f.saver.Get(), SaveBelow: f.saveBelow.Get() / 100, IdleMinutes: f.idle.Get(),
	}
	for i := range f.keys {
		p.Map[i] = pad.Target(f.keys[i].Get())
	}
	return p
}

// watch carries edits to cfg. It runs in the view.
func (f *form) watch(chosen func() target) {
	ui.Watch(chosen, func(t, _ target) {
		f.discard()
		f.target = t
		if t.id != "" {
			f.show(f.cfg.Settings(t.id, t.player))
		}
	})
	ui.Watch(f.read, func(p, _ config.Profile) {
		if f.target.id == "" {
			return
		}
		dirty := p != f.cfg.Settings(f.target.id, f.target.player)
		if !dirty && !f.dirty.Peek() {
			return
		}
		f.draft = p
		f.dirty.Set(dirty)
		f.bump()
		f.preview(f.withDraft())
	})
}

func (f *form) bump() { f.rev.Update(func(n int) int { return n + 1 }) }

// withDraft returns cfg with the edits not saved yet.
func (f *form) withDraft() config.Config {
	c := f.cfg.Clone()
	if f.dirty.Peek() {
		c.SetSettings(f.target.id, f.draft)
	}
	return c
}

// discard has the controller go back to what is saved.
func (f *form) discard() {
	if f.dirty.Peek() {
		f.dirty.Set(false)
		f.bump()
		f.preview(f.cfg.Clone())
	}
}

// reset discards the edits, in the form too.
func (f *form) reset() {
	if f.dirty.Peek() {
		f.discard()
		f.show(f.cfg.Settings(f.target.id, f.target.player))
	}
}

func (f *form) save() {
	if f.dirty.Peek() {
		f.cfg.SetSettings(f.target.id, f.draft)
		f.dirty.Set(false)
		f.bump()
		f.changed(f.cfg)
	}
}

// settings returns those of a controller, following edits.
func (f *form) settings(id string, player int) config.Profile {
	f.rev.Get()
	if id == f.target.id && f.dirty.Peek() {
		return f.draft
	}
	return f.cfg.Settings(id, player)
}

// useProfile copies a profile to the controller shown.
func (f *form) useProfile() {
	if p, ok := f.cfg.Profile(f.profile.Peek()); ok {
		p.Name, p.Pulse, p.PulseSmall = f.nick.Peek(), f.pulse.Peek(), f.small.Peek() // the controller's own
		f.show(p)
	}
}

// saveProfile keeps the settings of the controller shown for others.
func (f *form) saveProfile() {
	name := strings.TrimSpace(f.saveAs.Peek())
	if err := f.cfg.SaveProfile(name, f.settings(f.target.id, f.target.player)); err != nil {
		f.saveErr.Set(err.Error())
		return
	}
	f.saveErr.Set("")
	f.saveAs.Set("")
	f.profiles.Set(f.cfg.Names())
	f.profile.Set(name)
	f.profilesChanged()
}

func (f *form) removeProfile() {
	f.cfg.RemoveProfile(f.profile.Peek())
	f.profiles.Set(f.cfg.Names())
	f.profile.Set(f.cfg.Active)
	f.profilesChanged()
}

// profilesChanged saves the profiles and goes on showing the edits.
func (f *form) profilesChanged() {
	f.changed(f.cfg)
	if f.dirty.Peek() {
		f.preview(f.withDraft())
	}
}

var (
	pane    = s.Of(s.Grow(1), s.Height(0), s.Gap(16))
	section = s.Of(card, s.Gap(12), s.NoShrink(true))
	heading = s.Of(s.FontSize(15), s.FontWeight(s.Bold))
	line    = s.Of(s.Width(s.Fill), s.Gap(12), s.Align(s.Center))
	danger  = s.Of(s.FontSize(13), s.TextColor(s.Palette.Danger))
	good    = s.Of(s.FontSize(13), s.TextColor(s.Palette.Success))
)

func (f *form) profileBar() {
	ui.Column().Style(section).Children(func() {
		titled(iconProfile, "Profil")
		ui.Text("Simpan setelan stick ini, lalu terapkan ke stick lain kapan saja.").Style(muted)
		ui.Row().Style(line).Children(func() {
			ui.Select(f.profile, f.profiles).Label("Profil tersimpan").Style(s.Grow(1), s.Width(0))
			button(iconCopy, "Terapkan ke stick ini", "Terapkan ke stick ini").OnClick(f.useProfile)
			button(iconTrash, "Hapus", "Hapus profil").
				Disabled(func() bool { return f.profile.Get() == f.cfg.Active }).
				OnClick(f.removeProfile)
		})
		ui.Row().Style(line).Children(func() {
			ui.TextInput(f.saveAs).Placeholder("Nama profil baru").Label("Nama profil baru").Style(s.Grow(1), s.Width(0))
			button(iconProfile, "Simpan sebagai profil", "Simpan sebagai profil").OnClick(f.saveProfile)
		})
		ui.Show(func() bool { return f.saveErr.Get() != "" }, func() { ui.Text(f.saveErr).Style(danger) })
	})
}

// kind is that of the controller shown.
func (a *app) kind() gamepad.Kind {
	v := a.snap.Get()
	return v.Players[shown(v, a.chosen.Get())].Kind
}

func (a *app) sony() bool   { return a.kind().Sony() }
func (a *app) driven() bool { return !a.kind().Native() }

// native tells why there is little to set.
func native() {
	ui.Text("Game membaca controller Xbox langsung, jadi tombol, deadzone, dan getarannya diatur oleh game.").Style(muted)
}

// saverText tells what saving the battery does to a controller.
func saverText(k gamepad.Kind) string {
	switch k {
	case gamepad.DualShock4:
		return "Lampu dibatasi 10%, getaran dikurangi setengah, dan laporan Bluetooth dikurangi. Berhenti saat di-charge."
	case gamepad.DualSense:
		return "Lampu dibatasi 10% dan getaran dikurangi setengah. Berhenti saat di-charge."
	}
	return "Getaran dikurangi setengah. Berhenti saat di-charge."
}

// picker chooses the controller that the tab is about.
func (a *app) picker() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.NoShrink(true)).Children(func() {
		for i := range gamepad.MaxPlayers {
			ui.Show(func() bool { return a.snap.Get().Players[i].Connected }, func() {
				label := func() string {
					if n := strings.TrimSpace(a.form.settings(a.snap.Get().Players[i].ID(), i).Name); n != "" {
						return playerName(i) + " · " + n
					}
					return playerName(i)
				}
				ui.Show(func() bool { return shown(a.snap.Get(), a.chosen.Get()) == i },
					func() { ui.PrimaryButton(label) },
					func() { ui.Button(label).OnClick(func() { a.chosen.Set(i) }) })
			})
		}
	})
}

// perController is a tab of settings for the controller chosen. The buttons
// to keep or drop the edits stay in sight below.
func (a *app) perController(content func()) {
	f := a.form
	ui.Column().Style(pane).Children(func() {
		ui.Show(func() bool { return a.snap.Get().Count() > 0 }, func() {
			a.picker()
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Gap(16)).Children(content)
			saveBar(f.dirty, f.reset, f.save)
		}, func() {
			ui.Text("Sambungkan stick dulu. Setiap stick punya setelannya sendiri di sini.").Style(muted)
		})
	})
}

func percent(label string, v *ui.Signal[float64], hi float64) {
	slider(label, v, 0, hi, 1, func(v float64) string { return fmt.Sprintf("%.0f%%", v) })
}

func slider(label string, v *ui.Signal[float64], lo, hi, step float64, text func(float64) string) {
	ui.Row().Style(line).Children(func() {
		ui.Text(label).Style(s.Width(150))
		if step > 0 && (hi-lo)/step >= 61 {
			// MyGo omits ticks above 61 positions. Match its 20px thumb
			// and the headset's 21 marks without changing keyboard steps.
			ui.Column().Style(s.Grow(1), s.Width(0), s.Height(28)).Draw(func(p *ui.Painter, r ui.Rect) {
				for i := 0; i <= 20; i++ {
					x := r.X + 10 + (r.W-20)*float32(i)/20
					p.Fill(ui.Rect{X: x - 0.5, Y: r.Y + 22, W: 1, H: 6}, s.Palette.TextMuted.Alpha(0.6), 0)
				}
			}).Children(func() {
				ui.StepSlider(v, lo, hi, step).Label(label).Style(s.Width(s.Fill), s.Height(28))
			})
		} else {
			ui.StepSlider(v, lo, hi, step).Label(label).Style(s.Grow(1), s.Width(0))
		}
		ui.Text(func() string { return text(v.Get()) }).Style(s.Width(64), s.TextAlign(s.End))
	})
}

func outputProblem(v gamepad.View) string {
	for i, p := range v.Players {
		if p.OutputErr != "" {
			return "Lampu dan getaran " + playerName(i) + " gagal dikirim: " + p.OutputErr
		}
	}
	return ""
}

// measure finds how the motors of the controller shown run, and sets the
// form for them.
func (a *app) measure() {
	c, of := ui.Current(), a.form.target
	a.measuring.Set(true)
	a.measured.Set("Mengukur sekitar 12 detik. Jangan sentuh stick…")
	go func() {
		large, small, err := a.calibrate(of.player)
		c.Post(func() {
			a.measuring.Set(false)
			if err != nil {
				a.measured.Set("Gagal: " + err.Error())
				return
			}
			if tab := a.tab.Peek(); a.form.target != of || tab != controlTab && tab != keysTab {
				a.measured.Set("") // the settings were left meanwhile
				return
			}
			a.form.pulse.Set(large == engine.OnOff)
			a.form.small.Set(small == engine.OnOff)
			a.measured.Set("Motor besar " + motorText(large) + ", motor kecil " + motorText(small) + ". Coba Tes getaran, lalu Save.")
		})
	}()
}

func motorText(m engine.Motor) string {
	switch m {
	case engine.OnOff:
		return "hanya bisa nyala/mati (pulsa dinyalakan)"
	case engine.Silent:
		return "tidak bergetar"
	}
	return "normal"
}

func (a *app) controlPane() {
	f := a.form
	a.perController(func() {
		ui.Column().Style(section).Children(func() {
			ui.Show(a.sony, func() { titled(iconBulb, "Lampu dan getaran") }, func() { titled(iconVibrate, "Getaran") })
			ui.Show(a.driven, nil, native)
			ui.Row().Style(line).Children(func() {
				ui.Text("Nama stick").Style(s.Width(150))
				ui.TextInput(f.nick).Placeholder("Misalnya: Stick hitam").Label("Nama stick").Style(s.Grow(1), s.Width(0))
			})
			ui.Show(a.sony, func() {
				ui.Row().Style(line).Children(func() {
					ui.Text("Warna lampu").Style(s.Width(150))
					ui.ColorWell(f.color).Label("Warna lampu")
				})
				percent("Kecerahan lampu", f.bright, 100)
			})
			ui.Show(a.driven, func() { percent("Kekuatan getaran", f.rumble, 100) })
			ui.Row().Style(line).Children(func() {
				button(iconVibrate, "Tes getaran", "Tes getaran").Disabled(a.measuring.Get).
					OnClick(func() { a.testRumble(shown(a.snap.Peek(), a.chosen.Peek())) })
				ui.Show(a.sony, func() {
					button(iconTarget, "Sesuaikan otomatis", "Sesuaikan otomatis").Disabled(a.measuring.Get).OnClick(a.measure)
				})
			})
			ui.Show(a.sony, func() {
				ui.Text(func() string {
					if r := a.measured.Get(); r != "" {
						return r
					}
					return "Kekuatan getaran tidak terasa berubah? Letakkan stick di meja, lalu klik Sesuaikan otomatis."
				}).Style(muted)
				ui.Switch(f.pulse, "Mode pulsa motor besar")
				ui.Switch(f.small, "Mode pulsa motor kecil")
			})
			ui.Show(func() bool { return outputProblem(a.snap.Get()) != "" }, func() {
				ui.Text(func() string { return outputProblem(a.snap.Get()) }).Style(danger)
			})
		})
		ui.Show(a.driven, a.gameSettings)
	})
}

// gameSettings are for controllers that reach games through this app.
func (a *app) gameSettings() {
	f := a.form
	ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.NoShrink(true)).Children(func() {
		ui.Column().Style(section).Children(func() {
			titled(iconLeaf, "Hemat baterai")
			ui.Switch(f.saver, "Aktif otomatis saat baterai rendah")
			ui.Text(func() string { return saverText(a.kind()) }).Style(muted)
			ui.Show(f.saver, func() {
				slider("Aktif di bawah", f.saveBelow, 10, 90, 10, func(v float64) string { return fmt.Sprintf("%.0f%%", v) })
				slider("Matikan jika diam", f.idle, 0, 30, 5, func(v float64) string {
					if v == 0 {
						return "Tidak"
					}
					return fmt.Sprintf("%.0f mnt", v)
				})
			})
		})
		ui.Column().Style(section).Children(func() {
			titled(iconTarget, "Deadzone")
			ui.Text("Gerakan di bawah batas ini diabaikan. Naikkan kalau analog bergerak sendiri. Berlaku untuk game.").Style(muted)
			percent("Analog kiri", f.left, config.MaxDeadzone*100)
			percent("Analog kanan", f.right, config.MaxDeadzone*100)
			percent("Trigger", f.trigger, config.MaxDeadzone*100)
		})
		f.profileBar()
	})
}

func (a *app) keysPane() {
	f := a.form
	targets := make([]string, len(pad.Targets))
	for i, t := range pad.Targets {
		targets[i] = string(t)
	}
	row := func(k gamepad.Kind, i int) {
		ui.Row().Style(line).Children(func() {
			ui.Text(k.Label(i)).Style(s.Width(80))
			ui.Select(f.keys[i], targets).Label("Tombol "+k.Label(i)).Style(s.Grow(1), s.Width(0))
		})
	}
	keys := func(k gamepad.Kind) {
		ui.Column().Style(section).Children(func() {
			ui.Row().Style(line).Children(func() {
				titled(iconKeys, "Tombol stick ke Xbox 360")
				ui.Spacer()
				button(iconReset, "Kembalikan bawaan", "Kembalikan bawaan").OnClick(func() {
					for i, t := range pad.DefaultMapping() {
						f.keys[i].Set(string(t))
					}
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(32)).Children(func() {
				for half := range 2 {
					ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(8)).Children(func() {
						for i := half * pad.Buttons / 2; i < (half+1)*pad.Buttons/2; i++ {
							row(k, i)
						}
					})
				}
			})
		})
	}
	a.perController(func() {
		for _, k := range []gamepad.Kind{gamepad.DualShock4, gamepad.DualSense, gamepad.SwitchPro} {
			ui.Show(func() bool { return a.kind() == k }, func() { keys(k) })
		}
		ui.Show(a.driven, nil, native)
	})
}

func (f *form) readAudio() config.Audio {
	index := max(0, slices.Index(audioOutputNames, f.audioOutput.Get()))
	return config.Audio{
		SpeakerVolume: uint8(f.speakerVolume.Get()), HeadsetVolume: uint8(f.headsetVolume.Get()),
		Output: audioOutputValues[index], Communications: f.audioSource.Get() == audioSourceNames[1],
		Notifications: f.audioNotifications.Get(), Resume: f.audioResume.Get(), USBBoost: f.usbBoost.Get(),
		USBSource: usbSources[f.usbSource.Get()], USBMirror: f.usbMode.Get() == 0, WindowsOutput: f.audioMode.Get() == 1, CableID: f.audioCable.Get(),
	}
}

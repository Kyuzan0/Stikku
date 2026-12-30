package main

import (
	"fmt"
	"strings"
	"time"

	"stikku/internal/audio"
	"stikku/internal/engine"
	"stikku/internal/gamepad"
	"stikku/internal/require"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The places of tabs.
const (
	monitorTab = 1
	controlTab = 2
	keysTab    = 3
	settingTab = 4
	audioTab   = 5
)

// app is what the window shows. The controllers and the engine are polled,
// as a controller sends hundreds of reports a second, more than a screen can
// show.
type app struct {
	deps
	snap   *ui.Signal[gamepad.View]
	status *ui.Signal[engine.Status]
	tab    *ui.Signal[int]
	chosen *ui.Signal[int] // the player to show, if connected
	form   *form
	// problem is why the last disconnection failed.
	problem   *ui.Signal[string]
	busy      [gamepad.MaxPlayers]*ui.Signal[bool] // disconnecting
	measuring *ui.Signal[bool]
	found     *ui.Signal[found]
	// installing is whether a driver is being installed; installed tells of
	// the last one.
	installing    *ui.Signal[bool]
	installed     *ui.Signal[installNote]
	confirming    *ui.Signal[int]    // the driver to remove if the user is sure, or -1
	measured      *ui.Signal[string] // what measuring the motors tells
	leave         func()             // drops edits not saved; for any goroutine once shown
	audioState    *ui.Signal[[gamepad.MaxPlayers]audioStatus]
	cables        *ui.Signal[cableList]
	cablesLoading *ui.Signal[bool]
	notice        string // a problem to show from the start
}

// deps is what the window reaches outside itself, replaced in tests.
type deps struct {
	latest          func() gamepad.View
	engineStatus    func() engine.Status
	testRumble      func(player int)
	calibrate       func(player int) (large, small engine.Motor, err error)
	setLogin        func(bool) error
	disconnect      func(address uint64) error
	check           func() require.Report
	setTheme        func(string)
	openData        func() error
	uninstall       func(need int) (restart bool, err error)
	install         func(need int, progress func(percent int)) (restart bool, err error)
	version         string
	audio           *controllerAudio
	listAudioCables func() ([]audio.CableEndpoint, error)
}

func newApp(d deps, f *form) *app {
	a := &app{deps: d, form: f, tab: ui.NewSignal(0), chosen: ui.NewSignal(0),
		problem: ui.NewSignal(""), measuring: ui.NewSignal(false), found: ui.NewSignal(found{}),
		installing: ui.NewSignal(false), installed: ui.NewSignal(installNote{}), confirming: ui.NewSignal(-1), measured: ui.NewSignal(""),
		audioState: ui.NewSignal([gamepad.MaxPlayers]audioStatus{}),
		cables:     ui.NewSignalFunc(cableList{}, sameCableList), cablesLoading: ui.NewSignal(false),
		snap: ui.NewSignal(d.latest()), status: ui.NewSignal(d.engineStatus())}
	for i := range a.busy {
		a.busy[i] = ui.NewSignal(false)
	}
	return a
}

// shown returns the player the Monitor tab shows: the one chosen, or the
// first connected.
func shown(v gamepad.View, chosen int) int {
	if v.Players[chosen].Connected {
		return chosen
	}
	for i, p := range v.Players {
		if p.Connected {
			return i
		}
	}
	return 0
}

var (
	page  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Gap(16))
	card  = s.Of(s.Background(s.Palette.Surface), s.Radius(12), s.Padding(16), s.Width(s.Fill))
	title = s.Of(s.FontSize(20), s.FontWeight(s.Bold))
	muted = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	label = s.Of(s.FontSize(11), s.FontWeight(s.Bold))
)

// poll copies the newest snapshot to the window 60 times a second.
func (a *app) poll() {
	c := ui.Current()
	stop := make(chan struct{})
	ui.OnCleanup(func() { close(stop) })
	go func() {
		t := time.NewTicker(time.Second / 60)
		defer t.Stop()
		var last gamepad.View
		var lastStatus engine.Status
		var lastAudio [gamepad.MaxPlayers]audioStatus
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				n, st := a.latest(), a.engineStatus()
				var currentAudio [gamepad.MaxPlayers]audioStatus
				if a.audio != nil {
					currentAudio = a.audio.status()
				}
				if n != last || st != lastStatus || currentAudio != lastAudio {
					last, lastStatus, lastAudio = n, st, currentAudio
					c.Post(func() {
						a.snap.Set(n)
						a.status.Set(st)
						a.audioState.Set(currentAudio)
					})
				}
			}
		}
	}()
}

func (a *app) view() {
	a.poll()
	a.form.watch(func() target {
		v := a.snap.Get()
		i := shown(v, a.chosen.Get())
		if !v.Players[i].Connected {
			return target{}
		}
		return target{v.Players[i].ID(), i}
	})
	a.form.appWatch(a.setTheme)
	ui.Watch(func() string {
		_, n := a.selectedAudioPlayer()
		if a.tab.Get() != audioTab || !n.Connected || n.Kind != gamepad.DualShock4 || n.Transport != gamepad.Bluetooth || a.form.audioMode.Get() != 1 || a.form.audioCable.Get() != "" {
			return ""
		}
		return a.selectedCable()
	}, func(id, _ string) {
		if id != "" {
			a.form.audioCable.Set(id)
		}
	})
	ui.Watch(func() int { return shown(a.snap.Get(), a.chosen.Get()) }, func(_, _ int) {
		if !a.measuring.Peek() {
			a.measured.Set("")
		}
	})
	c := ui.Current()
	a.leave = func() { c.Post(func() { a.form.reset(); a.form.appReset() }) }
	ui.Watch(a.tab.Get, func(tab, _ int) {
		if tab == audioTab {
			a.refreshCables()
		}
		if tab != controlTab && tab != keysTab && tab != audioTab {
			a.form.reset()
		}
		if tab != settingTab {
			a.form.appReset()
			a.confirming.Set(-1)
		}
	})
	ui.Column().Style(page).Children(func() {
		a.header()
		ui.Show(func() bool { return a.problem.Get() != "" }, func() { ui.Text(a.problem).Style(danger) })
		if a.notice != "" {
			ui.Text(a.notice).Style(danger)
		}
		tabs(a.tab)
		ui.TabPanels(a.tab, a.listPane, a.monitorPane, a.controlPane, a.keysPane, a.settingsPane, a.audioPane)
	})
}

// canDisconnect: only Bluetooth can be cut, a cable is pulled out.
func canDisconnect(n gamepad.Snapshot) bool {
	return n.Connected && n.Transport == gamepad.Bluetooth
}

// header tells at a glance whether anything is connected.
func (a *app) header() {
	ui.Column().Style(card, s.Gap(4)).Children(func() {
		ui.Text(func() string { return statusTitle(a.snap.Get()) }).Style(title)
		ui.Text(func() string { return statusDetail(a.snap.Get()) }).Style(muted)
	})
}

// listPane has a place for every player, also while nobody is there, so that
// it is clear where controllers will appear.
func (a *app) listPane() {
	ui.ScrollView().Style(pane).Children(func() {
		ui.Column().Style(section).Children(func() {
			titled(iconController, "Daftar controller")
			for i := range gamepad.MaxPlayers {
				if i > 0 {
					ui.Divider()
				}
				a.controller(i)
			}
		})
		ui.Column().Style(section).Children(func() {
			titled(iconBluetooth, "Menyambungkan stick")
			for _, t := range []string{
				"Lewat kabel: langsung colokkan ke USB.",
				"Sudah pernah dipasangkan: tekan tombol PS, Home, atau Xbox di stick.",
				"Belum pernah: aktifkan mode pasang di stick sampai lampunya berkedip cepat, lalu di Windows buka Settings → Bluetooth & devices → Add device.",
				"Mode pasang: DualShock 4 tahan Share + PS, DualSense tahan Create + PS, Switch Pro dan Xbox tahan tombol kecil di sisi atas.",
				"Merek lain: pakai mode Xbox (XInput) kalau ada.",
			} {
				ui.Text(t).Style(muted)
			}
		})
	})
}

func (a *app) controller(i int) {
	get := func() gamepad.Snapshot { return a.snap.Get().Players[i] }
	here := func() bool { return get().Connected }
	name := playerName(i)
	ui.Row().Label(name).Style(line, s.MinHeight(36)).Children(func() {
		ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.Dynamic(func() s.Attr {
			if !here() {
				return s.Background(s.Palette.SurfacePressed)
			}
			if !get().Kind.Sony() {
				return s.Background(s.Palette.Accent) // it has no colored light
			}
			c := a.form.settings(get().ID(), i).Color
			return s.Background(s.RGB(c[0], c[1], c[2]))
		}))
		ui.Text(name).Style(s.FontWeight(s.Bold), s.Width(60))
		ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(2)).Children(func() {
			ui.Show(here, func() {
				color := s.Dynamic(func() s.Attr {
					switch b := get().State.Battery; {
					case !get().State.Full || b.Unknown:
						return muted
					case b.Fault || !b.Cable && b.Percent <= a.form.lowPercent():
						return danger
					case b.Cable:
						return good
					}
					return s.FontSize(13)
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(func() *ui.SVG { return batteryIcon(get()) }).Style(color, size(18))
					ui.Text(func() string { return chargeText(get()) }).Style(color)
					ui.Show(func() bool { return a.status.Get().Saving[i] }, func() {
						ui.Icon(iconLeaf).Style(size(14), good)
						ui.Text("Hemat").Style(good)
					})
				})
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center), muted).Children(func() {
				ui.Show(here, func() {
					ui.Icon(func() *ui.SVG { return linkIcon(get().Transport) }).Style(size(14))
				})
				ui.Text(func() string {
					if n := get(); n.Connected {
						link := fmt.Sprintf("%v · %v · %d/detik", n.Kind, n.Transport, n.Rate)
						if nick := strings.TrimSpace(a.form.settings(n.ID(), i).Name); nick != "" {
							return nick + " · " + link
						}
						return link
					}
					return "Kosong"
				})
			})
		})
		ui.Show(here, func() {
			button(iconSliders, "Atur", "Atur "+name).OnClick(func() {
				a.chosen.Set(i)
				a.tab.Set(controlTab)
			})
			button(iconVibrate, "Getarkan", "Getarkan "+name).OnClick(func() { a.testRumble(i) })
		})
		ui.Show(func() bool { return canDisconnect(get()) }, func() {
			button(iconPower, "Putuskan", "Putuskan "+name).Disabled(a.busy[i].Get).OnClick(func() { a.drop(i) })
		})
	})
}

func playerName(i int) string { return fmt.Sprintf("Stick %d", i+1) }

// drop disconnects a controller. The radio may take a while to answer.
func (a *app) drop(i int) {
	c, address := ui.Current(), a.snap.Peek().Players[i].Address
	a.busy[i].Set(true)
	a.problem.Set("")
	go func() {
		err := a.disconnect(address)
		c.Post(func() {
			a.busy[i].Set(false)
			if err != nil {
				a.problem.Set("Gagal memutuskan " + playerName(i) + ": " + err.Error())
			}
		})
	}()
}

func (a *app) monitorPane() {
	ui.Column().Style(pane).Children(func() {
		ui.Show(func() bool { return a.snap.Get().Count() > 1 }, a.picker)
		var pad ui.Element
		ui.Box().Ref(&pad).Label("Tampilan controller").
			Style(card, s.Grow(1), s.MinHeight(240)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				v := a.snap.Peek()
				drawPad(p, r, v.Players[shown(v, a.chosen.Peek())])
			})
		ui.Effect(func() {
			a.snap.Get()
			a.chosen.Get()
			pad.Repaint()
		})
		ui.Text(func() string {
			v := a.snap.Get()
			i := shown(v, a.chosen.Get())
			if text := pressedText(v.Players[i]); v.Count() < 2 {
				return text
			} else {
				return playerName(i) + "   " + text
			}
		}).Style(muted)
	})
}

func statusTitle(v gamepad.View) string {
	switch n := v.Count(); {
	case n > 1:
		return fmt.Sprintf("%d controller terhubung", n)
	case n == 1:
		return v.Players[shown(v, 0)].Kind.String() + " terhubung"
	case v.Problem != "":
		return "Ada masalah"
	}
	return "Menunggu controller…"
}

func statusDetail(v gamepad.View) string {
	switch {
	case v.Problem != "":
		return v.Problem
	case v.Count() > 0:
		return "Klik Atur di daftar untuk mengatur tiap stick"
	}
	return "Sambungkan lewat USB, atau pasangkan lewat Bluetooth"
}

func batteryText(n gamepad.Snapshot) string {
	b := n.State.Battery
	switch {
	case !n.Connected || !n.State.Full || b.Unknown:
		return ""
	case b.Fault:
		return "Baterai: gangguan"
	case b.Full:
		return "Baterai penuh"
	case b.Cable:
		return fmt.Sprintf("Mengisi · %d%%", b.Percent)
	}
	return fmt.Sprintf("Baterai %d%%", b.Percent)
}

// chargeText tells the charge and whether it is charging.
func chargeText(n gamepad.Snapshot) string {
	b := n.State.Battery
	switch {
	case !n.State.Full:
		return "Membaca baterai…"
	case b.Unknown:
		return "Baterai tidak dilaporkan"
	case b.Fault:
		return "Gangguan pengisian"
	case b.Full:
		return "100% · Penuh, masih di-charge"
	case b.Cable:
		return fmt.Sprintf("%d%% · Sedang di-charge", b.Percent)
	}
	return fmt.Sprintf("%d%% · Tidak di-charge", b.Percent)
}

func pressedText(n gamepad.Snapshot) string {
	if !n.Connected {
		return "Tidak ada controller"
	}
	st := n.State
	pressed := n.Kind.Pressed(st.Buttons)
	if pressed == "" {
		pressed = "-"
	}
	return fmt.Sprintf("Kiri %d, %d   Kanan %d, %d   %s %d   %s %d   Tombol: %s",
		st.LX, st.LY, st.RX, st.RY, n.Kind.Label(6), st.L2, n.Kind.Label(7), st.R2, pressed)
}

// The controller is drawn on a board of this size, scaled to fit.
const boardW, boardH = 680, 320

func drawPad(p *ui.Painter, r ui.Rect, n gamepad.Snapshot) {
	k := min(r.W/boardW, r.H/boardH)
	ox, oy := r.X+(r.W-boardW*k)/2, r.Y+(r.H-boardH*k)/2
	b := board{p: p, st: n.State, m: func(x, y, w, h float32) ui.Rect {
		return ui.Rect{X: ox + x*k, Y: oy + y*k, W: w * k, H: h * k}
	}, k: k}
	if !n.Connected {
		b.st = gamepad.State{LX: 128, LY: 128, RX: 128, RY: 128}
	}

	name := n.Kind.Label // by the place in gamepad.Button
	b.trigger(name(6), 30, 10, b.st.L2)
	b.trigger(name(7), 530, 10, b.st.R2)
	b.key(name(4), 30, 48, 120, 26, gamepad.L1)
	b.key(name(5), 530, 48, 120, 26, gamepad.R1)

	b.sign(iconUp, 74, 92, gamepad.Up, s.Palette.Text)
	b.sign(iconLeft, 40, 126, gamepad.Left, s.Palette.Text)
	b.sign(iconRight, 108, 126, gamepad.Right, s.Palette.Text)
	b.sign(iconDown, 74, 160, gamepad.Down, s.Palette.Text)
	if n.Kind.Sony() {
		b.sign(iconTriangle, 574, 92, gamepad.Triangle, triangleColor)
		b.sign(iconSquare, 540, 126, gamepad.Square, squareColor)
		b.sign(iconCircle, 608, 126, gamepad.Circle, circleColor)
		b.sign(iconCross, 574, 160, gamepad.Cross, crossColor)
		b.touchpad(234, 30, 212, 104)
	} else {
		b.letter(name(3), 574, 92, gamepad.Triangle)
		b.letter(name(0), 540, 126, gamepad.Square)
		b.letter(name(2), 608, 126, gamepad.Circle)
		b.letter(name(1), 574, 160, gamepad.Cross)
	}

	b.key(name(8), 170, 48, 54, 22, gamepad.Share)
	b.key(name(9), 456, 48, 54, 22, gamepad.Options)
	if n.Kind == gamepad.SwitchPro {
		b.key(name(13), 304, 80, 72, 26, gamepad.TouchClick)
	}
	if n.Kind != gamepad.Xbox { // XInput does not tell this one
		b.key(name(12), 316, 250, 48, 36, gamepad.PS)
	}
	b.stick(190, 190, 110, b.st.LX, b.st.LY, gamepad.L3, "L3")
	b.stick(380, 190, 110, b.st.RX, b.st.RY, gamepad.R3, "R3")
}

type board struct {
	p  *ui.Painter
	st gamepad.State
	m  func(x, y, w, h float32) ui.Rect
	k  float32
}

func (b *board) text(t string, r ui.Rect, c s.Color) {
	l := b.p.ShapeText(t, s.Of(label, s.FontSize(12*b.k)), 0)
	b.p.Text(l, r.X+(r.W-l.Width)/2, r.Y+(r.H-l.Height)/2, c)
}

func (b *board) key(name string, x, y, w, h float32, btn gamepad.Button) {
	b.round(name, b.m(x, y, w, h), 8*b.k, btn)
}

func (b *board) round(name string, r ui.Rect, radius float32, btn gamepad.Button) {
	bg, fg := s.Palette.SurfacePressed, s.Palette.Text
	if b.st.Buttons.Has(btn) {
		bg, fg = s.Palette.Accent, s.Palette.AccentText
	}
	b.p.Fill(r, bg, radius)
	b.text(name, r, fg)
}

// letter is a round key with a letter.
func (b *board) letter(name string, x, y float32, btn gamepad.Button) {
	b.round(name, b.m(x, y, 34, 34), 17*b.k, btn)
}

// sign is a round key with an icon.
func (b *board) sign(icon *ui.SVG, x, y float32, btn gamepad.Button, c s.Color) {
	r := b.m(x, y, 34, 34)
	bg := s.Palette.SurfacePressed
	if b.st.Buttons.Has(btn) {
		bg, c = s.Palette.Accent, s.Palette.AccentText
	}
	b.p.Fill(r, bg, r.W/2)
	in := r.W * 0.21
	b.p.Icon(icon, ui.Rect{X: r.X + in, Y: r.Y + in, W: r.W - 2*in, H: r.H - 2*in}, c)
}

func (b *board) trigger(name string, x, y float32, v uint8) {
	r := b.m(x, y, 120, 28)
	b.p.Clip(r, 8*b.k, func() {
		b.p.Fill(r, s.Palette.SurfacePressed, 0)
		b.p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * float32(v) / 255, H: r.H}, s.Palette.Accent, 0)
	})
	b.text(name, r, s.Palette.Text)
}

func (b *board) stick(x, y, d float32, vx, vy uint8, btn gamepad.Button, name string) {
	r := b.m(x, y, d, d)
	b.p.Fill(r, s.Palette.SurfacePressed, r.W/2)
	dot := 40 * b.k
	at := func(v uint8) float32 { return (float32(v) - 128) / 128 * (r.W - dot) / 2 }
	c := s.Palette.TextMuted
	if b.st.Buttons.Has(btn) {
		c = s.Palette.Accent
	}
	knob := ui.Rect{X: r.X + (r.W-dot)/2 + at(vx), Y: r.Y + (r.H-dot)/2 + at(vy), W: dot, H: dot}
	b.p.Fill(knob, c, dot/2)
	b.text(name, knob, s.Palette.Background)
}

func (b *board) touchpad(x, y, w, h float32) {
	r := b.m(x, y, w, h)
	b.p.Fill(r, s.Palette.SurfacePressed, 10*b.k)
	if b.st.Buttons.Has(gamepad.TouchClick) {
		b.p.Border(r, s.Palette.Accent, 3*b.k, 10*b.k)
	}
	dot := 18 * b.k
	for _, t := range b.st.Touch {
		if t.Active {
			b.p.Fill(ui.Rect{
				X: r.X + (r.W-dot)*float32(t.X)/gamepad.TouchWidth,
				Y: r.Y + (r.H-dot)*float32(t.Y)/gamepad.TouchHeight, W: dot, H: dot,
			}, s.Palette.Accent, dot/2)
		}
	}
}

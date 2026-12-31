// Stikku shows the state of game controllers, sets their lights and motors,
// and gives them to games as an Xbox 360 controller.
package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"stikku/internal/audio"
	"stikku/internal/config"
	"stikku/internal/engine"
	"stikku/internal/gamepad"
	"stikku/internal/hidhide"
	"stikku/internal/require"
	"stikku/internal/setup"
	"stikku/internal/vigem"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	// Two instances would fight over the controller.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	dir, err := config.Dir()
	if err != nil {
		log.Fatal(err)
	}
	if err := config.Migrate(dir); err != nil {
		log.Println("pengaturan lama tidak tersalin:", err)
	}
	cfg, loadErr := config.Load(filepath.Join(dir, "config.json"))
	st := &store{path: filepath.Join(dir, "config.json")}
	hider, err := hidhide.New(filepath.Join(dir, "hidden.json"))
	if err != nil {
		log.Fatal(err)
	}
	if err := hider.Recover(); err != nil {
		log.Println("controller masih tersembunyi:", err)
	}

	mon := gamepad.NewMonitor()
	eng := engine.New(engine.Deps{
		Latest: mon.Latest, SetOutput: mon.SetOutput,
		Plug: func(rumble func(strong, weak uint8)) (engine.VirtualPad, error) {
			p, err := vigem.Plug(rumble)
			if err != nil {
				return nil, err
			}
			return p, nil
		},
		Hider: hider, NoHider: hidhide.ErrNoDriver, Disconnect: gamepad.Disconnect,
	})
	mon.Virtual = vigem.Slots
	mon.OnState, mon.OnLost = eng.OnState, eng.OnLost
	eng.Apply(cfg)

	ctx, cancel := context.WithCancel(context.Background())
	controllerSound := &controllerAudio{ctx: ctx, mon: mon}
	apply := func(c config.Config) {
		eng.Apply(c)
		snapshot := c.Clone()
		controllerSound.profiles.Store(&snapshot)
	}
	controllerSound.profiles.Store(&cfg)
	var savedConfig atomic.Pointer[config.Config]
	savedConfig.Store(&cfg)
	var wg sync.WaitGroup
	wg.Go(func() { mon.Run(ctx) })
	wg.Go(func() { eng.Run(ctx) })

	var closeToTray, notifyLow atomic.Bool
	var low atomic.Int32 // percent
	use := func(c config.Config) {
		closeToTray.Store(c.CloseToTray)
		notifyLow.Store(c.LowBattery)
		low.Store(int32(math.Round(c.LowBelow * 100)))
	}
	use(cfg)
	setTheme := func(t string) { mygo.Theme.SetSource(mygo.ThemeSource(t)) }
	setTheme(cfg.Theme)

	mygo.App.WhenReady(func() {
		f := newForm(cfg, mygo.App.OpenAtLogin(), func(c config.Config) {
			apply(c)
			st.save(c)
			saved := c.Clone()
			savedConfig.Store(&saved)
			use(c)
		}, apply)
		a := newApp(deps{latest: mon.Latest, engineStatus: eng.Status,
			testRumble: eng.TestRumble, calibrate: eng.Calibrate, setLogin: mygo.App.SetOpenAtLogin, disconnect: gamepad.Disconnect,
			check: require.Check, setTheme: setTheme, version: mygo.App.Version(), audio: controllerSound, listAudioCables: audio.CableOutputs,
			install: func(i int, progress func(int)) (bool, error) {
				if err := eng.Hold(); err != nil {
					return false, err
				}
				defer eng.Release()
				return setup.Install(ctx, drivers[i], progress)
			},
			uninstall: func(i int) (bool, error) {
				if err := eng.Hold(); err != nil {
					return false, err
				}
				defer eng.Release()
				return setup.Uninstall(ctx, drivers[i])
			},
			openData: func() error { return mygo.Shell.OpenPath(dir) }}, f)
		if loadErr != nil {
			a.notice = loadErr.Error()
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Stikku", Width: 780, Height: 740, MinWidth: 760, MinHeight: 660,
			StateKey: "main", Hidden: mygo.App.WasOpenedAtLogin(), Content: ui.View(a.view),
		})
		show := func() {
			win.Show()
			win.Restore()
			win.Focus()
		}
		mygo.App.OnSecondInstance(func([]string, string) { show() })

		menu := func() *mygo.Menu {
			items := []*mygo.MenuItem{
				{ID: "open", Label: "Buka Stikku", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
				mygo.Separator(),
			}
			for i, n := range mon.Latest().Players {
				if canDisconnect(n) {
					items = append(items, &mygo.MenuItem{ID: fmt.Sprintf("disconnect%d", i),
						Label: fmt.Sprintf("Putuskan %s (%s)", playerName(i), batteryText(n)),
						Click: func(*mygo.MenuItem, *mygo.Window) { go disconnect(n.Address) }})
				}
			}
			if len(items) == 2 {
				items = append(items, &mygo.MenuItem{ID: "none", Label: "Tidak ada stick Bluetooth", Disabled: true})
			}
			return mygo.NewMenu(append(items, mygo.Separator(),
				&mygo.MenuItem{ID: "quit", Label: "Keluar", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }}))
		}
		tray, err := mygo.NewTray(mygo.TrayOptions{
			ID: "main", Icon: trayIcon(mon.Latest(), int(low.Load())), ToolTip: "Stikku", Menu: menu(),
		})
		if err != nil {
			log.Println("tray:", err)
			win.Show() // there is no other way to reach the app
		}
		quitting := false
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { quitting = true })
		mygo.App.OnQuitCanceled(func() { quitting = false })
		win.OnClose(func(e *mygo.CloseEvent) {
			if tray != nil && err == nil && !quitting && closeToTray.Load() {
				e.PreventDefault()
				a.leave()
				win.Hide()
			}
		})
		if err == nil {
			tray.OnMenuWillOpen(func() { tray.SetMenu(menu()) })
			go watchBattery(ctx, mon, tray, &notifyLow, &low, show, func(i int, n gamepad.Snapshot) {
				prefs := savedConfig.Load().Settings(n.ID(), i).Audio
				if prefs.Notifications && (n.Transport == gamepad.Bluetooth || n.USBRouting()) {
					controllerSound.start(i, n, prefs, testSpeaker)
				}
			})
		}
	})
	runErr := mygo.App.Run()
	st.flush()
	cancel()
	controllerSound.close()
	stopped := make(chan struct{})
	go func() { wg.Wait(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second): // hidden.json lets the next run clean up
		log.Println("driver tidak merespons saat keluar")
	}
	if runErr != nil {
		log.Fatal(runErr)
	}
}

// disconnect is the tray's: the window may be hidden, so a failure is told
// in a notification.
func disconnect(address uint64) {
	err := gamepad.Disconnect(address)
	if err == nil {
		return
	}
	log.Println(err)
	n := mygo.NewNotification(mygo.NotificationOptions{Title: "Stick gagal diputuskan", Body: err.Error()})
	if err := n.Show(); err != nil {
		log.Println("notifikasi:", err)
	}
}

// watchBattery keeps the tray's text current and tells of a low battery.
func watchBattery(ctx context.Context, mon *gamepad.Monitor, tray *mygo.Tray, notify *atomic.Bool, limit *atomic.Int32, open func(), sound func(int, gamepad.Snapshot)) {
	var low [gamepad.MaxPlayers]lowBattery
	last := ""
	var shown *byte // the icon in the tray
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		n := mon.Latest()
		tip := "Stikku · " + statusTitle(n)
		for i, p := range n.Players {
			if b := batteryText(p); b != "" {
				tip += fmt.Sprintf("\n%s: %s", playerName(i), b)
			}
		}
		if icon := trayIcon(n, int(limit.Load())); &icon[0] != shown {
			shown = &icon[0]
			if err := tray.SetIcon(icon, false); err != nil {
				log.Println("tray:", err)
			}
		}
		if tip != last {
			last = tip
			tray.SetToolTip(tip)
		}
		for i, p := range n.Players {
			if !low[i].check(p, int(limit.Load())) || !notify.Load() {
				continue
			}
			sound(i, p)
			note := mygo.NewNotification(mygo.NotificationOptions{
				Title: "Baterai " + playerName(i) + " lemah",
				Body:  fmt.Sprintf("Tersisa sekitar %d%%. Sambungkan kabel untuk mengisi.", p.State.Battery.Percent),
			})
			note.OnClick(open)
			if err := note.Show(); err != nil {
				log.Println("notifikasi:", err)
			}
		}
	}
}

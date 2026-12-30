package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"stikku/internal/audio"
	"stikku/internal/config"
	"stikku/internal/gamepad"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	audioOutputValues = []string{"speaker", "headset", "auto"}
	audioOutputNames  = []string{"Speaker internal", "Headset 3,5 mm", "Otomatis dari jack"}
	audioSourceNames  = []string{"Output multimedia Windows", "Output komunikasi Windows"}
)

type audioStatus struct {
	ID, Text  string
	Running   bool
	Streaming bool
	Waiting   bool
}

type controllerAudio struct {
	ctx      context.Context
	mon      *gamepad.Monitor
	profiles atomic.Pointer[config.Config]

	mu     sync.Mutex
	state  [gamepad.MaxPlayers]audioStatus
	cancel [gamepad.MaxPlayers]context.CancelFunc
	wg     sync.WaitGroup
	closed bool
}

func (a *controllerAudio) status() [gamepad.MaxPlayers]audioStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

func (a *controllerAudio) close() {
	a.mu.Lock()
	a.closed = true
	for _, stop := range a.cancel {
		if stop != nil {
			stop()
		}
	}
	a.mu.Unlock()
	a.wg.Wait()
}

func (a *controllerAudio) stop(player int, id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if stop := a.cancel[player]; stop != nil && a.state[player].ID == id {
		a.state[player].Text = "Menghentikan audio…"
		a.state[player].Streaming = false
		a.state[player].Waiting = false
		stop()
	}
}

type audioAction int

const (
	mirrorAudio audioAction = iota
	testSpeaker
	testHeadset
	testUSB
	testUSBSpeaker
	useUSBSpeaker
	useUSBJack
)

func (a *controllerAudio) start(player int, n gamepad.Snapshot, prefs config.Audio, action audioAction) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.cancel[player] != nil || !n.Connected || n.Kind != gamepad.DualShock4 ||
		(action >= testUSB) != (n.Transport == gamepad.USB) {
		return
	}
	id := n.ID()
	ctx, stop := context.WithCancel(a.ctx)
	a.cancel[player] = stop
	a.state[player] = audioStatus{ID: id, Text: "Menyiapkan audio…", Running: true, Streaming: action == mirrorAudio}
	a.wg.Go(func() {
		defer stop()
		err := a.run(ctx, player, id, n.Instance, prefs, action)
		a.mu.Lock()
		defer a.mu.Unlock()
		text := "Audio berhenti."
		if err != nil && !errors.Is(err, context.Canceled) {
			text = err.Error()
		} else if err == nil && (action == useUSBSpeaker || action == useUSBJack) {
			text = "Jalur USB dipilih. Atur volume dari Windows."
		} else if err == nil && action != mirrorAudio {
			text = "Nada uji selesai dikirim."
		}
		a.cancel[player] = nil
		a.state[player] = audioStatus{ID: id, Text: text}
	})
}

func (a *controllerAudio) run(ctx context.Context, player int, id, instance string, prefs config.Audio, action audioAction) error {
	if action >= testUSB {
		if err := a.mon.RouteUSB(ctx, player, id, instance, action == testUSBSpeaker || action == useUSBSpeaker); err != nil {
			return err
		}
		if action == useUSBSpeaker || action == useUSBJack {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		return audio.TestUSBDevice(ctx, instance)
	}
	settings := func() gamepad.DS4AudioSettings {
		current := prefs
		if c := a.profiles.Load(); action == mirrorAudio && c != nil {
			current = c.Settings(id, player).Audio
		}
		route := gamepad.DS4Speaker
		if action == testHeadset || action == mirrorAudio && current.Output == "headset" {
			route = gamepad.DS4Headset
		}
		return gamepad.DS4AudioSettings{
			Output: route, Speaker: current.SpeakerVolume, Headset: current.HeadsetVolume,
			Auto: action == mirrorAudio && current.Output == "auto",
		}
	}
	if action == mirrorAudio {
		send := func(ctx context.Context, _ gamepad.DS4AudioOutput, _ byte, next func([]byte) error) error {
			return a.mon.StreamDS4Audio(ctx, player, id, settings, next)
		}
		session := audio.Session{Level: func() byte { _, level := a.mon.AudioLevel(player, settings()); return level }}
		session.Progress = func(name string, buffer int, dropped uint64) {
			a.mu.Lock()
			defer a.mu.Unlock()
			if ctx.Err() == nil {
				a.state[player].Waiting = false
				a.state[player].Text = "Mencerminkan " + name
				if prefs.WindowsOutput {
					a.state[player].Text = "Output Windows aktif · " + name
				}
				a.state[player].Text += fmt.Sprintf(" · Antrean %d ms · %d frame PCM terbuang", buffer, dropped)
			}
		}
		var cable string
		if prefs.WindowsOutput {
			cable = prefs.CableID
			if cable == "" {
				return errors.New("Pilih output VB-CABLE")
			}
		}
		for {
			err := session.Play(ctx, send, prefs.Communications, cable)
			if !prefs.Resume || session.Endpoint == "" || !errors.Is(err, gamepad.ErrDS4Disconnected) || ctx.Err() != nil {
				return err
			}
			a.mu.Lock()
			if ctx.Err() != nil {
				a.mu.Unlock()
				return ctx.Err()
			}
			a.state[player].Waiting = true
			a.state[player].Text = "Menunggu DS4 yang sama tersambung kembali…"
			a.mu.Unlock()
			if err := waitForController(ctx, id, func() gamepad.Snapshot { return a.mon.Latest().Players[player] }); err != nil {
				return err
			}
		}
	}
	_, level := a.mon.AudioLevel(player, settings())
	frames, err := audio.EncodeToneAt(false, level)
	if err != nil {
		return err
	}
	return a.mon.StreamDS4Audio(ctx, player, id, settings, func(dst []byte) error {
		if len(frames) == 0 {
			return io.EOF
		}
		copy(dst, frames[:gamepad.DS4AudioGroupSize])
		frames = frames[gamepad.DS4AudioGroupSize:]
		return nil
	})
}

func waitForController(ctx context.Context, id string, latest func() gamepad.Snapshot) error {
	timeout := time.NewTimer(gamepad.Linger)
	defer timeout.Stop()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout.C:
			return errors.New("DS4 terputus. Mulai ulang audio.")
		case <-tick.C:
			n := latest()
			if !n.Connected {
				continue
			}
			if n.ID() != id || n.Kind != gamepad.DualShock4 || n.Transport != gamepad.Bluetooth {
				return errors.New("Controller berubah. Mulai ulang audio.")
			}
			if n.State.Full {
				return nil
			}
		}
	}
}

func (a *app) selectedAudioPlayer() (int, gamepad.Snapshot) {
	v := a.snap.Get()
	i := shown(v, a.chosen.Get())
	return i, v.Players[i]
}

func (a *app) audioPane() {
	if a.audio == nil {
		return
	}
	f := a.form
	isDS4 := func() bool {
		_, n := a.selectedAudioPlayer()
		return n.Kind == gamepad.DualShock4
	}
	usb := func() bool {
		_, n := a.selectedAudioPlayer()
		return n.Transport == gamepad.USB
	}
	status := func() audioStatus {
		i, n := a.selectedAudioPlayer()
		st := a.audioState.Get()[i]
		if n.ID() != st.ID {
			return audioStatus{}
		}
		return st
	}
	running := func() bool { return status().Running }
	start := func(action audioAction) {
		i, n := a.selectedAudioPlayer()
		prefs := f.readAudio()
		if action == mirrorAudio && prefs.WindowsOutput {
			prefs.CableID = a.selectedCable()
			if prefs.CableID == "" {
				return
			}
		}
		a.audio.start(i, n, prefs, action)
	}
	ui.Column().Style(pane).Children(func() {
		for i := range gamepad.MaxPlayers {
			ui.Show(func() bool { return a.audioState.Get()[i].Waiting }, func() {
				ui.Button(fmt.Sprintf("Batalkan sambung ulang audio P%d", i+1)).OnClick(func() { a.audio.stop(i, a.audioState.Get()[i].ID) })
			})
		}
		a.perController(func() {
			ui.Show(isDS4, func() {
				ui.Column().Style(card, s.Gap(12)).Children(func() {
					titled(iconBell, "Audio DualShock 4")
					ui.Show(usb, func() {
						ui.Show(func() bool { _, n := a.selectedAudioPlayer(); return n.USBRouting() }, func() {
							ui.Text(func() string {
								_, n := a.selectedAudioPlayer()
								if n.USBSpeaker {
									return "Output USB · Speaker internal"
								}
								return "Output USB · Headset 3,5 mm"
							}).Style(s.FontWeight(s.Bold))
							ui.Text("Pilih Headset Earphone (Wireless Controller) di Windows untuk kedua output. Atur volume dari Windows. VB-CABLE tidak diperlukan.").Style(muted)
							ui.Row().Style(s.Gap(8)).Children(func() {
								ui.Button("Speaker internal").Disabled(running).OnClick(func() { start(useUSBSpeaker) })
								ui.Button("Headset 3,5 mm").Disabled(running).OnClick(func() { start(useUSBJack) })
							})
							ui.Row().Style(s.Gap(8)).Children(func() {
								ui.PrimaryButton("Tes speaker USB").Disabled(running).OnClick(func() { start(testUSBSpeaker) })
								ui.Button("Tes jack USB").Disabled(running).OnClick(func() { start(testUSB) })
							})
							ui.Text("Tes memilih output dan mempertahankannya selama stik tersambung dan Stikku berjalan. Speaker memakai kanal kanan.").Style(muted)
						}, func() { ui.Text("Pengalihan audio USB memerlukan DualShock 4 V2 (054C:09CC).").Style(muted) })
					}, func() {
						ui.Text(func() string {
							_, n := a.selectedAudioPlayer()
							if !n.State.Full {
								return "Bluetooth tersambung · Menunggu laporan lengkap DS4…"
							}
							if n.OutputErr != "" {
								return "Gangguan output Bluetooth · " + n.OutputErr
							}
							return "Bluetooth tersambung · Input lengkap"
						}).Style(muted)
						a.audioSourcePane(running)
						ui.Select(f.audioOutput, ui.NewSignalFunc(audioOutputNames, slices.Equal)).Label("Output DS4")
						slider("Volume speaker", f.speakerVolume, 0, gamepad.DS4SpeakerMax, 1, func(v float64) string { return fmt.Sprintf("%.0f%%", v*100/gamepad.DS4SpeakerMax) })
						slider("Volume headset", f.headsetVolume, 0, gamepad.DS4HeadsetMax, 1, func(v float64) string { return fmt.Sprintf("%.0f%%", v*100/gamepad.DS4HeadsetMax) })
						ui.Text("Mulai dari 25% dan naikkan perlahan. Volume dan mute Windows juga berlaku.").Style(muted)
						ui.Switch(f.audioResume, "Lanjutkan audio jika DS4 tersambung kembali dalam 10 detik").Disabled(running)
						ui.Switch(f.audioNotifications, "Bunyikan nada saat baterai rendah")
						ui.Show(func() bool {
							_, n := a.selectedAudioPlayer()
							return n.State.Full
						}, func() {
							ui.Text(func() string {
								_, n := a.selectedAudioPlayer()
								if n.State.Headphones {
									return "Jack headset terdeteksi."
								}
								return "Jack headset tidak terdeteksi."
							}).Style(muted)
						})
						ui.Show(func() bool { return status().Streaming }, func() {
							ui.Button("Hentikan audio").OnClick(func() {
								i, n := a.selectedAudioPlayer()
								a.audio.stop(i, n.ID())
							})
						}, func() {
							ui.PrimaryButton("Mulai audio").Disabled(func() bool {
								return running() || f.audioMode.Get() == 1 && a.selectedCable() == ""
							}).OnClick(func() { start(mirrorAudio) })
							ui.Row().Style(s.Gap(8)).Children(func() {
								ui.Button("Tes speaker").Disabled(running).OnClick(func() { start(testSpeaker) })
								ui.Button("Tes headset").Disabled(running).OnClick(func() { start(testHeadset) })
							})
						})
					})
					ui.Show(func() bool { return status().Text != "" }, func() {
						ui.Text(func() string { return status().Text }).Style(muted)
					})
				})
			}, func() {
				ui.Text("Fitur audio controller ini tersedia untuk DualShock 4.").Style(muted)
			})
		})
	})
}

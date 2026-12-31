package main

import (
	"slices"

	"stikku/internal/audio"
	"stikku/internal/gamepad"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var usbSources = []string{"", "native", "cable"}

func (a *app) needsCable() bool {
	_, n := a.selectedAudioPlayer()
	f := a.form
	if n.USBRouting() {
		return f.usbMode.Get() == 1 && f.usbSource.Get() == 2
	}
	return n.Connected && n.Kind == gamepad.DualShock4 && n.Transport == gamepad.Bluetooth && f.audioMode.Get() == 1
}

func (a *app) usbSourcePane(running func() bool) {
	f := a.form
	ui.Segmented(f.usbSource, "Otomatis", "Wireless Controller", "VB-CABLE").Label("Sumber USB").Disabled(running)
	ui.Show(func() bool { return f.usbSource.Get() == 2 }, func() { a.cablePane(running) }, func() {
		ui.Text(func() string {
			if f.usbSource.Get() == 1 {
				return "Pilih Wireless Controller di Windows. Slider mengatur volume USB. Speaker memakai kanal kanan."
			}
			return "Jika output utama Windows memakai VB-CABLE, Stikku meneruskan suaranya ke stik. Selain itu, gunakan Wireless Controller. Untuk satu game, pilih VB-CABLE secara manual."
		}).Style(muted)
	})
}

type cableList struct {
	Output []audio.CableEndpoint
	Error  string
}

func sameCableList(a, b cableList) bool {
	return a.Error == b.Error && slices.Equal(a.Output, b.Output)
}

func (a *app) refreshCables() {
	if a.listAudioCables == nil || a.cablesLoading.Peek() {
		return
	}
	c := ui.Current()
	a.cablesLoading.Set(true)
	go func() {
		output, err := a.listAudioCables()
		list := cableList{Output: output}
		if err != nil {
			list.Error = err.Error()
		}
		c.Post(func() {
			a.cables.Set(list)
			a.cablesLoading.Set(false)
		})
	}()
}

func (a *app) selectedCable() string {
	id := a.form.audioCable.Get()
	list := a.cables.Get().Output
	if id == "" {
		if len(list) == 1 {
			return list[0].ID
		}
		// Only resolve the standard pair. Leave other installations to the user.
		if len(list) == 2 {
			for i, device := range list {
				if device.Name == "CABLE Input (VB-Audio Virtual Cable)" && list[1-i].Name == "CABLE In 16ch (VB-Audio Virtual Cable)" {
					return device.ID
				}
			}
		}
		return ""
	}
	if slices.ContainsFunc(list, func(device audio.CableEndpoint) bool { return device.ID == id }) {
		return id
	}
	return ""
}

func (a *app) audioSourcePane(running func() bool) {
	f := a.form
	ui.Segmented(f.audioMode, "Cerminkan audio", "Output Windows").Label("Mode audio").Disabled(running)
	ui.Show(func() bool { return f.audioMode.Get() == 0 }, func() {
		ui.Select(f.audioSource, ui.NewSignalFunc(audioSourceNames, slices.Equal)).Label("Sumber").Disabled(running)
		ui.Text("Suara diputar pada output Windows dan DS4.").Style(muted)
	}, func() {
		a.cablePane(running)
	})
}
func (a *app) cablePane(running func() bool) {
	f := a.form
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text("Perangkat output virtual")
		ui.Button("Pindai ulang").Disabled(func() bool { return running() || a.cablesLoading.Get() }).OnClick(a.refreshCables)
	})
	ui.Show(func() bool { return len(a.cables.Get().Output) > 0 }, func() {
		ids := func() []string {
			devices := a.cables.Get().Output
			out := make([]string, len(devices))
			for i, device := range devices {
				out[i] = device.ID
			}
			return out
		}
		labelFor := func(id string) string {
			for _, device := range a.cables.Get().Output {
				if device.ID == id {
					return device.Name
				}
			}
			return "Pilih output VB-CABLE"
		}
		ui.Show(func() bool {
			return len(a.cables.Get().Output) == 1 && f.audioCable.Get() == ""
		}, func() {
			ui.Text(func() string { return labelFor(a.selectedCable()) })
		}, func() {
			ui.SelectNamed(f.audioCable, ids, labelFor).Label("Output VB-CABLE").Disabled(running)
		})
		ui.Text("Untuk stereo, pilih CABLE Input. Pilih perangkat yang sama di mixer volume game, lalu tekan Mulai audio.").Style(muted)
	}, func() {
		ui.Text(func() string {
			if a.cablesLoading.Get() {
				return "Memeriksa perangkat audio Windows…"
			}
			if reason := a.cables.Get().Error; reason != "" {
				return "Pemeriksaan perangkat audio gagal. " + reason
			}
			return "VB-CABLE belum terdeteksi. Buka Pengaturan untuk mengunduhnya, lalu kembali dan klik Pindai ulang."
		}).Style(muted)
		ui.Button("Buka Pengaturan").OnClick(func() { a.tab.Set(settingTab) })
	})
}

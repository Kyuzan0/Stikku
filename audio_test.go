package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"stikku/internal/audio"
	"stikku/internal/engine"
	"stikku/internal/gamepad"
)

func TestAudioPaneSettings(t *testing.T) {
	v := sample()
	v.Players[0].Address = 42
	v.Players[0].Transport = gamepad.Bluetooth
	v.Players[0].State.Headphones = true
	a, saved := testApp(func() gamepad.View { return v }, engine.Status{})
	a.audio = &controllerAudio{}
	tt := tester(t, a, audioTab)
	if !tt.HasText("Jack headset terdeteksi.") || !tt.HasText("Cerminkan audio") || !tt.HasText("Output Windows") || !tt.HasText("Tes speaker") {
		t.Fatalf("audio pane is missing controls: %v", tt.Texts())
	}
	a.form.speakerVolume.Set(7)
	a.form.headsetVolume.Set(13)
	a.form.audioOutput.Set(audioOutputNames[2])
	a.form.audioSource.Set(audioSourceNames[1])
	a.form.audioNotifications.Set(true)
	a.form.audioResume.Set(true)
	tt.Advance(time.Second)
	click(t, tt, "Save")
	prefs := saved.Settings(v.Players[0].ID(), 0).Audio
	if prefs.SpeakerVolume != 7 || prefs.HeadsetVolume != 13 || prefs.Output != "auto" || !prefs.Communications || !prefs.Resume || !prefs.Notifications {
		t.Fatalf("wrong saved audio preferences: %+v", prefs)
	}
}

func TestAudioPaneStopsStreaming(t *testing.T) {
	v := sample()
	v.Players[0].Address = 42
	v.Players[0].Transport = gamepad.Bluetooth
	id := v.Players[0].ID()
	a, _ := testApp(func() gamepad.View { return v }, engine.Status{})
	a.audio = &controllerAudio{}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a.audio.cancel[0] = stop
	a.audio.state[0] = audioStatus{ID: id, Running: true, Streaming: true}
	a.audioState.Set(a.audio.status())
	tt := tester(t, a, audioTab)
	if tt.HasText("Tes speaker") {
		t.Fatal("the tone test should not compete with streaming")
	}
	click(t, tt, "Hentikan audio")
	st := a.audio.status()[0]
	if ctx.Err() != context.Canceled || st.Streaming || !st.Running {
		t.Fatalf("audio must stay busy until cancellation completes: %+v", st)
	}
}

func TestAudioPaneVirtualOutputRequiresValidCable(t *testing.T) {
	v := sample()
	v.Players[0].Address = 42
	v.Players[0].Transport = gamepad.Bluetooth
	a, saved := testApp(func() gamepad.View { return v }, engine.Status{})
	a.audio = &controllerAudio{}
	tt := tester(t, a, audioTab)
	click(t, tt, "Output Windows")
	if !tt.HasText("VB-CABLE belum terdeteksi. Buka Pengaturan untuk mengunduhnya, lalu kembali dan klik Pindai ulang.") {
		t.Fatalf("missing audio driver guidance: %v", tt.Texts())
	}
	if a.selectedCable() != "" {
		t.Fatal("Output Windows must not fall back to a physical device")
	}
	a.cables.Set(cableList{Output: []audio.CableEndpoint{{ID: "{0.0.0.00000000}.{cable}", Name: "CABLE Input (VB-Audio Virtual Cable)"}}})
	tt.Advance(time.Second)
	if !tt.HasText("CABLE Input (VB-Audio Virtual Cable)") || a.selectedCable() == "" {
		t.Fatalf("unique virtual endpoint was not offered: %v", tt.Texts())
	}
	// Saving the automatically displayed endpoint must persist its identity.
	tt.Advance(time.Second)
	click(t, tt, "Save")
	prefs := saved.Settings(v.Players[0].ID(), 0).Audio
	if !prefs.WindowsOutput || prefs.CableID != "{0.0.0.00000000}.{cable}" {
		t.Fatalf("wrong saved Windows output: %+v", prefs)
	}
	a.cables.Set(cableList{Output: []audio.CableEndpoint{{ID: "{0.0.0.00000000}.{other}", Name: "CABLE-A Input"}}})
	tt.Advance(time.Second)
	if a.selectedCable() != "" {
		t.Fatal("a saved endpoint that disappears must not be replaced automatically")
	}
}

func TestResumeRequiresSameController(t *testing.T) {
	n := gamepad.Snapshot{Kind: gamepad.DualShock4, Connected: true, Transport: gamepad.Bluetooth, Address: 42, State: gamepad.State{Full: true}}
	latest := func() gamepad.Snapshot { return n }
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	id := n.ID()
	if err := waitForController(ctx, id, latest); err != nil {
		t.Fatal(err)
	}
	n.Address++
	if err := waitForController(ctx, id, latest); err == nil || ctx.Err() != nil {
		t.Fatal("accepted replacement controller")
	}
	stop()
	if waitForController(ctx, id, latest) != context.Canceled {
		t.Fatal("stop ignored")
	}
}

func TestCancelWhileDisconnected(t *testing.T) {
	a, _ := testApp(func() gamepad.View { return gamepad.View{} }, engine.Status{})
	a.audio = &controllerAudio{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.audio.cancel[0] = cancel
	a.audio.state[0] = audioStatus{ID: "old", Running: true, Streaming: true, Waiting: true}
	a.audioState.Set(a.audio.status())
	tt := tester(t, a, audioTab)
	click(t, tt, "Batalkan sambung ulang audio P1")
	if ctx.Err() == nil {
		t.Fatal("waiting session not stopped")
	}
}

func TestUSBSecondController(t *testing.T) {
	v := sample()
	v.Players[0].Transport = gamepad.Bluetooth
	v.Players[0].Address = 42
	v.Players[1] = v.Players[0]
	v.Players[1].Address = 43
	v.Players[1].Transport = gamepad.USB
	v.Players[1].Instance = "HID\\VID_054C&PID_09CC&MI_03\\TEST"
	a, saved := testApp(func() gamepad.View { return v }, engine.Status{})
	a.audio = &controllerAudio{}
	tt := tester(t, a, audioTab)
	click(t, tt, "Stick 2")
	if !tt.HasText("Tes speaker") || !tt.HasText("Tes headset") || !tt.HasText("Cerminkan audio") || !tt.HasText("USB · DualShock 4 V2") || tt.HasText("Pindai ulang") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "Perkuat speaker USB")
	click(t, tt, "VB-CABLE")
	if !a.needsCable() || !tt.HasText("Pindai ulang") {
		t.Fatal(tt.Texts())
	}
	a.cables.Set(cableList{Output: []audio.CableEndpoint{{ID: "main", Name: "CABLE Input (VB-Audio Virtual Cable)"}, {ID: "wide", Name: "CABLE In 16ch (VB-Audio Virtual Cable)"}}})
	tt.Advance(time.Second)
	click(t, tt, "Save")
	stored := saved.Settings(v.Players[1].ID(), 1).Audio
	if !stored.USBBoost || stored.USBSource != "cable" || stored.CableID != "main" || stored.WindowsOutput {
		t.Fatal(stored)
	}
	click(t, tt, "Stick 1")
	click(t, tt, "Stick 2")
	if !a.needsCable() || a.selectedCable() != "main" {
		t.Fatal("USB source lost")
	}
	click(t, tt, "Wireless Controller")
	if a.needsCable() || tt.HasText("Pindai ulang") {
		t.Fatal("native blocked by cable")
	}
	click(t, tt, "Otomatis")
	click(t, tt, "Cerminkan audio")
	a.form.audioOutput.Set(audioOutputNames[2])
	a.form.speakerVolume.Set(39)
	a.form.audioResume.Set(true)
	tt.Advance(time.Second)
	click(t, tt, "Save")
	prefs := saved.Settings(v.Players[1].ID(), 1).Audio
	if !prefs.USBMirror || prefs.WindowsOutput || prefs.SpeakerVolume != 39 || !prefs.Resume || prefs.Output != "auto" {
		t.Fatal(prefs)
	}
	if usbSettings(prefs, true, mirrorAudio).Speaker || !usbSettings(prefs, false, mirrorAudio).Speaker {
		t.Fatal("wrong jack route")
	}
	click(t, tt, "Stick 1")
	if !tt.HasText("Cerminkan audio") || tt.HasText("USB · DualShock 4 V2") {
		t.Fatal(tt.Texts())
	}
}

func TestSpeakerSliderRange(t *testing.T) {
	v := sample()
	v.Players[0].Address = 42
	v.Players[0].Transport = gamepad.Bluetooth
	a, saved := testApp(func() gamepad.View { return v }, engine.Status{})
	a.audio = &controllerAudio{}
	tt := tester(t, a, audioTab)
	a.form.speakerVolume.Set(20)
	tt.Advance(time.Second)
	sp, ok := tt.AccessByRole(ui.RoleSlider, "Volume speaker")
	hp, found := tt.AccessByRole(ui.RoleSlider, "Volume headset")
	speaker, headset := sp.UnclippedBounds, hp.UnclippedBounds
	if !ok || !found || speaker.W != headset.W || speaker.H != headset.H || speaker.W < 80 {
		t.Fatalf("mismatched sliders: %+v %+v", speaker, headset)
	}
	tt.ClickAt(ui.Point{X: speaker.X + 10 + (speaker.W-20)*20/79, Y: speaker.Y + 10})
	tt.Key(0, ui.KeyRight)
	if a.form.speakerVolume.Get() != 21 {
		t.Fatal("speaker lost single-step precision")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Advance(time.Second)
	if !tt.HasText("25%") {
		t.Fatal(tt.Texts())
	}
	a.form.speakerVolume.Set(79)
	tt.Advance(time.Second)
	if !tt.HasText("100%") || !tt.HasText("50%") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "Save")
	if saved.Settings(v.Players[0].ID(), 0).Audio.SpeakerVolume != 79 {
		t.Fatal("level lost")
	}
}

func TestCablePairSelection(t *testing.T) {
	v := sample()
	v.Players[0].Address = 42
	v.Players[0].Transport = gamepad.Bluetooth
	a, saved := testApp(func() gamepad.View { return v }, engine.Status{})
	a.audio = &controllerAudio{}
	tt := tester(t, a, audioTab)
	click(t, tt, "Output Windows")
	a.cables.Set(cableList{Output: []audio.CableEndpoint{
		{ID: "wide", Name: "CABLE In 16ch (VB-Audio Virtual Cable)"},
		{ID: "standard", Name: "CABLE Input (VB-Audio Virtual Cable)"},
	}})
	tt.Advance(time.Second)
	click(t, tt, "Save")
	if saved.Settings(v.Players[0].ID(), 0).Audio.CableID != "standard" {
		t.Fatal("default cable not persisted")
	}
	a.form.audioCable.Set("wide")
	tt.Advance(time.Second)
	if a.selectedCable() != "wide" {
		t.Fatal("explicit 16-channel selection overridden")
	}
}

func TestUSBResumeIdentity(t *testing.T) {
	n := gamepad.Snapshot{Connected: true, Transport: gamepad.USB, Kind: gamepad.DualShock4, Address: 42, Instance: "HID\\VID_054C&PID_09CC&MI_03\\TEST", State: gamepad.State{Full: true}}
	id := n.ID()
	latest := func() gamepad.Snapshot { return n }
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if got, err := waitForUSB(ctx, id, latest); err != nil || got != n {
		t.Fatal(got, err)
	}
	n.Address++
	if _, err := waitForUSB(ctx, id, latest); err == nil || ctx.Err() != nil {
		t.Fatal("replacement accepted")
	}
	cancel()
	if _, err := waitForUSB(ctx, id, latest); err != context.Canceled {
		t.Fatal(err)
	}
}

package main

import (
	"context"
	"errors"
	"time"

	"stikku/internal/audio"
	"stikku/internal/config"
	"stikku/internal/gamepad"
)

func usbSettings(p config.Audio, jack bool, action audioAction) audio.USBSettings {
	speaker := p.Output != "headset" && !(p.Output == "auto" && jack)
	if action != mirrorAudio {
		speaker = action == testSpeaker
	}
	level := float32(p.HeadsetVolume) / gamepad.DS4HeadsetMax
	if speaker {
		level = float32(p.SpeakerVolume) / gamepad.DS4SpeakerMax
	}
	return audio.USBSettings{Speaker: speaker, Level: level, Boost: speaker && p.USBBoost && action == mirrorAudio}
}

func (a *controllerAudio) runUSB(ctx context.Context, i int, n gamepad.Snapshot, p config.Audio, action audioAction) error {
	id := n.ID()
	latest := func() gamepad.Snapshot { return a.mon.Latest().Players[i] }
	status := func(text string, waiting bool) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if ctx.Err() == nil {
			a.state[i].Text = text
			a.state[i].Waiting = waiting
		}
	}
	session := audio.USBSession{Auto: p.USBSource == "", Mirror: p.USBMirror, Communications: p.Communications, Test: action != mirrorAudio,
		Status: func(text string) { status(text, false) },
		Route: func(ctx context.Context, speaker bool, level byte) error {
			return a.mon.RouteUSBSource(ctx, i, id, n.Instance, speaker, level)
		},
		Settings: func() (audio.USBSettings, error) {
			current := latest()
			if !current.USBRouting() || current.ID() != id || current.Instance != n.Instance {
				return audio.USBSettings{}, errors.New("DS4 USB terputus")
			}
			prefs := p
			if c := a.profiles.Load(); action == mirrorAudio && c != nil {
				prefs = c.Settings(id, i).Audio
			}
			return usbSettings(prefs, current.State.Headphones, action), nil
		}}
	if !session.Mirror && !session.Test && p.USBSource == "cable" {
		if p.CableID == "" {
			return errors.New("Pilih output VB-CABLE")
		}
		session.CableID = p.CableID
	}
	for {
		err := session.Play(ctx, n.Instance)
		if err == nil || ctx.Err() != nil || !p.Resume || session.Test {
			return err
		}
		if now := latest(); now.Connected && now.Instance == n.Instance {
			return err
		}
		status("Menunggu DS4 USB yang sama…", true)
		var e error
		n, e = waitForUSB(ctx, id, latest)
		if e != nil {
			return e
		}
		status("Menyiapkan ulang audio USB…", false)
		// The USB audio function may register after its HID interface.
		deadline := time.Now().Add(3 * time.Second)
		for ctx.Err() == nil && time.Now().Before(deadline) {
			if !errors.Is(audio.CheckUSB(n.Instance), audio.ErrUSBEndpointMissing) {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
		}
	}
}
func waitForUSB(ctx context.Context, id string, latest func() gamepad.Snapshot) (gamepad.Snapshot, error) {
	timeout := time.NewTimer(gamepad.Linger)
	defer timeout.Stop()
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return gamepad.Snapshot{}, ctx.Err()
		case <-timeout.C:
			return gamepad.Snapshot{}, errors.New("DS4 USB terputus. Mulai ulang audio.")
		case <-t.C:
			n := latest()
			if !n.Connected {
				continue
			}
			if !n.USBRouting() || n.ID() != id {
				return gamepad.Snapshot{}, errors.New("Controller berubah. Mulai ulang audio.")
			}
			if n.State.Full {
				return n, nil
			}
		}
	}
}

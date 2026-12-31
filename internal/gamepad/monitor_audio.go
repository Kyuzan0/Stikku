package gamepad

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"sync/atomic"
	"time"
)

type audioRequest struct {
	usbLevel byte
	ctx      context.Context
	report   []byte
	result   chan error
}

// An audio connection belongs to a single open HID handle, not to the slot
// across reconnections. The slot writer is the only goroutine touching HID out.
type audioConnection struct {
	usbInstance string
	speaker     atomic.Bool
	id          string
	pending     chan audioRequest
	done        chan struct{}
	busy        atomic.Bool
}

type DS4AudioSettings struct {
	Output           DS4AudioOutput
	Auto             bool
	Speaker, Headset byte
}

var ErrDS4Disconnected = errors.New("DS4 Bluetooth terputus")
var ErrDS4AudioBusy = errors.New("audio controller sedang digunakan")

func (m *Monitor) AudioLevel(player int, prefs DS4AudioSettings) (DS4AudioOutput, byte) {
	route := prefs.Output
	if prefs.Auto {
		n := m.slots[player].latest.Load()
		if n != nil && n.State.Headphones {
			route = DS4Headset
		}
	}
	level := min(prefs.Speaker, DS4SpeakerMax)
	if route == DS4Headset {
		level = min(prefs.Headset, DS4HeadsetMax)
	}
	return route, level
}

func (m *Monitor) StreamDS4Audio(ctx context.Context, player int, id string, settings func() DS4AudioSettings, next func([]byte) error) error {
	if player < 0 || player >= len(m.slots) || id == "" || settings == nil || next == nil {
		return errors.New("setelan audio DS4 tidak valid")
	}
	conn := m.slots[player].audio.Load()
	if conn == nil || conn.usbInstance != "" || conn.id != id {
		return errors.New("DS4 Bluetooth tidak tersedia")
	}
	if !conn.busy.CompareAndSwap(false, true) {
		return ErrDS4AudioBusy
	}
	defer conn.busy.Store(false)
	currentRoute := DS4AudioOutput(0)
	currentVolume := byte(0)
	initial := settings()
	if initial.Speaker > DS4SpeakerMax || initial.Headset > DS4HeadsetMax || !validDS4Audio(initial.Output, 0, next) {
		return errors.New("setelan audio DS4 tidak valid")
	}
	err := playDS4Audio(ctx, func(ctx context.Context, report []byte) error {
		prefs := settings()
		route, level := m.AudioLevel(player, prefs)
		if report[0] == 0x11 {
			if report[21]|report[22]|report[24] == 0 {
				return conn.write(ctx, report)
			}
			currentRoute, currentVolume = route, level
			return conn.write(ctx, ds4RouteVolume(route, level))
		}
		if route != currentRoute || level != currentVolume {
			if err := conn.write(ctx, ds4RouteVolume(route, level)); err != nil {
				return err
			}
			currentRoute, currentVolume = route, level
		}
		report[5] = byte(route)
		return conn.write(ctx, report)
	}, initial.Output, 1, next)
	// A HID write may fail just before the reader notices a disconnect.
	if err != nil && ctx.Err() == nil && !errors.Is(err, ErrDS4Disconnected) {
		select {
		case <-conn.done:
			return errors.Join(err, ErrDS4Disconnected)
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
	return err
}

func ds4RouteVolume(route DS4AudioOutput, volume byte) []byte {
	b := ds4AudioVolume(route, volume)
	b[2] = 0xA0
	return b // the output writer adds the checksum for the selected mode and rate
}

func (c *audioConnection) write(ctx context.Context, report []byte) error {
	return c.submit(ctx, report, 0)
}
func (c *audioConnection) submit(ctx context.Context, report []byte, level byte) error {
	req := audioRequest{ctx: ctx, usbLevel: level, report: append([]byte(nil), report...), result: make(chan error, 1)}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		if c.usbInstance != "" {
			return errors.New("DS4 USB terputus")
		}
		return ErrDS4Disconnected
	case c.pending <- req:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-req.result:
		return err
	case <-c.done:
		if c.usbInstance != "" {
			return errors.New("DS4 USB terputus")
		}
		return ErrDS4Disconnected
	}
}

func (d *device) writeDS4Audio(ctx context.Context, report []byte, save bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Preserve normal input reports and the active polling interval while
	// audio is routed. A2 can suppress normal input on genuine DS4 V2.
	rate := byte(interval)
	if save {
		rate = saveInterval
	}
	report[1] = report[1]&0xC0 | rate
	if report[0] == 0x11 && report[2] != 0xA0 {
		report[2] = 0
	} else {
		report[2] = 0xA0
	}
	checksumAt := len(report) - 4
	crc := crc32.Update(crc32.ChecksumIEEE([]byte{0xA2}), crc32.IEEETable, report[:checksumAt])
	binary.LittleEndian.PutUint32(report[checksumAt:], crc)
	if err := d.writeAudioReport(ctx, report); err != nil {
		return fmt.Errorf("kirim audio DS4: %w", err)
	}
	if report[0] == 0x11 {
		d.audioPlaying = report[2] != 0
	}
	return nil
}

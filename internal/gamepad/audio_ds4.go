package gamepad

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"time"
)

// DS4AudioDevice describes a visible DS4 HID interface. It does not attest
// that the controller implements audio or that Windows exposes an audio endpoint.
type DS4AudioDevice struct {
	Product, Instance string
	Bluetooth         bool
}

func DS4AudioDevices() ([]DS4AudioDevice, error) {
	paths, err := find()
	if err != nil {
		return nil, err
	}
	var devices []DS4AudioDevice
	for _, path := range paths {
		if kind, _ := kindOf(path); kind == DualShock4 {
			devices = append(devices, DS4AudioDevice{product(path), instanceOf(path), overBluetooth(path)})
		}
	}
	return devices, nil
}

type DS4AudioOutput byte

const (
	DS4SpeakerMax                = 79
	DS4HeadsetMax                = 20
	DS4Speaker    DS4AudioOutput = 0x02
	DS4Headset    DS4AudioOutput = 0x24

	DS4SBCFrameSize    = 109
	DS4AudioGroupSize  = ds4FramesPerPacket * DS4SBCFrameSize
	ds4FramesPerPacket = 4
	ds4AudioPeriod     = 16 * time.Millisecond // four frames of 128 samples at 32 kHz
)

func (o DS4AudioOutput) MaxVolume() byte {
	if o == DS4Speaker {
		return DS4SpeakerMax
	}
	if o == DS4Headset {
		return DS4HeadsetMax
	}
	return 0
}
func ds4AudioVolume(output DS4AudioOutput, volume byte) []byte {
	b := make([]byte, btReportLen)
	b[0], b[1], b[2] = 0x11, 0xC0|interval, 0xA2
	b[3] = 0xB0 // left, right, speaker volume. Leave mic, motors and light alone.
	volume = min(volume, output.MaxVolume())
	if output == DS4Speaker {
		b[24] = volume
	} else {
		b[21], b[22] = volume, volume
	}
	seal(b)
	return b
}

func ds4AudioPacket(b []byte, output DS4AudioOutput, counter uint16, frames []byte) {
	clear(b)
	b[0], b[1], b[2] = 0x17, 0x40, 0xA2
	binary.LittleEndian.PutUint16(b[3:], counter)
	b[5] = byte(output)
	copy(b[6:], frames)
	checksumAt := len(b) - 4
	crc := crc32.Update(crc32.ChecksumIEEE([]byte{0xA2}), crc32.IEEETable, b[:checksumAt])
	binary.LittleEndian.PutUint32(b[checksumAt:], crc)
}

// PlayDS4Audio sends a finite, pre-encoded SBC clip to one Bluetooth DS4.
// The lab tool owns these writes and should be run with Stikku closed.
func PlayDS4Audio(ctx context.Context, output DS4AudioOutput, volume byte, frames []byte) error {
	const groupSize = ds4FramesPerPacket * DS4SBCFrameSize
	if (output != DS4Speaker && output != DS4Headset) || volume > output.MaxVolume() ||
		len(frames) == 0 || len(frames)%groupSize != 0 || len(frames)/groupSize > 125 {
		return errors.New("invalid test clip, output, or volume")
	}
	return StreamDS4Audio(ctx, output, volume, ds4Clip(frames))
}

func ds4Clip(frames []byte) func([]byte) error {
	return func(dst []byte) error {
		if len(frames) == 0 {
			return io.EOF
		}
		copy(dst, frames[:DS4AudioGroupSize])
		frames = frames[DS4AudioGroupSize:]
		return nil
	}
}

// StreamDS4Audio pulls four SBC frames per Bluetooth report until next returns
// io.EOF, fails, or ctx is canceled. Each call must fill the provided buffer
// without retaining it. Run with Stikku closed so there is one HID writer.
func StreamDS4Audio(ctx context.Context, output DS4AudioOutput, volume byte, next func([]byte) error) error {
	if !validDS4Audio(output, volume, next) {
		return errors.New("invalid DS4 audio output, volume, or source")
	}
	paths, err := find()
	if err != nil {
		return err
	}
	var selected string
	for _, path := range paths {
		if kind, _ := kindOf(path); kind != DualShock4 || !overBluetooth(path) {
			continue
		}
		if selected != "" {
			return errors.New("connect exactly one Bluetooth DS4 for the test")
		}
		selected = path
	}
	if selected == "" {
		return errors.New("no Bluetooth DS4 found")
	}
	d, err := openHID(selected)
	if err != nil {
		return err
	}
	defer d.close()

	return playDS4Audio(ctx, d.writeAudioReport, output, volume, next)
}

func validDS4Audio(output DS4AudioOutput, volume byte, next func([]byte) error) bool {
	return (output == DS4Speaker || output == DS4Headset) && volume <= output.MaxVolume() && next != nil
}

func (d *device) writeAudioReport(ctx context.Context, b []byte) error {
	// Windows HID acknowledges the descriptor-sized report. Keep the
	// CRC at the end of the logical packet and pad only the HID buffer.
	if len(b) < d.outLen {
		b = append(b, make([]byte, d.outLen-len(b))...)
	}
	n, err := d.out.Write(ctx, b, 100*time.Millisecond)
	if err == nil && n != len(b) {
		err = fmt.Errorf("%w (reported %d bytes for a %d-byte buffer, HID maximum %d)", io.ErrShortWrite, n, len(b), d.outLen)
	}
	return err
}

func nextPacketDeadline(previous, now time.Time) time.Time {
	target := previous.Add(ds4AudioPeriod)
	if now.Sub(target) >= ds4AudioPeriod {
		return now
	}
	return target
}

func playDS4Audio(ctx context.Context, write func(context.Context, []byte) error, output DS4AudioOutput, volume byte, next func([]byte) error) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		if stopErr := write(stopCtx, ds4AudioVolume(output, 0)); stopErr != nil {
			if errors.Is(err, context.Canceled) {
				err = nil
			}
			err = errors.Join(err, fmt.Errorf("mute DS4: %w", stopErr))
		}
	}()
	if err := write(ctx, ds4AudioVolume(output, volume)); err != nil {
		return fmt.Errorf("set DS4 volume: %w", err)
	}
	packet := make([]byte, 462)
	var frames [DS4AudioGroupSize]byte
	timer := time.NewTimer(ds4AudioPeriod)
	defer timer.Stop()
	deadline := time.Now()
	for index := uint64(0); ; index++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		if err := next(frames[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read audio source: %w", err)
		}
		for i := 0; i < len(frames); i += DS4SBCFrameSize {
			if frames[i] != 0x9C || frames[i+1] != 0x7F || frames[i+2] != 48 {
				return fmt.Errorf("invalid SBC header in DS4 audio packet %d", index)
			}
		}
		ds4AudioPacket(packet, output, uint16(index*ds4FramesPerPacket), frames[:])
		if err := write(ctx, packet); err != nil {
			return fmt.Errorf("send DS4 audio packet %d: %w", index, err)
		}
		// Anchor to the packet clock. After a stall, avoid a burst of stale packets.
		deadline = nextPacketDeadline(deadline, time.Now())
		timer.Reset(time.Until(deadline))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
}

package gamepad

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"testing"
	"testing/synctest"
	"time"
)

func TestDS4AudioPacket(t *testing.T) {
	frames := bytes.Repeat([]byte{0x5A}, 436)
	b := bytes.Repeat([]byte{0xFF}, 462)
	ds4AudioPacket(b, DS4Headset, 0x1234, frames)
	if !bytes.Equal(b[:6], []byte{0x17, 0x40, 0xA2, 0x34, 0x12, 0x24}) ||
		!bytes.Equal(b[6:442], frames) || !bytes.Equal(b[442:458], make([]byte, 16)) {
		t.Fatalf("wrong report header, audio payload or padding")
	}
	want := crc32.ChecksumIEEE(append([]byte{0xA2}, b[:458]...))
	if got := binary.LittleEndian.Uint32(b[458:]); got != want {
		t.Fatalf("CRC = %08x, want %08x", got, want)
	}
}

func TestDS4AudioMutesAfterFailedWrite(t *testing.T) {
	disconnect := errors.New("controller disconnected")
	calls := 0
	err := playDS4Audio(context.Background(), func(ctx context.Context, b []byte) error {
		calls++
		switch calls {
		case 1:
			if b[0] != 0x11 || b[3] != 0xB0 || b[21] != 0 || b[22] != 0 || b[24] != 10 {
				t.Fatalf("unexpected volume report: %x", b)
			}
		case 2:
			if b[0] != 0x17 || b[5] != byte(DS4Speaker) {
				t.Fatalf("unexpected audio report: %x", b[:6])
			}
			return disconnect
		case 3:
			if ctx.Err() != nil || b[0] != 0x11 || b[21] != 0 || b[22] != 0 || b[24] != 0 {
				t.Fatalf("invalid cleanup report: %x", b)
			}
		default:
			t.Fatal("sent another audio report after write failure")
		}
		return nil
	}, DS4Speaker, 10, func(frames []byte) error {
		for i := 0; i < len(frames); i += DS4SBCFrameSize {
			copy(frames[i:], []byte{0x9C, 0x7F, 48})
		}
		return nil
	})
	if !errors.Is(err, disconnect) || calls != 3 {
		t.Fatalf("got %d writes and %v", calls, err)
	}
}

func TestDS4AudioClipCompletes(t *testing.T) {
	frames := make([]byte, 2*DS4AudioGroupSize)
	for i := 0; i < len(frames); i += DS4SBCFrameSize {
		copy(frames[i:], []byte{0x9C, 0x7F, 48})
	}
	var reports [][]byte
	err := playDS4Audio(context.Background(), func(_ context.Context, b []byte) error {
		reports = append(reports, bytes.Clone(b))
		return nil
	}, DS4Speaker, 10, ds4Clip(frames))
	if err != nil || len(reports) != 4 {
		t.Fatalf("got %d writes and %v", len(reports), err)
	}
	for i, b := range reports[1:3] {
		if b[0] != 0x17 || b[5] != byte(DS4Speaker) || binary.LittleEndian.Uint16(b[3:]) != uint16(i*4) {
			t.Fatalf("report %d header = %x", i, b[:6])
		}
	}
	if reports[0][24] != 10 || reports[3][0] != 0x11 || reports[3][24] != 0 {
		t.Fatal("expected initial speaker volume and final mute")
	}
}

func TestHourOfAudioWithRumbleDelays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const packets = int(time.Hour / ds4AudioPeriod)
		start := time.Now()
		sent := 0
		err := playDS4Audio(context.Background(), func(_ context.Context, b []byte) error {
			if b[0] == 0x17 {
				if binary.LittleEndian.Uint16(b[3:]) != uint16(sent*4) {
					t.Fatal("counter discontinuity")
				}
				sent++
				if sent%10 == 0 {
					time.Sleep(10 * time.Millisecond)
				}
			}
			return nil
		}, DS4Speaker, 10, func(b []byte) error {
			if sent == packets {
				return io.EOF
			}
			for i := 0; i < len(b); i += DS4SBCFrameSize {
				copy(b[i:], []byte{0x9c, 0x7f, 48})
			}
			return nil
		})
		if err != nil || sent != packets || time.Since(start) != time.Hour {
			t.Fatalf("elapsed %v, reports %d, error %v", time.Since(start), sent, err)
		}
	})
}

func TestSpeakerHeadsetLimits(t *testing.T) {
	next := func([]byte) error { return io.EOF }
	if !validDS4Audio(DS4Speaker, 79, next) || validDS4Audio(DS4Speaker, 80, next) || validDS4Audio(DS4Headset, 21, next) {
		t.Fatal("invalid limits")
	}
	for _, route := range []DS4AudioOutput{DS4Speaker, DS4Headset} {
		for _, b := range [][]byte{ds4AudioVolume(route, 79), ds4RouteVolume(route, 79)} {
			if route == DS4Speaker && (b[24] != 79 || b[21]|b[22] != 0) {
				t.Fatal(b)
			}
			if route == DS4Headset && (b[24] != 0 || b[21] != 20 || b[22] != 20) {
				t.Fatal(b)
			}
		}
	}
}

package audio

import (
	"testing"

	"github.com/wieoapps/tinygo-bluetooth-classic/sbc"
	"stikku/internal/gamepad"
)

func TestStereoTone(t *testing.T) {
	frames, err := EncodeTone(true)
	if err != nil {
		t.Fatal(err)
	}
	decoder := sbc.NewDecoder()
	var before, after [2]int64
	for offset := 0; offset < len(frames); offset += gamepad.DS4SBCFrameSize {
		var pcm [256]int16
		cfg, n, err := decoder.Decode(frames[offset:offset+gamepad.DS4SBCFrameSize], pcm[:])
		if err != nil || n == 0 || cfg.SampleRate != 32000 || cfg.Mode != sbc.JointStereo || cfg.Bitpool != 48 || cfg.Allocation != sbc.SNR {
			t.Fatalf("decode frame %d: config=%+v n=%d err=%v", offset, cfg, n, err)
		}
		// Leave a margin around each tone to exclude the filter's settling time.
		frame := offset / gamepad.DS4SBCFrameSize
		var energy *[2]int64
		switch {
		case frame >= 10 && frame < 80:
			energy = &before
		case frame >= 160 && frame < 230:
			energy = &after
		default:
			continue
		}
		for i, sample := range pcm {
			energy[i%2] += int64(sample) * int64(sample)
		}
	}
	if before[0] == 0 || before[0] <= 10*before[1] || after[1] == 0 || after[1] <= 10*after[0] {
		t.Fatalf("wrong channel energy: left tone %v, right tone %v", before, after)
	}
}

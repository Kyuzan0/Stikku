package audio

import (
	"fmt"
	"math"

	"github.com/wieoapps/tinygo-bluetooth-classic/sbc"
	"stikku/internal/gamepad"
)

func ds4SBCConfig() sbc.Config {
	return sbc.Config{SampleRate: 32000, Mode: sbc.JointStereo, Blocks: 16,
		Subbands: 8, Allocation: sbc.SNR, Bitpool: 48}
}

func EncodeTone(stereo bool) ([]byte, error) {
	return EncodeToneAt(stereo, 20)
}

func EncodeToneAt(stereo bool, level byte) ([]byte, error) {
	cfg := ds4SBCConfig()
	enc, err := sbc.NewEncoder(cfg)
	if err != nil {
		return nil, err
	}
	const toneLength = 11520 // 360 ms
	const gapLength = 7680   // 240 ms
	const frameCount = 96
	if cfg.FrameLen() != gamepad.DS4SBCFrameSize {
		return nil, fmt.Errorf("unexpected SBC frame size %d", cfg.FrameLen())
	}
	if stereo {
		return encodeSamples(cfg, enc, 2*frameCount+48, toneLength, gapLength, true, level)
	}
	return encodeSamples(cfg, enc, frameCount, toneLength, gapLength, false, level)
}

func encodeSamples(cfg sbc.Config, enc *sbc.Encoder, frameCount, length, gap int, stereo bool, level byte) ([]byte, error) {
	pcm := make([]int16, cfg.FrameSamples()*2)
	out := make([]byte, frameCount*cfg.FrameLen())
	for frame := range frameCount {
		clear(pcm)
		for i := range cfg.FrameSamples() {
			sample := frame*cfg.FrameSamples() + i
			right := stereo && sample >= length+gap
			if right {
				sample -= length + gap
			}
			if sample >= length {
				continue
			}
			envelope := min(1, float64(min(sample, length-1-sample))/320)
			value := int16(3276 * float64(sliderGain(level)) * envelope * math.Sin(2*math.Pi*440*float64(sample)/float64(cfg.SampleRate)))
			if !right {
				pcm[2*i] = value
			}
			if !stereo || right {
				pcm[2*i+1] = value
			}
		}
		n, err := enc.Encode(pcm, out[frame*cfg.FrameLen():])
		if err != nil {
			return nil, err
		}
		if n != cfg.FrameLen() {
			return nil, fmt.Errorf("encoded %d bytes, expected %d", n, cfg.FrameLen())
		}
	}
	return out, nil
}

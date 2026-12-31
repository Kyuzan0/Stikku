package audio

// Keep filter state between WASAPI packets, never between devices or routes.
// All coefficients below are for the USB renderer's 32 kHz stereo PCM.
type usbSpeakerProcessor struct {
	bass, peak, gain float32
}

func (s *usbSpeakerProcessor) mix(dst, src []int16, p USBSettings, windows float32) {
	level := max(0, min(1, windows*p.Level))
	if !p.Speaker || !p.Boost || level == 0 {
		*s = usbSpeakerProcessor{}
		mixUSB(dst, src, p.Speaker, level)
		return
	}
	if s.gain == 0 {
		s.gain = 1
	}
	for i := 0; i < len(src); i += 2 {
		mono := (float32(src[i]) + float32(src[i+1])) * .5
		// Remove sub-bass that would otherwise drive the compressor on a small speaker.
		s.bass += .029 * (mono - s.bass)
		x := mono - s.bass
		// Fast attack, ~100 ms release. Keep louder passages near unity.
		s.peak = max(max(x, -x), s.peak*.99968755)
		target := min(float32(4), 28000/max(s.peak, 1))
		// Do not raise a near-silent background to full boost.
		if s.peak < 256 {
			target = 1 + 3*s.peak/256
		}
		s.gain = min(target, s.gain+.001*(target-s.gain))
		// USB route 3 plays the right channel. Scale after limiting so the
		// compressor cannot undo the user's volume setting.
		dst[i] = 0
		dst[i+1] = int16(float32(limitedSample(int16(max(-32768, min(32767, x*s.gain))), 1)) * level)
	}
}

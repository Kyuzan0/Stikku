package audio

import (
	"context"
	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"github.com/wieoapps/tinygo-bluetooth-classic/sbc"
	"io"
	"os"
	"runtime"
	"stikku/internal/gamepad"
	"testing"
)

func TestDecodedVolume(t *testing.T) {
	var s loopbackSource
	enc, err := sbc.NewEncoder(ds4SBCConfig())
	if err != nil {
		t.Fatal(err)
	}
	s.encoder = enc
	dec := sbc.NewDecoder()
	energy := func(level byte, windows float32) int64 {
		if err := s.setGain(sliderGain(level) * windows); err != nil {
			t.Fatal(err)
		}
		var total int64
		for packet := 0; packet < 3; packet++ {
			for i := range s.pcm {
				s.pcm[i] = int16((i/2%32 - 16) * 900)
			}
			var b [gamepad.DS4AudioGroupSize]byte
			if err := s.encode(b[:]); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < len(b); i += gamepad.DS4SBCFrameSize {
				var p [256]int16
				if _, _, err := dec.Decode(b[i:i+gamepad.DS4SBCFrameSize], p[:]); err != nil {
					t.Fatal(err)
				}
				if packet == 2 {
					for _, v := range p {
						total += int64(v) * int64(v)
					}
				}
			}
		}
		return total
	}
	full, half, quarter, mute, zero, again := energy(20, 1), energy(10, 1), energy(10, .5), energy(10, 0), energy(0, 1), energy(20, 1)
	t.Log(full, half, quarter, mute, zero, again)
	if full <= 3*half || half <= 3*quarter || quarter <= 0 || mute != 0 || zero != 0 || again != full {
		t.Fatal("unexpected decoded volume")
	}
}

func TestLiveControls(t *testing.T) {
	id := os.Getenv("STIKKU_TEST_ENDPOINT")
	if id == "" {
		t.Skip("requires active playback endpoint")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		t.Fatal(err)
	}
	defer ole.CoUninitialize()
	var e *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &e); err != nil {
		t.Fatal(err)
	}
	defer e.Release()
	d, err := openCable(e, id)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Release()
	var controls volumeControls
	controls.source, err = endpointVolume(d)
	if err != nil {
		t.Fatal(err)
	}
	defer controls.close()
	if err := controls.refresh(e, id); err != nil {
		t.Fatal(err)
	}
	gain, err := controls.gain()
	if err != nil {
		t.Fatal(err)
	}
	t.Log("distinct master", controls.master != nil, "combined level", gain)
}

func TestLiveVolumeRead(t *testing.T) {
	id := os.Getenv("STIKKU_TEST_ENDPOINT")
	if id == "" {
		t.Skip("requires active playback endpoint")
	}
	s := Session{Level: func() byte { return 10 }}
	err := s.Play(context.Background(), func(_ context.Context, _ gamepad.DS4AudioOutput, _ byte, next func([]byte) error) error {
		var buf [gamepad.DS4AudioGroupSize]byte
		for range 2 {
			if err := next(buf[:]); err != nil {
				return err
			}
		}
		return io.EOF
	}, false, id)
	if err != io.EOF || s.Endpoint != id {
		t.Fatalf("endpoint test failed: %v", err)
	}
}

func TestPeakHeadroom(t *testing.T) {
	if sliderGain(79) != 1 || sliderGain(10) != 0.5 {
		t.Fatal("unexpected gain")
	}
	last := int16(-32768)
	for i := -32768; i <= 32767; i++ {
		v := limitedSample(int16(i), 1)
		if v < last || v < -31000 || v > 31000 || (i >= -29000 && i <= 29000 && int(v) != i) {
			t.Fatal(i, v)
		}
		last = v
	}
}

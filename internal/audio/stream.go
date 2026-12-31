package audio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"github.com/wieoapps/tinygo-bluetooth-classic/sbc"

	"stikku/internal/gamepad"
)

const (
	// Four 16-ms packets. Retain recent audio when the radio falls behind.
	pcmSamplesPerPacket = 512 * 2
	loopbackQueueLimit  = 4 * pcmSamplesPerPacket
)

type loopbackSource struct {
	capture *wca.IAudioCaptureClient
	encoder *sbc.Encoder
	queue   []int16
	dropped uint64
	gain    float32
	pcm     [pcmSamplesPerPacket]int16
}

type Sender func(context.Context, gamepad.DS4AudioOutput, byte, func([]byte) error) error

// StreamWindows mirrors the current multimedia endpoint. ready runs after the first packet succeeds.
func StreamWindows(ctx context.Context, send Sender, output gamepad.DS4AudioOutput, volume byte, duration time.Duration, ready func(string), communications bool) error {
	role := uint32(wca.EMultimedia)
	if communications {
		role = wca.ECommunications
	}
	return streamEndpoint(ctx, send, output, volume, duration, ready, role, "", nil)
}

// StreamCable reads the selected virtual playback endpoint. It keeps using
// that endpoint if the Windows default changes and never falls back to it.
func StreamCable(ctx context.Context, send Sender, output gamepad.DS4AudioOutput, volume byte, duration time.Duration, ready func(string), id string) error {
	if id == "" {
		return errors.New("pilih perangkat VB-CABLE di tab Audio")
	}
	return streamEndpoint(ctx, send, output, volume, duration, ready, wca.EMultimedia, id, nil)
}

// Session pins a source across attempts to resume the same controller.
type Session struct {
	Endpoint string
	Level    func() byte
	Progress func(name string, bufferedMS int, droppedFrames uint64)
}

func (s *Session) Play(ctx context.Context, send Sender, communications bool, cable string) error {
	role := uint32(wca.EMultimedia)
	if communications {
		role = wca.ECommunications
	}
	return streamEndpoint(ctx, send, gamepad.DS4Speaker, 0, 0, nil, role, cable, s)
}

func streamEndpoint(ctx context.Context, send Sender, output gamepad.DS4AudioOutput, volume byte, duration time.Duration, ready func(string), role uint32, cableID string, session *Session) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if status, ok := err.(*ole.OleError); !ok || status.Code() != 1 {
			return err
		}
	}
	defer ole.CoUninitialize()

	var enumerator *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL,
		wca.IID_IMMDeviceEnumerator, &enumerator); err != nil {
		return err
	}
	defer enumerator.Release()
	var endpoint *wca.IMMDevice
	if cableID == "" {
		if err := enumerator.GetDefaultAudioEndpoint(wca.ERender, role, &endpoint); err != nil {
			return fmt.Errorf("default Windows audio output: %w", err)
		}
	} else {
		var err error
		endpoint, err = openCable(enumerator, cableID)
		if err != nil {
			return err
		}
	}
	defer endpoint.Release()
	var endpointID string
	if err := endpoint.GetId(&endpointID); err != nil {
		return fmt.Errorf("identify Windows audio output: %w", err)
	}
	if session != nil && session.Endpoint != "" && endpointID != session.Endpoint {
		return errors.New("Output Windows berubah. Mulai ulang audio.")
	}
	name, err := endpointName(endpoint)
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(name), "wireless controller") {
		return errors.New("choose a PC audio output before capturing Windows audio")
	}
	client, err := activateAudioClient(endpoint)
	if err != nil {
		return err
	}
	defer client.Release()

	const rate = 32000
	format := wca.WAVEFORMATEX{
		WFormatTag: wca.WAVE_FORMAT_PCM, NChannels: 2, NSamplesPerSec: rate,
		NAvgBytesPerSec: rate * 4, NBlockAlign: 4, WBitsPerSample: 16,
	}
	flags := uint32(wca.AUDCLNT_STREAMFLAGS_LOOPBACK | wca.AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM |
		wca.AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY)
	if err := client.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, flags, 1_000_000, 0, &format, nil); err != nil {
		if status, ok := err.(*ole.OleError); ok && uint32(status.Code()) == 0x8889000a {
			return fmt.Errorf("%s sedang dipakai. Hentikan sesi audio lain atau nonaktifkan mode eksklusif di Windows, lalu coba lagi.", name)
		}
		return fmt.Errorf("open 32 kHz stereo loopback for %s: %w", name, err)
	}
	var controls volumeControls
	if session != nil {
		controls.source, err = endpointVolume(endpoint)
		if err != nil {
			return err
		}
		defer controls.close()
		if err := controls.refresh(enumerator, endpointID); err != nil {
			return err
		}
	}
	var poll time.Time
	windowsGain := float32(1)
	source := loopbackSource{gain: 1, queue: make([]int16, 0, loopbackQueueLimit)}
	source.encoder, err = sbc.NewEncoder(ds4SBCConfig())
	if err != nil {
		return err
	}
	if err := client.GetService(wca.IID_IAudioCaptureClient, &source.capture); err != nil {
		return err
	}
	defer source.capture.Release()

	if err := client.Start(); err != nil {
		return fmt.Errorf("start Windows loopback: %w", err)
	}
	defer client.Stop()

	// The sender pulls the next group only after its previous HID write succeeded.
	sent := false
	var update time.Time
	var deadline time.Time
	if duration > 0 {
		deadline = time.Now().Add(duration)
	}
	checkOutputAt := time.Now().Add(time.Second)
	return send(ctx, output, volume, func(dst []byte) error {
		now := time.Now()
		if sent && !now.Before(update) {
			if ready != nil {
				ready(name)
				ready = nil
			}
			if session != nil {
				session.Endpoint = endpointID
				if session.Progress != nil {
					session.Progress(name, len(source.queue)/64, source.dropped/2)
				}
			}
			update = now.Add(time.Second)
		}
		sent = true
		if !deadline.IsZero() && !now.Before(deadline) {
			return io.EOF
		}
		if !now.Before(checkOutputAt) {
			if cableID != "" {
				var state uint32
				if err := endpoint.GetState(&state); err != nil || state != wca.DEVICE_STATE_ACTIVE {
					return errors.New("output VB-CABLE terputus")
				}
			} else if err := verifyOutput(enumerator, role, endpointID); err != nil {
				return err
			}
			if session != nil {
				if err := controls.refresh(enumerator, endpointID); err != nil {
					return err
				}
			}
			checkOutputAt = now.Add(time.Second)
		}
		if session != nil {
			if !now.Before(poll) {
				windowsGain, err = controls.gain()
				if err != nil {
					return fmt.Errorf("membaca volume Windows: %w", err)
				}
				poll = now.Add(40 * time.Millisecond)
			}
			gain := windowsGain
			if session.Level != nil {
				gain *= sliderGain(session.Level())
			}
			if err := source.setGain(gain); err != nil {
				return err
			}
		}
		return source.next(ctx, dst)
	})
}

func (s *loopbackSource) drain(ctx context.Context) error {
	for ctx.Err() == nil {
		var count uint32
		if err := s.capture.GetNextPacketSize(&count); err != nil {
			return fmt.Errorf("check Windows loopback: %w", err)
		}
		if count == 0 {
			break
		}
		var data *byte
		var flags uint32
		var devicePosition, qpcPosition uint64
		if err := s.capture.GetBuffer(&data, &count, &flags, &devicePosition, &qpcPosition); err != nil {
			return fmt.Errorf("read Windows loopback: %w", err)
		}
		if flags&wca.AUDCLNT_BUFFERFLAGS_SILENT != 0 {
			s.enqueue(nil, int(count)*2)
		} else if data != nil {
			s.enqueue(unsafe.Slice((*int16)(unsafe.Pointer(data)), int(count)*2), int(count)*2)
		}
		if err := s.capture.ReleaseBuffer(count); err != nil {
			return fmt.Errorf("release Windows loopback buffer: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}
func (s *loopbackSource) next(ctx context.Context, dst []byte) error {
	if err := s.drain(ctx); err != nil {
		return err
	}
	clear(s.pcm[:])
	n := copy(s.pcm[:], s.queue)
	s.queue = s.queue[:copy(s.queue, s.queue[n:])]
	return s.encode(dst)
}

func (s *loopbackSource) setGain(g float32) error {
	g = max(0, min(g, 1))
	if g == 0 && s.gain != 0 {
		// Clear filter history so mute also silences the first SBC frame.
		enc, err := sbc.NewEncoder(ds4SBCConfig())
		if err != nil {
			return err
		}
		s.encoder = enc
	}
	s.gain = g
	return nil
}
func (s *loopbackSource) encode(dst []byte) error {
	for i, v := range s.pcm {
		s.pcm[i] = limitedSample(v, s.gain)
	}
	const frameSamples = 128 * 2
	for i := 0; i < len(dst)/gamepad.DS4SBCFrameSize; i++ {
		frame := s.pcm[i*frameSamples : (i+1)*frameSamples]
		encoded, err := s.encoder.Encode(frame, dst[i*gamepad.DS4SBCFrameSize:])
		if err != nil {
			return err
		}
		if encoded != gamepad.DS4SBCFrameSize {
			return fmt.Errorf("encoded %d bytes in SBC frame", encoded)
		}
	}
	return nil
}

// enqueue keeps samples in channel order and drops old PCM before encoding.
func (s *loopbackSource) enqueue(samples []int16, count int) {
	keep := min(count, cap(s.queue))
	drop := max(0, len(s.queue)+keep-cap(s.queue))
	s.dropped += uint64(drop + count - keep)
	s.queue = s.queue[:copy(s.queue, s.queue[drop:])]
	start := len(s.queue)
	s.queue = s.queue[:start+keep]
	if samples == nil {
		clear(s.queue[start:])
	} else {
		copy(s.queue[start:], samples[count-keep:])
	}
}

func verifyOutput(enumerator *wca.IMMDeviceEnumerator, role uint32, originalID string) error {
	var endpoint *wca.IMMDevice
	if err := enumerator.GetDefaultAudioEndpoint(wca.ERender, role, &endpoint); err != nil {
		return fmt.Errorf("default Windows audio output unavailable: %w", err)
	}
	defer endpoint.Release()
	var currentID string
	if err := endpoint.GetId(&currentID); err != nil {
		return fmt.Errorf("identify current Windows audio output: %w", err)
	}
	if currentID != originalID {
		return errors.New("Windows audio output changed; start streaming again to use the new output")
	}
	return nil
}

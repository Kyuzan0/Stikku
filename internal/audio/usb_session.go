package audio

import (
	"context"
	"errors"
	"time"
	"unsafe"

	"github.com/moutend/go-wca/pkg/wca"
	"stikku/internal/gamepad"
)

type USBSettings struct {
	Speaker bool
	Boost   bool
	Level   float32
}

func (p USBSettings) hardwareLevel(cable bool) byte {
	if p.Speaker && p.Boost {
		return gamepad.DS4SpeakerMax
	}
	if cable {
		return 60
	}
	return 20
}

type USBSession struct {
	Mirror, Communications, Test bool
	SourceID, CableID            string
	Auto                         bool
	Settings                     func() (USBSettings, error)
	Route                        func(context.Context, bool, byte) error
	Status                       func(string)
}

func (s *USBSession) Play(ctx context.Context, instance string) error {
	if instance == "" {
		return errors.New("Pilih DS4 USB")
	}
	return withUSB(instance, func(e *wca.IMMDeviceEnumerator, d *wca.IMMDevice, name string) error {
		if s.Test {
			// Scale only the tone, leaving other applications at their current level.
			return s.control(ctx, d, name, nil, nil)
		}
		if s.Mirror {
			return s.mirror(ctx, e, d, name)
		}
		if !s.Auto {
			return s.output(ctx, e, d, name, s.CableID)
		}
		for ctx.Err() == nil {
			id, err := defaultCable(e)
			if err != nil {
				return err
			}
			run := *s
			run.SourceID = ""
			next := time.Now().Add(500 * time.Millisecond)
			run.Settings = func() (USBSettings, error) {
				if !time.Now().Before(next) {
					current, err := defaultCable(e)
					if err != nil {
						return USBSettings{}, err
					}
					if current != id {
						return USBSettings{}, errUSBSourceChanged
					}
					next = time.Now().Add(500 * time.Millisecond)
				}
				return s.Settings()
			}
			err = run.output(ctx, e, d, name, id)
			if err != errUSBSourceChanged {
				return err
			}
		}
		return ctx.Err()
	})
}

var errUSBSourceChanged = errors.New("output utama Windows berubah")

// Only a virtual cable may serve as a loopback source in automatic mode.
func defaultCable(e *wca.IMMDeviceEnumerator) (string, error) {
	var src *wca.IMMDevice
	if err := e.GetDefaultAudioEndpoint(wca.ERender, wca.EMultimedia, &src); err != nil {
		return "", err
	}
	defer src.Release()
	_, supported, err := cableLabel(src)
	if err != nil || !supported {
		return "", err
	}
	var id string
	err = src.GetId(&id)
	return id, err
}

func (s *USBSession) output(ctx context.Context, e *wca.IMMDeviceEnumerator, d *wca.IMMDevice, name, id string) (result error) {
	if id != "" {
		s.CableID = id
		src, err := openCable(e, id)
		if err != nil {
			return err
		}
		defer src.Release()
		return s.mirrorFrom(ctx, src, d, name, func(current string) error {
			var state uint32
			if current != id || src.GetState(&state) != nil || state != wca.DEVICE_STATE_ACTIVE {
				return errors.New("Output VB-CABLE terputus. Pindai ulang perangkat.")
			}
			return nil
		})
	}
	v, err := endpointVolume(d)
	if err != nil {
		return err
	}
	defer v.Release()
	var original, applied float32
	if err = v.GetMasterVolumeLevelScalar(&original); err != nil {
		return err
	}
	changed := false
	defer func() {
		var now float32
		if changed && v.GetMasterVolumeLevelScalar(&now) == nil && now == applied {
			if restoreErr := v.SetMasterVolumeLevelScalar(original, nil); restoreErr != nil {
				result = errors.Join(result, restoreErr)
			}
		}
	}()
	set := func(level float32) error {
		var current float32
		if err := v.GetMasterVolumeLevelScalar(&current); err != nil {
			return err
		}
		if !changed || current != applied {
			original = current
			changed = false
		}
		if current == level {
			return nil
		}
		if err := v.SetMasterVolumeLevelScalar(level, nil); err != nil {
			return err
		}
		changed = true
		return v.GetMasterVolumeLevelScalar(&applied)
	}
	return s.control(ctx, d, "USB langsung · "+name, set, nil)
}

func (s *USBSession) control(ctx context.Context, d *wca.IMMDevice, name string, set func(float32) error, pump func(USBSettings) error) (err error) {
	cable := s.CableID != "" && !s.Test && !s.Mirror
	var last USBSettings
	active := false
	defer func() {
		if active && last.Speaker {
			if set != nil {
				if e := set(0); e != nil {
					err = errors.Join(err, e)
				}
			}
			cleanup, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			if e := s.Route(cleanup, false, last.hardwareLevel(cable)); e != nil {
				err = errors.Join(err, e)
			}
		}
	}()
	interval := 50 * time.Millisecond
	if pump != nil {
		interval = 5 * time.Millisecond
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	var check time.Time
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !time.Now().Before(check) {
			p, e := s.Settings()
			if e != nil {
				return e
			}
			p.Level = max(0, min(1, p.Level))
			route := !active || last.Speaker != p.Speaker || last.hardwareLevel(cable) != p.hardwareLevel(cable)
			if route {
				// Lower the endpoint before changing routes, then apply the chosen level.
				if set != nil {
					if e = set(0); e != nil {
						return e
					}
				}
				level := p.hardwareLevel(cable)
				if !p.Speaker && active {
					level = last.hardwareLevel(cable)
				}
				if e = s.Route(ctx, p.Speaker, level); e != nil {
					return e
				}
				last.Speaker, last.Boost = p.Speaker, p.Boost
				active = true
			}
			if set != nil && (route || p.Level != last.Level) {
				if e = set(p.Level); e != nil {
					return e
				}
			}
			last = p
			if s.Test {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(100 * time.Millisecond):
				}
				return renderUSBTone(ctx, d, p.Level)
			}
			if route && s.Status != nil {
				label := "Headset"
				if p.Speaker {
					label = "Speaker internal"
					if p.Boost && pump != nil {
						label += " · Penguat adaptif aktif"
					} else if p.Boost {
						label += " · Penguat perangkat aktif"
					}
				}
				s.Status(name + " · " + label)
			}
			check = time.Now().Add(45 * time.Millisecond)
		}
		if pump != nil {
			if e := pump(last); e != nil {
				return e
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func validMirror(source, target, previous string) error {
	if source == "" || target == "" || source == target {
		return errors.New("Sumber dan tujuan sama. Pilih speaker PC sebagai sumber atau gunakan Output Windows.")
	}
	if previous != "" && source != previous {
		return errors.New("Sumber Windows berubah. Mulai ulang audio.")
	}
	return nil
}

func (s *USBSession) mirror(ctx context.Context, e *wca.IMMDeviceEnumerator, d *wca.IMMDevice, name string) error {
	role := uint32(wca.EMultimedia)
	if s.Communications {
		role = wca.ECommunications
	}
	var src *wca.IMMDevice
	if err := e.GetDefaultAudioEndpoint(wca.ERender, role, &src); err != nil {
		return err
	}
	defer src.Release()
	return s.mirrorFrom(ctx, src, d, name, func(id string) error { return verifyOutput(e, role, id) })
}

func (s *USBSession) mirrorFrom(ctx context.Context, src, d *wca.IMMDevice, name string, verify func(string) error) error {
	var from, to string
	if err := src.GetId(&from); err != nil {
		return err
	}
	if err := d.GetId(&to); err != nil {
		return err
	}
	if err := validMirror(from, to, s.SourceID); err != nil {
		return err
	}
	s.SourceID = from
	sourceName, err := endpointName(src)
	if err != nil {
		return err
	}
	vol, err := endpointVolume(src)
	if err != nil {
		return err
	}
	defer vol.Release()
	input, err := activateAudioClient(src)
	if err != nil {
		return err
	}
	defer input.Release()
	output, err := activateAudioClient(d)
	if err != nil {
		return err
	}
	defer output.Release()
	format := wca.WAVEFORMATEX{WFormatTag: wca.WAVE_FORMAT_PCM, NChannels: 2, NSamplesPerSec: 32000, NAvgBytesPerSec: 128000, NBlockAlign: 4, WBitsPerSample: 16}
	flags := uint32(wca.AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM | wca.AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY)
	if err := input.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, flags|wca.AUDCLNT_STREAMFLAGS_LOOPBACK, 1000000, 0, &format, nil); err != nil {
		return err
	}
	if err := output.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, flags, 600000, 0, &format, nil); err != nil {
		return err
	}
	q := loopbackSource{queue: make([]int16, 0, loopbackQueueLimit)}
	if err := input.GetService(wca.IID_IAudioCaptureClient, &q.capture); err != nil {
		return err
	}
	defer q.capture.Release()
	var render *wca.IAudioRenderClient
	if err := output.GetService(wca.IID_IAudioRenderClient, &render); err != nil {
		return err
	}
	defer render.Release()
	var size uint32
	if err := output.GetBufferSize(&size); err != nil {
		return err
	}
	if err := input.Start(); err != nil {
		return err
	}
	defer input.Stop()
	if err := output.Start(); err != nil {
		return err
	}
	defer output.Stop()
	var check, poll time.Time
	var gain float32
	var processor usbSpeakerProcessor
	prefix := "VB-CABLE · "
	if s.Mirror {
		prefix = "Cerminkan "
	}
	return s.control(ctx, d, prefix+sourceName+" → "+name, nil, func(p USBSettings) error {
		now := time.Now()
		if !now.Before(check) {
			if err := verify(from); err != nil {
				return err
			}
			check = now.Add(time.Second)
		}
		if !now.Before(poll) {
			gain, err = readLevel(vol)
			if err != nil {
				return err
			}
			poll = now.Add(50 * time.Millisecond)
		}
		if err := q.drain(ctx); err != nil {
			return err
		}
		var used uint32
		if err := output.GetCurrentPadding(&used); err != nil {
			return err
		}
		if used >= size {
			return nil
		}
		frames := min(size-used, uint32(len(q.queue)/2))
		if frames == 0 {
			return nil
		}
		var data *byte
		if err := render.GetBuffer(frames, &data); err != nil {
			return err
		}
		count := int(frames) * 2
		processor.mix(unsafe.Slice((*int16)(unsafe.Pointer(data)), count), q.queue[:count], p, gain)
		q.queue = q.queue[:copy(q.queue, q.queue[count:])]
		return render.ReleaseBuffer(frames, 0)
	})
}

func mixUSB(dst, src []int16, speaker bool, gain float32) {
	for i := 0; i < len(dst); i += 2 {
		l, r := src[i], src[i+1]
		if speaker {
			l, r = 0, int16((int32(l)+int32(r))/2)
		}
		dst[i], dst[i+1] = limitedSample(l, gain), limitedSample(r, gain)
	}
}

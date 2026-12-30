package audio

import (
	"context"
	"io"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"stikku/internal/gamepad"
)

// Close Stikku, connect one DS4 via Bluetooth, and play a synthetic sound
// through the default Windows output while this smoke test runs.
func TestLiveMonitorAudio(t *testing.T) {
	if os.Getenv("STIKKU_AUDIO_LIVE") != "1" {
		t.Skip("STIKKU_AUDIO_LIVE is not set")
	}
	ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
	mon := gamepad.NewMonitor()
	var reports atomic.Int64
	mon.OnState = func(i int, n gamepad.State) {
		if i == 0 && n.Full {
			reports.Add(1)
		}
	}
	done := make(chan struct{})
	go func() { mon.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()

	var slot gamepad.Snapshot
	for ctx.Err() == nil {
		slot = mon.Latest().Players[0]
		if slot.Connected && slot.Kind == gamepad.DualShock4 && slot.Transport == gamepad.Bluetooth && slot.State.Full {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if ctx.Err() != nil {
		t.Fatal("one Bluetooth DS4 with full reports is required")
	}
	mon.SetOutput(0, gamepad.Output{B: 80})
	time.Sleep(time.Second)
	baseline := reports.Load()
	route := gamepad.DS4AudioSettings{Output: gamepad.DS4Speaker, Speaker: 10}
	var started time.Time
	var midstreamReports int64
	if err := StreamWindows(ctx,
		func(ctx context.Context, _ gamepad.DS4AudioOutput, _ byte, next func([]byte) error) error {
			return mon.StreamDS4Audio(ctx, 0, slot.ID(), func() gamepad.DS4AudioSettings { return route }, func(packet []byte) error {
				if !started.IsZero() && midstreamReports == 0 && time.Since(started) > time.Second {
					midstreamReports = reports.Load() - baseline
					mon.SetOutput(0, gamepad.Output{G: 80})
				}
				return next(packet)
			})
		}, route.Output, route.Speaker, 5*time.Second, func(name string) {
			t.Logf("Streaming from %s", name)
			started = time.Now()
		}, false); err != nil {
		t.Fatal(err)
	}
	n := mon.Latest().Players[0]
	during := reports.Load() - baseline
	t.Logf("Full input reports: %d during baseline, %d in first second of streaming, %d across 5 seconds of streaming", baseline, midstreamReports, during)
	if !n.Connected || n.ID() != slot.ID() || n.OutputErr != "" || midstreamReports < 10 || during < 50 {
		t.Fatalf("DS4 input or effects did not stay active: %+v", n)
	}
}

func TestLiveSpeakerLevels(t *testing.T) {
	list := os.Getenv("STIKKU_SPEAKER_LEVELS")
	if list == "" {
		t.Skip("manual Bluetooth speaker test")
	}
	devices, err := gamepad.DS4AudioDevices()
	if err != nil || len(devices) != 1 || !devices[0].Bluetooth {
		t.Fatal("connect one Bluetooth DS4 only")
	}
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	mon := gamepad.NewMonitor()
	done := make(chan struct{})
	go func() { mon.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	var n gamepad.Snapshot
	for ctx.Err() == nil {
		n = mon.Latest().Players[0]
		if n.Connected && n.Kind == gamepad.DualShock4 && n.Transport == gamepad.Bluetooth && n.State.Full {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if ctx.Err() != nil || n.State.Headphones {
		t.Fatal("need full reports and no headphones")
	}
	mon.SetOutput(0, gamepad.Output{B: 70})
	time.Sleep(time.Second)
	tone, err := EncodeTone(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range strings.Split(list, ",") {
		level, err := strconv.Atoi(s)
		if err != nil || level < 1 || level > 79 {
			t.Fatal(s)
		}
		t.Log("level", level, "input rate", mon.Latest().Players[0].Rate)
		frames := append(append([]byte{}, tone...), tone...)
		err = mon.StreamDS4Audio(ctx, 0, n.ID(), func() gamepad.DS4AudioSettings {
			return gamepad.DS4AudioSettings{Output: gamepad.DS4Speaker, Speaker: byte(level)}
		}, func(b []byte) error {
			if len(frames) == 0 {
				return io.EOF
			}
			copy(b, frames)
			frames = frames[len(b):]
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(750 * time.Millisecond)
	}
}

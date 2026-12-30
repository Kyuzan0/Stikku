package gamepad

import (
	"context"
	"io"
	"testing"
	"time"
)

func TestMonitorAudioFollowsJackAndMutes(t *testing.T) {
	m := NewMonitor()
	conn := &audioConnection{id: "DS4", pending: make(chan audioRequest), done: make(chan struct{})}
	m.slots[0].audio.Store(conn)
	m.slots[0].latest.Store(&Snapshot{State: State{Full: true}})
	ctx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()

	writes := make(chan [][]byte, 1)
	go func() {
		var reports [][]byte
		defer func() { writes <- reports }()
		for {
			select {
			case <-ctx.Done():
				return
			case req := <-conn.pending:
				reports = append(reports, req.report)
				if req.report[0] == 0x17 {
					m.slots[0].latest.Store(&Snapshot{State: State{Full: true, Headphones: true}})
				}
				req.result <- nil
				if len(reports) == 5 {
					return
				}
			}
		}
	}()
	groups := 0
	err := m.StreamDS4Audio(ctx, 0, "DS4", func() DS4AudioSettings {
		return DS4AudioSettings{Output: DS4Speaker, Auto: true, Speaker: 79, Headset: 9}
	}, func(packet []byte) error {
		if groups == 2 {
			return io.EOF
		}
		groups++
		for i := 0; i < len(packet); i += DS4SBCFrameSize {
			copy(packet[i:], []byte{0x9C, 0x7F, 48})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reports := <-writes
	if len(reports) != 5 ||
		reports[0][24] != 79 || reports[0][21] != 0 || reports[1][5] != byte(DS4Speaker) ||
		reports[2][24] != 0 || reports[2][21] != 9 || reports[3][5] != byte(DS4Headset) ||
		reports[4][21] != 0 || reports[4][24] != 0 {
		t.Fatalf("unexpected routing, volume, or shutdown sequence: %x", reports)
	}
}

type jackLink struct {
	*fakeLink
	reports []State
}

func (l *jackLink) read(ctx context.Context) (State, error) {
	if len(l.reports) == 0 {
		return State{}, io.EOF
	}
	s := l.reports[0]
	l.reports = l.reports[1:]
	return s, nil
}
func TestJackContinuity(t *testing.T) {
	m := NewMonitor()
	l := &jackLink{fakeLink: &fakeLink{ds4BT: true, h: &hub{outs: map[string]Output{}}}}
	var states []State
	m.OnState = func(_ int, s State) { states = append(states, s) }
	l.reports = []State{{Full: true, Headphones: true, HeadsetMic: true}, {}, {Full: true}, {}, {Full: true, Headphones: true}}
	m.follow(context.Background(), l, 0)
	l.reports = []State{{}}
	m.follow(context.Background(), l, 0)
	if len(states) != 6 || !states[1].Headphones || !states[1].HeadsetMic || states[1].Full || states[3].Headphones || states[5].Headphones {
		t.Fatalf("jack state %+v", states)
	}
}
func TestPacketDeadlines(t *testing.T) {
	start := time.Now()
	deadline := start
	for i := 0; i < 125; i++ {
		deadline = nextPacketDeadline(deadline, deadline.Add(time.Millisecond))
	}
	if deadline.Sub(start) != 2*time.Second {
		t.Fatal("clock drift")
	}
	stalled := deadline.Add(time.Second)
	if nextPacketDeadline(deadline, stalled).Before(stalled) {
		t.Fatal("stale packet burst")
	}
}

package audio

import (
	"context"
	"testing"

	"stikku/internal/gamepad"
)

func TestVirtualCableDiscoveryFilter(t *testing.T) {
	for _, tc := range []struct {
		name, adapter string
		want          bool
	}{
		{"CABLE Input (VB-Audio Virtual Cable)", "", true},
		{"Audio game", "VB-Audio Cable A", true},
		{"Headphones (2- XFW-M18)", "", false},
		{"Speakers (Realtek(R) Audio)", "", false},
	} {
		if got := virtualCableName(tc.name, tc.adapter); got != tc.want {
			t.Errorf("virtualCableName(%q, %q) = %t, want %t", tc.name, tc.adapter, got, tc.want)
		}
	}
}

func TestStreamCableRejectsUnavailableEndpoint(t *testing.T) {
	for _, id := range []string{"", "{0.0.1.00000000}.{test}", "{0.0.0.00000000}.{6fbfa5b9-a299-4cb9-afc1-f51019707520}"} {
		send := func(context.Context, gamepad.DS4AudioOutput, byte, func([]byte) error) error {
			t.Fatalf("started HID sender for unavailable cable %q", id)
			return nil
		}
		if err := StreamCable(context.Background(), send, gamepad.DS4Speaker, 10, 0, nil, id); err == nil {
			t.Fatalf("accepted unavailable cable %q", id)
		}
	}
}

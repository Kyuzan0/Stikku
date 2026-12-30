package audio

import (
	"slices"
	"testing"
)

func TestLoopbackRetainsRecentSamples(t *testing.T) {
	source := loopbackSource{queue: make([]int16, 0, 8)}
	source.enqueue([]int16{1, 2, 3, 4, 5, 6}, 6)
	source.enqueue([]int16{7, 8, 9, 10}, 4)
	if !slices.Equal(source.queue, []int16{3, 4, 5, 6, 7, 8, 9, 10}) {
		t.Fatalf("queue contains %v", source.queue)
	}
	source.enqueue([]int16{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 10)
	if !slices.Equal(source.queue, []int16{3, 4, 5, 6, 7, 8, 9, 10}) {
		t.Fatalf("large capture kept %v", source.queue)
	}
	if source.dropped != 12 {
		t.Fatalf("dropped %d", source.dropped)
	}
	source.enqueue(nil, 4)
	if !slices.Equal(source.queue, []int16{7, 8, 9, 10, 0, 0, 0, 0}) {
		t.Fatalf("silent capture left %v", source.queue)
	}
}

package engine

import (
	"errors"
	"math"
	"time"

	"stikku/internal/gamepad"
)

// Motor is how a motor was found to run.
type Motor int

const (
	Graded Motor = iota // stronger with the level
	OnOff               // as strong at any level: it needs pulses
	Silent              // it does not shake
)

// The levels compared. A graded motor shakes far less at the low one.
const lowLevel, highLevel = 13, 255

// Calibrate finds how the motors of a player's controller run, by shaking
// it and reading its motion sensor. It takes about 12 seconds.
func (e *Engine) Calibrate(i int) (large, small Motor, err error) {
	p := &e.players[i]
	p.outMu.Lock()
	if p.trial != nil {
		p.outMu.Unlock()
		return 0, 0, errors.New("Pengukuran masih berjalan")
	}
	p.trial = &gamepad.Output{}
	p.sendOutput()
	p.outMu.Unlock()
	defer func() {
		p.outMu.Lock()
		p.trial = nil
		p.sendOutput()
		p.outMu.Unlock()
	}()

	shake := func(o gamepad.Output) (float64, error) {
		set := func(o gamepad.Output) {
			p.outMu.Lock()
			p.trial = &o
			p.sendOutput()
			p.outMu.Unlock()
		}
		set(o)
		time.Sleep(e.settle)
		var got [][3]int16
		p.mu.Lock()
		p.motion = &got
		p.mu.Unlock()
		time.Sleep(e.settle * 3 / 2)
		p.mu.Lock()
		p.motion = nil
		p.mu.Unlock()
		set(gamepad.Output{})
		time.Sleep(e.settle * 3 / 4)
		if len(got) < 20 {
			return 0, errors.New("Stick terputus atau sensornya tidak terbaca")
		}
		return spread(got), nil
	}
	rest, err := shake(gamepad.Output{})
	if err != nil {
		return 0, 0, err
	}
	if rest > 500 {
		return 0, 0, errors.New("Stick sedang bergerak. Letakkan di meja lalu coba lagi")
	}
	judge := func(output func(level uint8) gamepad.Output) (Motor, error) {
		var low, high float64
		for range 2 { // one reading may be off by a third
			l, err := shake(output(lowLevel))
			if err != nil {
				return 0, err
			}
			h, err := shake(output(highLevel))
			if err != nil {
				return 0, err
			}
			low, high = low+l/2, high+h/2
		}
		switch {
		case high < max(150, 4*rest):
			return Silent, nil
		case low > high/2:
			return OnOff, nil
		}
		return Graded, nil
	}
	if large, err = judge(func(l uint8) gamepad.Output { return gamepad.Output{Strong: l} }); err != nil {
		return 0, 0, err
	}
	small, err = judge(func(l uint8) gamepad.Output { return gamepad.Output{Weak: l} })
	return large, small, err
}

// spread returns the standard deviation of the readings, over all axes.
func spread(v [][3]int16) float64 {
	sum := 0.0
	for k := range 3 {
		mean := 0.0
		for _, x := range v {
			mean += float64(x[k]) / float64(len(v))
		}
		for _, x := range v {
			d := float64(x[k]) - mean
			sum += d * d / float64(len(v))
		}
	}
	return math.Sqrt(sum)
}

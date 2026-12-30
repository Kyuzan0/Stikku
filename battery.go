package main

import "stikku/internal/gamepad"

// lowBattery tells once per discharge that the battery is low.
type lowBattery struct {
	told bool
	id   string // of the controller told of
}

func (l *lowBattery) check(n gamepad.Snapshot, low int) bool {
	if !n.Connected || !n.State.Full || n.State.Battery.Fault || n.State.Battery.Unknown {
		return false
	}
	if n.ID() != l.id { // another controller took the place
		*l = lowBattery{id: n.ID()}
	}
	b := n.State.Battery
	if b.Cable || b.Percent > low+10 {
		l.told = false
		return false
	}
	if b.Percent > low || l.told {
		return false
	}
	l.told = true
	return true
}

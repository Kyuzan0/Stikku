package gamepad

import (
	"encoding/binary"
	"hash/crc32"
)

// parseDualSense decodes an input report. Until a calibration report is
// read, Bluetooth has the short one of a DualShock 4.
func parseDualSense(t Transport, b []byte) (State, error) {
	if len(b) == 0 {
		return State{}, ErrShort
	}
	var d []byte
	switch {
	case b[0] == 0x01 && t == USB:
		d = b[1:]
	case b[0] == 0x01:
		return Parse(t, b)
	case b[0] == 0x31 && t == Bluetooth:
		if len(b) < btReportLen {
			return State{}, ErrShort
		}
		b = b[:btReportLen]
		crc := crc32.Update(crc32.ChecksumIEEE([]byte{0xA1}), crc32.IEEETable, b[:btReportLen-4])
		if crc != binary.LittleEndian.Uint32(b[btReportLen-4:]) {
			return State{}, ErrCRC
		}
		d = b[2:]
	default:
		return State{}, ErrReport
	}
	if len(d) < 53 {
		return State{}, ErrShort
	}
	// The sticks and triggers come first, then a counter and the buttons.
	s := parseBasic([]byte{d[0], d[1], d[2], d[3], d[7], d[8], d[9], d[4], d[5]})
	s.Full = true
	for i := range s.Motion {
		s.Motion[i] = int16(binary.LittleEndian.Uint16(d[21+2*i:]))
	}
	s.Touch = [2]Touch{parseTouch(d[32:36]), parseTouch(d[36:40])}
	for i := range s.Touch { // its touchpad is taller
		s.Touch[i].Y = uint16(min(int(s.Touch[i].Y)*TouchHeight/1080, TouchHeight))
	}
	s.Battery = Battery{Percent: min(int(d[52]&0x0F)*10+5, 100)}
	switch d[52] >> 4 {
	case 0:
	case 1:
		s.Battery.Cable = true
	case 2:
		s.Battery = Battery{Percent: 100, Cable: true, Full: true}
	default:
		s.Battery = Battery{Fault: true, Cable: true}
	}
	return s, nil
}

// newVibration tells from the firmware report whether the controller runs
// its motors the newer way, as since version 2.21.
func newVibration(product string, firmware []byte) bool {
	return product == edge || len(firmware) >= 46 && binary.LittleEndian.Uint16(firmware[44:]) >= 2<<8|21
}

// lightSetup ends the animation that the light bar plays over Bluetooth, to
// be sent once before any color.
func lightSetup(t Transport, seq byte) []byte {
	return dualSense(t, seq, func(c []byte) { c[38], c[41] = 0x02, 0x02 })
}

// dualSense encodes the output for a DualSense. seq numbers the reports
// over Bluetooth.
func (o Output) dualSense(t Transport, seq byte, newer bool) []byte {
	return dualSense(t, seq, func(c []byte) {
		if newer {
			c[0], c[38] = 0x02, 0x04
		} else {
			c[0] = 0x03
		}
		c[1] = 0x04 // the light bar
		c[2], c[3] = o.Weak, o.Strong
		c[44], c[45], c[46] = o.R, o.G, o.B
	})
}

func dualSense(t Transport, seq byte, fill func([]byte)) []byte {
	b := make([]byte, 63)
	at := 1
	if t == USB {
		b[0] = 0x02
	} else {
		b = make([]byte, btReportLen)
		b[0], b[1], b[2] = 0x31, seq<<4, 0x10
		at = 3
	}
	fill(b[at:])
	if t != USB {
		seal(b)
	}
	return b
}

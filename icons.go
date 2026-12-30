package main

import (
	"stikku/assets"
	"stikku/internal/gamepad"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	iconTriangle, iconCircle = assets.Icon("triangle"), assets.Icon("circle")
	iconCross, iconSquare    = assets.Icon("cross"), assets.Icon("square")
	iconUp, iconDown         = assets.Icon("up"), assets.Icon("down")
	iconLeft, iconRight      = assets.Icon("left"), assets.Icon("right")
	iconController           = assets.Icon("controller")
	iconMonitor, iconSliders = assets.Icon("monitor"), assets.Icon("sliders")
	iconKeys, iconGame       = assets.Icon("keys"), assets.Icon("game")
	iconUSB, iconBluetooth   = assets.Icon("usb"), assets.Icon("bluetooth")
	iconLeaf, iconVibrate    = assets.Icon("leaf"), assets.Icon("vibrate")
	iconPower, iconSave      = assets.Icon("power"), assets.Icon("save")
	iconReset, iconTrash     = assets.Icon("reset"), assets.Icon("trash")
	iconBulb, iconTarget     = assets.Icon("bulb"), assets.Icon("target")
	iconProfile, iconCopy    = assets.Icon("profile"), assets.Icon("copy")
	iconWindow, iconWarning  = assets.Icon("window"), assets.Icon("warning")
	batteryIcons             = [...]*ui.SVG{assets.Icon("battery-empty"), assets.Icon("battery-low"), assets.Icon("battery-half"), assets.Icon("battery-high"), assets.Icon("battery-full")}
	iconGear, iconCheck      = assets.Icon("gear"), assets.Icon("check")
	iconInfo, iconFolder     = assets.Icon("info"), assets.Icon("folder")
	iconBell, iconDownload   = assets.Icon("bell"), assets.Icon("download")
	iconCharging             = assets.Icon("battery-charging")
)

// The colors players know the buttons by.
var (
	triangleColor = s.RGB(47, 191, 143)
	circleColor   = s.RGB(239, 82, 104)
	crossColor    = s.RGB(92, 141, 240)
	squareColor   = s.RGB(217, 116, 190)
)

func batteryIcon(n gamepad.Snapshot) *ui.SVG {
	b := n.State.Battery
	switch {
	case !n.State.Full || b.Unknown:
		return batteryIcons[0]
	case b.Fault:
		return iconWarning
	case b.Full:
		return batteryIcons[4]
	case b.Cable:
		return iconCharging
	}
	switch p := b.Percent; {
	case p <= 10:
		return batteryIcons[0]
	case p <= 30:
		return batteryIcons[1]
	case p <= 60:
		return batteryIcons[2]
	case p <= 85:
		return batteryIcons[3]
	}
	return batteryIcons[4]
}

func linkIcon(t gamepad.Transport) *ui.SVG {
	if t == gamepad.USB {
		return iconUSB
	}
	return iconBluetooth
}

// trayIcon tells the state of the controllers. low is the charge from which
// a battery is low.
func trayIcon(v gamepad.View, low int) []byte {
	if v.Count() == 0 {
		return assets.TrayIdle
	}
	for _, p := range v.Players {
		if b := p.State.Battery; p.Connected && p.State.Full && !b.Cable && !b.Fault && !b.Unknown && b.Percent <= low {
			return assets.TrayLow
		}
	}
	return assets.TrayOn
}

func size(px float32) s.Attr { return s.Of(s.Width(px), s.Height(px)) }

// content is an icon with a text, for buttons.
func content(icon *ui.SVG, text string) func() {
	return func() {
		ui.Icon(icon).Style(size(16))
		ui.Text(text).Style(s.NoWrap(true))
	}
}

// button has an icon. label names it where the text alone is not enough.
func button(icon *ui.SVG, text, label string) ui.Element {
	return ui.Button("").Label(label).Style(s.Gap(6)).Children(content(icon, text))
}

func primaryButton(icon *ui.SVG, text string) ui.Element {
	return ui.PrimaryButton("").Label(text).Style(s.Gap(6)).Children(content(icon, text))
}

// titled is the heading of a section.
func titled(icon *ui.SVG, text string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(icon).Style(size(18), s.TextColor(s.Palette.TextMuted))
		ui.Text(text).Style(heading)
	})
}

// tabs are like ui.Tabs, with icons.
func tabs(tab *ui.Signal[int]) {
	t := ui.TabsBase(tab)
	t.List.Style(s.Direction(s.Horizontal), s.Gap(4), s.NoShrink(true)).Children(func() {
		for i, c := range []struct {
			icon *ui.SVG
			name string
		}{
			{iconController, "Controller"}, {iconMonitor, "Monitor"}, {iconSliders, "Kontrol"},
			{iconKeys, "Tombol"}, {iconGear, "Pengaturan"}, {iconBell, "Audio"},
		} {
			on := func() bool { return tab.Get() == i }
			t.Tab().Label(c.name).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7), s.Padding(8, 10), s.Radius(6),
				s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)),
				s.Checked(s.TextColor(s.Palette.Text), s.FontWeight(s.Semibold))).
				Children(func() {
					ui.Icon(c.icon).Style(size(17))
					ui.Text(c.name)
				}).
				Draw(func(p *ui.Painter, r ui.Rect) {
					if tab.Peek() == i {
						p.Fill(ui.Rect{X: r.X + 6, Y: r.Y + r.H - 2, W: r.W - 12, H: 2}, s.Palette.Accent, 1)
					}
				}).
				Style(s.Dynamic(func() s.Attr { on(); return s.Attr{} }))
		}
	})
}

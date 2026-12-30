package gamepad

// Kind is a make of controller.
type Kind uint8

const (
	DualShock4 Kind = iota
	DualSense
	SwitchPro
	Xbox // and every other one that Windows gives games through XInput
)

func (k Kind) String() string {
	return [...]string{"DualShock 4", "DualSense", "Switch Pro", "Xbox"}[k]
}

// Sony tells controllers with a colored light, a touchpad, and a motion
// sensor that is read here.
func (k Kind) Sony() bool { return k == DualShock4 || k == DualSense }

// Native tells controllers that games made for Xbox controllers read by
// themselves: what they get cannot be changed here.
func (k Kind) Native() bool { return k == Xbox }

// What is printed on the buttons, in the order of Button. Buttons are told
// by their place: Cross is the lowest of the four whatever it is called.
var labels = [...][18]string{
	DualShock4: buttonNames,
	DualSense: {"Kotak", "Silang", "Bulat", "Segitiga", "L1", "R1", "L2", "R2",
		"Create", "Options", "L3", "R3", "PS", "Touchpad", "Atas", "Kanan", "Bawah", "Kiri"},
	SwitchPro: {"Y", "B", "A", "X", "L", "R", "ZL", "ZR",
		"−", "+", "L3", "R3", "Home", "Capture", "Atas", "Kanan", "Bawah", "Kiri"},
	Xbox: {"X", "A", "B", "Y", "LB", "RB", "LT", "RT",
		"View", "Menu", "LS", "RS", "Xbox", "Share", "Atas", "Kanan", "Bawah", "Kiri"},
}

// Label names button i as this controller does.
func (k Kind) Label(i int) string { return labels[k][i] }

// Pressed lists the names of buttons.
func (k Kind) Pressed(b Button) string {
	s := ""
	for i, n := range labels[k] {
		if b&(1<<i) != 0 {
			if s != "" {
				s += ", "
			}
			s += n
		}
	}
	return s
}

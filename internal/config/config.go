// Package config keeps the user's settings.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"stikku/internal/gamepad"
	"stikku/internal/pad"
)

// Profile is a set of controller settings. It is comparable.
type Profile struct {
	Name            string
	Color           [3]uint8
	Brightness      float64 // of the light bar, 0 to 1
	LeftDeadzone    float64
	RightDeadzone   float64
	TriggerDeadzone float64
	Rumble          float64 // strength, 0 to 1
	Pulse           bool    // of the large motor, see gamepad.Output
	PulseSmall      bool    // of the small motor
	Save            bool    // save the battery when it is low
	SaveBelow       float64 // the charge at which to, 0 to 1
	IdleMinutes     float64 // without input before turning off while saving; 0 is never
	Map             pad.Mapping
	Audio           Audio
}

type Audio struct {
	SpeakerVolume  uint8
	HeadsetVolume  uint8
	Output         string // speaker, headset, or auto
	WindowsOutput  bool
	USBBoost       bool
	USBMirror      bool
	USBSource      string // empty: automatic, native, or cable
	Resume         bool
	CableID        string
	Communications bool // use Windows default communications output
	Notifications  bool
}

// UnmarshalJSON leaves the default for what a file written by an older
// version lacks.
func (p *Profile) UnmarshalJSON(b []byte) error {
	type plain Profile
	v := plain(NewProfile(""))
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*p = Profile(v)
	return nil
}

// Device is the settings of one controller, which follow it whatever player
// it is.
type Device struct {
	ID       string  // as gamepad.Snapshot.ID gives
	Settings Profile // its Name is the user's name for the controller, or empty
}

// MaxDeadzone keeps some travel for the stick or trigger.
const MaxDeadzone = 0.5

type Config struct {
	Active      string // the profile of controllers without settings of their own
	Profiles    []Profile
	Devices     []Device
	Emulate     bool // show games an Xbox 360 controller
	Hide        bool // hide the real controllers from games meanwhile
	CloseToTray bool
	LowBattery  bool    // notify of a low battery
	LowBelow    float64 // the charge from which it is low, 0 to 1
	Theme       string  // "light", "dark", or empty for that of Windows
}

func NewProfile(name string) Profile {
	return Profile{Name: name, Color: [3]uint8{0, 64, 255}, Brightness: 1, Save: true, SaveBelow: 0.5, IdleMinutes: 10, LeftDeadzone: 0.08, RightDeadzone: 0.08,
		Rumble: 1, Map: pad.DefaultMapping(), Audio: Audio{SpeakerVolume: 10, HeadsetVolume: 10, Output: "speaker"}}
}

func Default() Config {
	return Config{Active: "Default", Profiles: []Profile{NewProfile("Default")}, CloseToTray: true, LowBattery: true, LowBelow: 0.2}
}

// Dir is where the app keeps its files.
func Dir() (string, error) {
	d, err := os.UserConfigDir()
	return filepath.Join(d, "Stikku"), err
}

// Migrate copies the files of DS4 Manager, as the app was called, to a dir
// that has no settings yet. The old ones stay.
func Migrate(dir string) error {
	from := filepath.Join(filepath.Dir(dir), "DS4 Manager")
	if _, err := os.Stat(filepath.Join(dir, "config.json")); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// The settings go last: with them it is done.
	for _, name := range []string{"window-state.json", "hidden.json", "config.json"} {
		b, err := os.ReadFile(filepath.Join(from, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		to := filepath.Join(dir, name)
		if err := os.WriteFile(to+".tmp", b, 0o600); err != nil {
			return err
		}
		if err := os.Rename(to+".tmp", to); err != nil {
			return err
		}
	}
	return nil
}

// Load reads a file; one that does not exist gives the defaults. A damaged
// one does too, with an error, and is kept beside with the suffix .bad.
func Load(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	c := Default()
	c.Profiles = nil
	if err := json.Unmarshal(b, &c); err != nil {
		os.Rename(path, path+".bad")
		return Default(), fmt.Errorf("pengaturan rusak, disimpan sebagai %s.bad: %w", filepath.Base(path), err)
	}
	c.fix()
	return c, nil
}

func clamp(v *float64, hi float64) { *v = max(0, min(*v, hi)) }

func (p *Profile) fix() {
	p.Audio.SpeakerVolume = min(p.Audio.SpeakerVolume, gamepad.DS4SpeakerMax)
	p.Audio.HeadsetVolume = min(p.Audio.HeadsetVolume, gamepad.DS4HeadsetMax)
	switch p.Audio.Output {
	case "speaker", "headset", "auto":
	default:
		p.Audio.Output = "speaker"
	}
	p.Name = strings.TrimSpace(p.Name)
	clamp(&p.Brightness, 1)
	clamp(&p.LeftDeadzone, MaxDeadzone)
	clamp(&p.RightDeadzone, MaxDeadzone)
	clamp(&p.TriggerDeadzone, MaxDeadzone)
	clamp(&p.Rumble, 1)
	clamp(&p.SaveBelow, 1)
	clamp(&p.IdleMinutes, 60)
	if p.Map == (pad.Mapping{}) {
		p.Map = pad.DefaultMapping()
	}
}

// fix makes a file edited by hand usable.
func (c *Config) fix() {
	c.LowBelow = max(0.1, min(c.LowBelow, 0.5))
	if c.Theme != "light" && c.Theme != "dark" {
		c.Theme = ""
	}
	seen := map[string]bool{}
	var ps []Profile
	for _, p := range c.Profiles {
		p.fix()
		if p.Name == "" || seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		ps = append(ps, p)
	}
	if len(ps) == 0 {
		ps = Default().Profiles
	}
	c.Profiles = ps
	if c.index(c.Active) < 0 {
		c.Active = ps[0].Name
	}
	ids := map[string]bool{}
	var ds []Device
	for _, d := range c.Devices {
		if d.ID == "" || ids[d.ID] {
			continue
		}
		ids[d.ID] = true
		d.Settings.fix()
		ds = append(ds, d)
	}
	c.Devices = ds
}

func (c *Config) index(name string) int {
	for i, p := range c.Profiles {
		if p.Name == name {
			return i
		}
	}
	return -1
}

// Current returns the active profile, to read or change.
func (c *Config) Current() *Profile { return &c.Profiles[max(c.index(c.Active), 0)] }

// Names lists the profiles.
func (c *Config) Names() []string {
	var out []string
	for _, p := range c.Profiles {
		out = append(out, p.Name)
	}
	return out
}

// Clone returns a copy that shares nothing.
func (c Config) Clone() Config {
	c.Profiles = append([]Profile(nil), c.Profiles...)
	c.Devices = append([]Device(nil), c.Devices...)
	return c
}

// playerColors light players 2 to 4 until their controllers get a color.
var playerColors = [...][3]uint8{1: {255, 0, 0}, 2: {0, 255, 0}, 3: {255, 0, 160}}

// Settings returns those of a controller. One without its own has the
// active profile, in a color that tells players apart.
func (c *Config) Settings(id string, player int) Profile {
	for _, d := range c.Devices {
		if d.ID == id {
			return d.Settings
		}
	}
	p := *c.Current()
	p.Name = ""
	if player > 0 && player < len(playerColors) {
		p.Color = playerColors[player]
	}
	return p
}

// SetSettings gives a controller settings of its own.
func (c *Config) SetSettings(id string, p Profile) {
	for i := range c.Devices {
		if c.Devices[i].ID == id {
			c.Devices[i].Settings = p
			return
		}
	}
	c.Devices = append(c.Devices, Device{ID: id, Settings: p})
}

// Profile returns the one of a name.
func (c *Config) Profile(name string) (Profile, bool) {
	if i := c.index(name); i >= 0 {
		return c.Profiles[i], true
	}
	return Profile{}, false
}

// SaveProfile keeps settings under a new name.
func (c *Config) SaveProfile(name string, p Profile) error {
	p.Name = strings.TrimSpace(name)
	switch {
	case p.Name == "":
		return errors.New("Isi nama profilnya dulu")
	case c.index(p.Name) >= 0:
		return errors.New("Nama sudah dipakai")
	}
	c.Profiles = append(c.Profiles, p)
	return nil
}

// RemoveProfile deletes one, unless controllers without settings have it.
func (c *Config) RemoveProfile(name string) {
	if i := c.index(name); i >= 0 && name != c.Active {
		c.Profiles = append(c.Profiles[:i:i], c.Profiles[i+1:]...)
	}
}

// Save replaces the file, which is never left half written.
func (c Config) Save(path string) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

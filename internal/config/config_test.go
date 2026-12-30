package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	c, err := Load(path)
	if err != nil || !reflect.DeepEqual(c, Default()) {
		t.Fatalf("missing file: %+v, %v", c, err)
	}
	c.SetSettings("a1", NewProfile("Merah"))
	c.Current().Map[1] = "Y"
	c.Current().Color = [3]uint8{1, 2, 3}
	c.CloseToTray, c.Emulate = false, true
	for range 2 { // the second save replaces the first
		if err := c.Save(path); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, c) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, c)
	}
}

func TestDamaged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, []byte(`{"Active":`), 0o600)
	if c, err := Load(path); err == nil || len(c.Profiles) != 1 {
		t.Errorf("%+v, %v", c, err)
	}
	if _, err := os.Stat(path + ".bad"); err != nil {
		t.Error("the damaged file is lost")
	}
	os.WriteFile(path, []byte(`{"Active":"x","Profiles":[{"Name":"a","LeftDeadzone":9,"Rumble":-1},{"Name":"a"},{"Name":" "}]}`), 0o600)
	c, err := Load(path)
	if err != nil || len(c.Profiles) != 1 || c.Active != "a" {
		t.Fatalf("%+v, %v", c, err)
	}
	if p := c.Current(); p.LeftDeadzone != MaxDeadzone || p.Rumble != 0 || p.Map[1] != "A" {
		t.Errorf("%+v", p)
	}
}

func TestProfiles(t *testing.T) {
	c := Default()
	old := c.Clone()
	if c.SaveProfile("Default", Profile{}) == nil || c.SaveProfile("  ", Profile{}) == nil {
		t.Error("took a bad name")
	}
	if err := c.SaveProfile(" Balap ", NewProfile("x")); err != nil {
		t.Error(err)
	}
	if p, ok := c.Profile("Balap"); !ok || p != NewProfile("Balap") || len(old.Profiles) != 1 {
		t.Errorf("%+v", c)
	}
	c.RemoveProfile("Default")
	c.RemoveProfile("Balap")
	if len(c.Profiles) != 1 || c.Active != "Default" {
		t.Errorf("%+v", c)
	}
}

func TestSettingsPerController(t *testing.T) {
	c := Default()
	if c.Settings("a", 0).Color != c.Current().Color || c.Settings("b", 1).Color == c.Settings("c", 2).Color {
		t.Error("colors do not tell players apart")
	}
	p := c.Settings("b", 1)
	p.Brightness, p.Rumble = 0.2, 0.3
	c.SetSettings("b", p)
	old := c.Clone()
	p.Rumble = 0.9
	c.SetSettings("b", p)
	if c.Settings("b", 0) != p || c.Settings("a", 0).Rumble != 1 || old.Settings("b", 0).Rumble != 0.3 {
		t.Errorf("%+v", c)
	}
}

// A file from before brightness and controllers keeps its settings.
func TestOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, []byte(`{"Active":"Default","PlayerColors":true,"Profiles":[{"Name":"Default","Color":[0,255,0],"Rumble":0.11}]}`), 0o600)
	c, err := Load(path)
	if p := c.Settings("a", 0); err != nil || p.Brightness != 1 || p.Rumble != 0.11 || p.Color != [3]uint8{0, 255, 0} {
		t.Errorf("%+v, %v", p, err)
	}
}

func TestMigrate(t *testing.T) {
	root := t.TempDir()
	dir, old := filepath.Join(root, "Stikku"), filepath.Join(root, "DS4 Manager")
	if err := Migrate(dir); err != nil {
		t.Fatal("nothing to copy:", err)
	}
	c := Default()
	c.SetSettings("a1", Profile{Name: "Hitam"})
	if err := c.Save(filepath.Join(old, "config.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "hidden.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		got, err := Load(filepath.Join(dir, "config.json"))
		if err != nil || got.Settings("a1", 0).Name != want {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	if err := Migrate(dir); err != nil {
		t.Fatal(err)
	}
	check("Hitam")
	if _, err := os.Stat(filepath.Join(dir, "hidden.json")); err != nil {
		t.Error(err)
	}
	// What was set since is not overwritten.
	c.SetSettings("a1", Profile{Name: "Baru"})
	if err := c.Save(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(dir); err != nil {
		t.Fatal(err)
	}
	check("Baru")
}

// Files of older versions have neither of these.
func TestNewAppSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	for in, want := range map[string]Config{
		`{"CloseToTray": false}`:              {LowBelow: 0.2},
		`{"LowBelow": 7, "Theme": "x"}`:       {LowBelow: 0.5, CloseToTray: true},
		`{"LowBelow": 0.35, "Theme": "dark"}`: {LowBelow: 0.35, Theme: "dark", CloseToTray: true},
	} {
		if err := os.WriteFile(p, []byte(in), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := Load(p)
		if err != nil || c.LowBelow != want.LowBelow || c.Theme != want.Theme || c.CloseToTray != want.CloseToTray {
			t.Errorf("%s: %+v, %v", in, c, err)
		}
	}
}

func TestPreAudioConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{\"Active\":\"Old\",\"Profiles\":[{\"Name\":\"Old\",\"Brightness\":0.4}]}"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil || c.Current().Brightness != 0.4 || c.Current().Audio != NewProfile("").Audio {
		t.Fatalf("migration %v %+v", err, c)
	}
}

func TestSpeakerLevelRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for _, level := range []byte{0, 10, 20, 40, 79, 255} {
		c := Default()
		c.Current().Audio.SpeakerVolume = level
		c.Current().Audio.HeadsetVolume = 79
		if err := c.Save(path); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.Current().Audio.SpeakerVolume != min(level, 79) || got.Current().Audio.HeadsetVolume != 20 {
			t.Fatal(level, got.Current().Audio, err)
		}
	}
}

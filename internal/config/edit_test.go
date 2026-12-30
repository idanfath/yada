package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEdit(t *testing.T) {
	for _, test := range []struct {
		name, before, after string
		change              func(*Config) error
	}{
		{"trust the first", "tab x", "tab x\n\n# Networks where yada may reach devices over Wi-Fi\n@wifi  My Home\n",
			func(c *Config) error { return c.Trust("My Home") }},
		{"trust another", "@wifi A\n", "@wifi A\n@wifi  My Home\n", func(c *Config) error { return c.Trust("My Home") }},
		{"distrust", "# keep\n@wifi  My Home\n@wifi My Home 5G\ntab x\n@wifi My Home", "# keep\n@wifi My Home 5G\ntab x\n",
			func(c *Config) error { return c.Distrust("My Home") }},
		{"on", "tab x\n", "tab x\n\n# Encrypted Wi-Fi, experimental\n@encrypt on\n", func(c *Config) error { return c.SetEncrypt(true) }},
		{"on again", "@encrypt off\ntab x\n@encrypt off\n", "@encrypt on\ntab x\n", func(c *Config) error { return c.SetEncrypt(true) }},
		{"off", "@encrypt on\ntab x\n", "@encrypt off\ntab x\n", func(c *Config) error { return c.SetEncrypt(false) }},
		{"first device", "# Devices\n", "# Devices\npixel  Pixel_8\n", func(c *Config) error { return c.AddDevice("pixel", "Pixel_8") }},
		{"another device", "tab x\n@wifi A\n", "tab x\npixel  Pixel_8\n@wifi A\n", func(c *Config) error { return c.AddDevice("pixel", "Pixel_8") }},
		{"device at the end", "tab x", "tab x\npixel  Pixel_8\n", func(c *Config) error { return c.AddDevice("pixel", "Pixel_8") }},
		{"off without a line", "tab x\n", "tab x\n", func(c *Config) error { return c.SetEncrypt(false) }},
	} {
		c, err := load(t, test.before)
		if err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(c.Path, link); err != nil {
			t.Fatal(err)
		}
		file := c.Path
		c.Path = link
		if err := test.change(c); err != nil {
			t.Errorf("%s: %v", test.name, err)
		}
		if got, _ := os.ReadFile(file); string(got) != test.after {
			t.Errorf("%s: got %q", test.name, got)
		}
		if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s: the link was replaced", test.name)
		}
		if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode is %v", test.name, info.Mode())
		}
		again, err := Load(file)
		if err != nil || again.Encrypt != c.Encrypt || len(again.Networks) != len(c.Networks) {
			t.Errorf("%s: loaded %v, %v, want %v", test.name, again, err, c)
		}
	}
}

func TestAddDeviceRefuses(t *testing.T) {
	c, err := load(t, "tab x\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, device := range [][2]string{{"tab", "y"}, {"two words", "y"}, {"", "y"}, {"ok", "two words"}, {"ok", "#y"}, {"ok", ""}} {
		if c.AddDevice(device[0], device[1]) == nil {
			t.Errorf("%q must be refused", device)
		}
	}
}

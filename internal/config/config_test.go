package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const sample = `# comment
tab       23043RP34G
fold      SM_F936*
*         mirror,use  default  --window-max=1200x800
tab       mirror,use  default  -b 4M --max-fps=45
fold,tab  mirror,use  --fast   -m 1024 --no-audio
`

func load(t *testing.T, text string) (*Config, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "devices")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(file)
}

func TestExpand(t *testing.T) {
	c, err := load(t, sample)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		device, command string
		args, want      []string
	}{
		{"tab", "mirror", nil, []string{"--window-max=1200x800", "-b", "4M", "--max-fps=45"}},
		{"fold", "use", []string{"--fast", "-S"}, []string{"--window-max=1200x800", "-m", "1024", "--no-audio", "-S"}},
		{"fold", "mic", nil, nil},
	} {
		got, err := c.Expand(test.device, test.command, test.args)
		if err != nil || !slices.Equal(got, test.want) {
			t.Errorf("%v: got %v, %v", test, got, err)
		}
	}
	if _, err := c.Expand("tab", "mic", []string{"--fast"}); err == nil {
		t.Error("--fast must be refused for mic")
	}
}

func TestEncrypt(t *testing.T) {
	for text, want := range map[string]bool{"": false, "@encrypt off\n": false, "@encrypt  on\n": true} {
		c, err := load(t, sample+text)
		if err != nil || c.Encrypt != want || len(c.Devices) != 2 {
			t.Errorf("%q: got %v, %v", text, c, err)
		}
	}
	for _, text := range []string{"@encrypt\n", "@encrypt yes\n", "@encrypt on off\n"} {
		if _, err := load(t, text); err == nil {
			t.Errorf("%q must be refused", text)
		}
	}
}

func TestDevice(t *testing.T) {
	c, _ := load(t, sample)
	if d, err := c.Device("fold"); err != nil || !d.Matches("SM_F936B") || d.Matches("SM_G991B") {
		t.Errorf("got %v, %v", d, err)
	}
	if _, err := c.Device("nope"); err == nil {
		t.Error("unknown device accepted")
	}
}

func TestBrokenLine(t *testing.T) {
	if _, err := load(t, "tab mirror default\n"); err == nil {
		t.Error("a line with three fields must be refused")
	}
}

func TestTrust(t *testing.T) {
	c, err := load(t, sample+"@wifi  Home 5G \n")
	if err != nil || !c.Trusts("Home 5G") || c.Trusts("Home") {
		t.Fatalf("got %q, %v", c.Networks, err)
	}
	if err := c.Trust("Café"); err != nil {
		t.Fatal(err)
	}
	again, err := Load(c.Path)
	if err != nil || !again.Trusts("Café") || !again.Trusts("Home 5G") || len(again.Devices) != 2 {
		t.Fatalf("got %+v, %v", again, err)
	}
}

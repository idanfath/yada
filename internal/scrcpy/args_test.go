package scrcpy

import (
	"slices"
	"testing"

	"yada/internal/config"
)

var devices = &config.Config{Devices: []config.Device{{Name: "tab", Model: "T"}, {Name: "fold", Model: "F"}}}

func TestParse(t *testing.T) {
	for _, test := range []struct {
		words []string
		want  map[string][]string
	}{
		{[]string{"tab,fold", "--fast"}, map[string][]string{"tab": {"--fast"}, "fold": {"--fast"}}},
		{[]string{"tab", "fold", "-m", "500"}, map[string][]string{"tab": nil, "fold": {"-m", "500"}}},
		{[]string{"tab", "--front", "fold", "--back"}, map[string][]string{"tab": {"--front"}, "fold": {"--back"}}},
		{[]string{"tab", "tab"}, nil},
		{[]string{"tab", "nope"}, nil},
		{[]string{"tab", "--a=b", "nope"}, nil},
		{[]string{"--front"}, nil},
		{nil, nil},
	} {
		targets, err := Parse(devices, test.words)
		if (err != nil) != (test.want == nil) || len(targets) != len(test.want) {
			t.Errorf("%v: got %v, %v", test.words, targets, err)
		}
		for _, target := range targets {
			if !slices.Equal(target.Args, test.want[target.Device.Name]) {
				t.Errorf("%v: got %v", test.words, targets)
			}
		}
	}
}

func TestFitWindow(t *testing.T) {
	wide := func() (size, bool) { return size{2880, 1800}, true }
	tall := func() (size, bool) { return size{904, 2316}, true }
	unknown := func() (size, bool) { return size{}, false }
	for _, test := range []struct {
		args   []string
		screen func() (size, bool)
		want   []string
	}{
		{[]string{"--window-max=1200x800"}, wide, []string{"--window-width=1200"}},
		{[]string{"--window-max=1200x800"}, tall, []string{"--window-height=800"}},
		{[]string{"--window-max=1200x800"}, unknown, nil},
		{[]string{"--camera-size=1280x720", "--window-max=600x500", "--capture-orientation=flip90"}, unknown,
			[]string{"--camera-size=1280x720", "--capture-orientation=flip90", "--window-height=500"}},
		{[]string{"--camera-size=1280x720", "--window-max=600x500", "--capture-orientation=180"}, unknown,
			[]string{"--camera-size=1280x720", "--capture-orientation=180", "--window-width=600"}},
		{[]string{"--camera-size=1280x720", "--window-max=600x500", "--capture-orientation=90", "--display-orientation=270"}, unknown,
			[]string{"--camera-size=1280x720", "--capture-orientation=90", "--display-orientation=270", "--window-width=600"}},
		{[]string{"--window-max=1200x800", "--window-height=500"}, wide, []string{"--window-height=500"}},
		{[]string{"--window-height=500", "--window-max=1200x800"}, wide, []string{"--window-width=1200"}},
		{[]string{"--camera-size=1000x1000", "--window-max=600x500"}, wide, []string{"--camera-size=1000x1000", "--window-height=500"}},
	} {
		got, err := fitWindow(test.args, test.screen)
		if err != nil || !slices.Equal(got, test.want) {
			t.Errorf("%v: got %v, %v", test.args, got, err)
		}
	}
	if _, err := fitWindow([]string{"--window-max=big"}, wide); err == nil {
		t.Error("a broken size must be refused")
	}
}

func TestParseCamera(t *testing.T) {
	for _, test := range []struct {
		command      string
		args         []string
		last         string
		mic, preview bool
	}{
		{"webcam", nil, "--camera-facing=back", false, false},
		{"webcam", []string{"--front", "--mic", "--preview"}, "--camera-facing=front", true, true},
		{"webcam", []string{"--preview", "--no-window", "--mic", "--no-mic"}, "--camera-facing=back", false, false},
		{"camera", []string{"--rotate=90"}, "--capture-orientation=90", false, false},
		{"camera", []string{"--flip"}, "--capture-orientation=flip0", false, false},
		{"camera", []string{"--flip", "--rotate=90"}, "--capture-orientation=flip270", false, false},
		{"camera", []string{"--rotate=90", "--rotate=0"}, "--capture-orientation=0", false, false},
	} {
		got, err := parseCamera(test.command, test.args)
		if err != nil || got.args[len(got.args)-1] != test.last || got.mic != test.mic || got.preview != test.preview {
			t.Errorf("%s %v: got %+v, %v", test.command, test.args, got, err)
		}
	}
	for _, args := range [][]string{{"--rotate=45"}, {"--rotate", "90"}, {"--mic"}, {"--preview"}} {
		if _, err := parseCamera("camera", args); err == nil {
			t.Errorf("%v must be refused", args)
		}
	}
}

package tui

import (
	"slices"

	"yada/internal/config"
)

var actions = []string{"mirror", "use", "control", "webcam", "camera", "mic"}

var about = map[string][]string{
	"mirror":  {"The screen in a window on the PC"},
	"use":     {"The screen in a window, with the keyboard and mouse captured"},
	"control": {"PC keyboard and mouse, no window", "Right Ctrl switches between the PC and the device", "Right Ctrl + Q stops it"},
	"webcam":  {"The camera as a webcam in PC apps"},
	"camera":  {"The camera in a window on the PC"},
	"mic":     {"The microphone in PC apps"},
}

type choice struct{ label, arg string }

type option struct {
	label   string
	choices []choice
	initial int
}

type cell struct{ device, action string }

func optionsFor(c *config.Config, at cell) []option {
	var options []option
	switch at.action {
	case "mirror", "use":
		options = []option{
			{label: "Sound", choices: []choice{{"on", ""}, {"off", "--no-audio"}}},
			{label: "Display", choices: []choice{{"on", ""}, {"off", "--turn-screen-off"}}},
		}
	case "webcam", "camera":
		options = []option{
			{label: "Camera", choices: []choice{{"back", "--back"}, {"front", "--front"}}},
			{label: "Rotate", choices: []choice{{"0", "--rotate=0"}, {"90", "--rotate=90"}, {"180", "--rotate=180"}, {"270", "--rotate=270"}}},
			{label: "Flip", choices: []choice{{"off", "--no-flip"}, {"on", "--flip"}}},
		}
		if at.action == "webcam" {
			options = append(options,
				option{label: "Microphone", choices: []choice{{"off", "--no-mic"}, {"on", "--mic"}}},
				option{label: "Preview", choices: []choice{{"off", "--no-window"}, {"on", "--preview"}}})
		}
	case "control":
		return nil
	}

	defaults, _ := c.Expand(at.device, at.action, nil)
	for i := range options {
		for _, arg := range defaults {
			if n := slices.IndexFunc(options[i].choices, func(c choice) bool { return c.arg == arg }); n >= 0 {
				options[i].initial = n
			}
		}
	}
	options = slices.DeleteFunc(options, func(o option) bool { return o.initial > 0 && o.choices[0].arg == "" })
	for _, flag := range c.Flags(at.device, at.action) {
		options = append(options, option{label: flag, choices: []choice{{"off", ""}, {"on", flag}}})
	}
	return options
}

type selection map[string]int

func (s selection) of(o option) int {
	if n, ok := s[o.label]; ok && n < len(o.choices) {
		return n
	}
	return o.initial
}

func arguments(options []option, chosen selection) []string {
	var args []string
	for _, o := range options {
		if n := chosen.of(o); n != o.initial {
			args = append(args, o.choices[n].arg)
		}
	}
	return args
}

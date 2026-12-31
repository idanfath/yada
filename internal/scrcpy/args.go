package scrcpy

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"yada/internal/config"
)

type Target struct {
	Device config.Device
	Args   []string
}

func deviceNames(c *config.Config, word string) []string {
	names := strings.Split(word, ",")
	for _, name := range names {
		if !slices.Contains(c.Names(), name) {
			return nil
		}
	}
	return names
}

func Parse(c *config.Config, words []string) ([]Target, error) {
	if len(words) == 0 {
		_, err := c.Device("")
		return nil, err
	}
	var targets []Target
	group, previous := 0, ""
	for _, word := range words {
		optionValue := strings.HasPrefix(previous, "-") && !strings.Contains(previous, "=")
		names := deviceNames(c, word)
		switch {
		case names != nil:
			group = len(targets)
			for _, name := range names {
				if slices.ContainsFunc(targets, func(t Target) bool { return t.Device.Name == name }) {
					return nil, fmt.Errorf("%s is listed twice", name)
				}
				device, err := c.Device(name)
				if err != nil {
					return nil, err
				}
				targets = append(targets, Target{Device: device})
			}
		case !strings.HasPrefix(word, "-") && !optionValue:
			return nil, fmt.Errorf("unknown device '%s' (%s)", word, strings.Join(c.Names(), ", "))
		default:
			for i := group; i < len(targets); i++ {
				targets[i].Args = append(targets[i].Args, word)
			}
		}
		previous = word
	}
	if len(targets) == 0 {
		_, err := c.Device("")
		return nil, err
	}
	return targets, nil
}

type cameraOptions struct {
	args         []string
	mic, preview bool
}

func parseCamera(command string, args []string) (cameraOptions, error) {
	var o cameraOptions
	var kept []string
	facing, rotation, flip := "--camera-facing=back", "", false
	crop, zoom := "", 1.0
	for _, arg := range args {
		name, value, _ := strings.Cut(arg, "=")
		switch {
		case arg == "--front" || arg == "--back":
			facing = "--camera-facing=" + arg[2:]
		case name == "--camera-id" || name == "--camera-facing":
			facing = ""
			kept = append(kept, arg)
		case name == "--rotate":
			if !slices.Contains([]string{"0", "90", "180", "270"}, value) {
				return o, fmt.Errorf("use --rotate=90, --rotate=180 or --rotate=270")
			}
			rotation = value
		case name == "--crop":
			if err := checkCrop(value); err != nil {
				return o, err
			}
			crop = value
		case name == "--zoom":
			var err error
			if zoom, err = parseZoom(value); err != nil {
				return o, err
			}
		case arg == "--flip":
			flip = true
		case arg == "--no-flip":
			flip = false
		case arg == "--mic" || arg == "--preview":
			if command != "webcam" {
				return o, fmt.Errorf("%s only works with webcam", arg)
			}
			o.mic = o.mic || arg == "--mic"
			o.preview = o.preview || arg == "--preview"
		case arg == "--no-mic":
			o.mic = false
		case command == "webcam" && arg == "--no-window":
			o.preview = false
		default:
			kept = append(kept, arg)
		}
	}
	o.args = []string{"--video-source=camera", "--no-audio", "--camera-size=1920x1080"}
	if facing != "" {
		o.args = append(o.args, facing)
	}
	o.args = append(o.args, kept...)
	if rotation != "" || flip {
		o.args = append(o.args, "--capture-orientation="+orientation(rotation, flip))
	}
	picture, ok := parseSize(lastValue(o.args, "--camera-size"))
	if !ok {
		return o, fmt.Errorf("use --camera-size=WIDTHxHEIGHT, e.g. --camera-size=1280x720")
	}
	if arg := cropArg(crop, zoom, picture, isSideways(lastValue(o.args, "--capture-orientation"))); arg != "" {
		o.args = append(o.args, arg)
	}
	return o, nil
}

func orientation(rotation string, flip bool) string {
	if rotation == "" {
		rotation = "0"
	}
	if !flip {
		return rotation
	}
	switch rotation {
	case "90":
		return "flip270"
	case "270":
		return "flip90"
	}
	return "flip" + rotation
}

type size struct{ width, height int }

var sizePattern = regexp.MustCompile(`^([1-9]\d*)x([1-9]\d*)$`)

func parseSize(text string) (size, bool) {
	m := sizePattern.FindStringSubmatch(text)
	if m == nil {
		return size{}, false
	}
	width, errW := strconv.Atoi(m[1])
	height, errH := strconv.Atoi(m[2])
	return size{width, height}, errW == nil && errH == nil
}

func fitWindow(args []string, screen func() (size, bool)) ([]string, error) {
	var out []string
	var limit, shape, cropped *size
	sideways := map[string]bool{}
	for _, arg := range args {
		flag, value, _ := strings.Cut(arg, "=")
		switch flag {
		case "--window-max":
			parsed, ok := parseSize(value)
			if !ok {
				return nil, fmt.Errorf("use --window-max=WIDTHxHEIGHT, e.g. --window-max=1200x800")
			}
			limit = &parsed
			out = slices.DeleteFunc(out, func(a string) bool {
				return strings.HasPrefix(a, "--window-width=") || strings.HasPrefix(a, "--window-height=")
			})
			continue
		case "--window-width", "--window-height":
			limit = nil
		case "--camera-size", "--new-display":
			dimensions, _, _ := strings.Cut(value, "/")
			if parsed, ok := parseSize(dimensions); ok {
				shape = &parsed
			}
		case "--crop":
			if parsed, ok := parseArea(value); ok {
				cropped = &parsed.size
			}
		case "--capture-orientation", "--display-orientation":
			sideways[flag] = isSideways(value)
		}
		out = append(out, arg)
	}
	if limit == nil {
		return out, nil
	}
	if shape == nil {
		current, ok := screen()
		if !ok {
			return out, nil
		}
		shape = &current
	} else if cropped != nil {
		shape = cropped
	}
	if sideways["--capture-orientation"] != sideways["--display-orientation"] {
		shape = &size{shape.height, shape.width}
	}
	if shape.width*limit.height > shape.height*limit.width {
		return append(out, fmt.Sprintf("--window-width=%d", limit.width)), nil
	}
	return append(out, fmt.Sprintf("--window-height=%d", limit.height)), nil
}

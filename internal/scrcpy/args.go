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

func cameraArgs(command string, args []string) (out []string, mic bool, err error) {
	facing := "--camera-facing=back"
	for _, arg := range args {
		switch {
		case arg == "--front" || arg == "--back":
			facing = "--camera-facing=" + arg[2:]
		case strings.HasPrefix(arg, "--camera-id"), strings.HasPrefix(arg, "--camera-facing"):
			facing = ""
			out = append(out, arg)
		case arg == "--mic":
			if command != "webcam" {
				return nil, false, fmt.Errorf("--mic only works with webcam")
			}
			mic = true
		case arg == "--no-mic":
			mic = false
		default:
			out = append(out, arg)
		}
	}
	base := []string{"--video-source=camera", "--no-audio", "--camera-size=1920x1080"}
	if facing != "" {
		base = append(base, facing)
	}
	return append(base, out...), mic, nil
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
	var limit, shape *size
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
	}
	if shape.width*limit.height > shape.height*limit.width {
		return append(out, fmt.Sprintf("--window-width=%d", limit.width)), nil
	}
	return append(out, fmt.Sprintf("--window-height=%d", limit.height)), nil
}

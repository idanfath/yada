package scrcpy

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	encoderStep = 8
	largestZoom = 4
	largestPart = 100
)

var (
	errCrop = errors.New("use --crop=square, a shape such as --crop=4:3, or pixels as --crop=WIDTH:HEIGHT:X:Y")
	errZoom = fmt.Errorf("use --zoom with a number from 1 to %d, e.g. --zoom=1.5", largestZoom)

	shapePattern  = regexp.MustCompile(`^([1-9]\d*):([1-9]\d*)$`)
	pixelsPattern = regexp.MustCompile(`^([1-9]\d*):([1-9]\d*):(\d+):(\d+)$`)
)

type area struct {
	size
	x, y int
}

func numbers(pattern *regexp.Regexp, text string) []int {
	m := pattern.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	var out []int
	for _, part := range m[1:] {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

func parseArea(text string) (area, bool) {
	n := numbers(pixelsPattern, text)
	if n == nil {
		return area{}, false
	}
	return area{size{n[0], n[1]}, n[2], n[3]}, true
}

func parseZoom(text string) (float64, error) {
	zoom, err := strconv.ParseFloat(text, 64)
	if err != nil || !(zoom >= 1 && zoom <= largestZoom) {
		return 0, errZoom
	}
	return zoom, nil
}

func checkCrop(text string) error {
	if text == "off" || text == "square" {
		return nil
	}
	if _, ok := parseArea(text); ok {
		return nil
	}
	shape := numbers(shapePattern, text)
	if shape == nil {
		return errCrop
	}
	if max(shape[0], shape[1]) > largestPart {
		return fmt.Errorf("--crop=%s is read as a shape, not as pixels: %w", text, errCrop)
	}
	return nil
}

func isSideways(orientation string) bool {
	return strings.HasSuffix(orientation, "90") || strings.HasSuffix(orientation, "270")
}

func lastValue(args []string, flag string) string {
	last := ""
	for _, arg := range args {
		if name, value, _ := strings.Cut(arg, "="); name == flag {
			last = value
		}
	}
	return last
}

func cropArg(crop string, zoom float64, picture size, sideways bool) string {
	whole := area{size: picture}
	pixels, exact := parseArea(crop)
	switch {
	case exact && zoom == 1:
		return "--crop=" + crop
	case exact:
		whole = pixels
	case crop == "" || crop == "off":
		if zoom == 1 {
			return ""
		}
	default:
		shape := []int{1, 1}
		if crop != "square" {
			shape = numbers(shapePattern, crop)
		}
		if sideways {
			shape[0], shape[1] = shape[1], shape[0]
		}
		whole.width = min(picture.width, picture.height*shape[0]/shape[1])
		whole.height = min(picture.height, picture.width*shape[1]/shape[0])
		whole.x = (picture.width - whole.width) / 2
		whole.y = (picture.height - whole.height) / 2
	}
	cut := func(length int) int {
		return max(encoderStep, int(float64(length)/zoom)/encoderStep*encoderStep)
	}
	width, height := cut(whole.width), cut(whole.height)
	x, y := (whole.x+(whole.width-width)/2)&^1, (whole.y+(whole.height-height)/2)&^1
	return fmt.Sprintf("--crop=%d:%d:%d:%d", width, height, x, y)
}

package ui

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

var (
	Out = isTerminal(os.Stdout)
	Err = isTerminal(os.Stderr)
	In  = isTerminal(os.Stdin)
)

func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}

func style(code, text string) string {
	if !Out || os.Getenv("NO_COLOR") != "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func Bold(text string) string   { return style("1", text) }
func Dim(text string) string    { return style("2", text) }
func Red(text string) string    { return style("31", text) }
func Green(text string) string  { return style("32", text) }
func Yellow(text string) string { return style("33", text) }
func Accent(text string) string { return style("36", text) }

var deviceColors = []string{"#5b8def", "#e08a4f", "#4fb286", "#b07fe0"}

func DeviceColor(position int) string { return deviceColors[max(0, position)%len(deviceColors)] }

func Hex(color, text string) string {
	var r, g, b int
	if _, err := fmt.Sscanf(color, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return text
	}
	return style(fmt.Sprintf("38;2;%d;%d;%d", r, g, b), text)
}

var escapes = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

func width(text string) int { return utf8.RuneCountInString(escapes.ReplaceAllString(text, "")) }

func Pad(text string, size int) string {
	return text + strings.Repeat(" ", max(0, size-width(text)))
}

func Table(rows [][]string) string {
	var sizes []int
	for _, row := range rows {
		for i, cell := range row {
			if i == len(sizes) {
				sizes = append(sizes, 0)
			}
			sizes[i] = max(sizes[i], width(cell))
		}
	}
	var out strings.Builder
	for _, row := range rows {
		line := " "
		for i, cell := range row {
			line += " " + Pad(cell, sizes[i]) + " "
		}
		out.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	return out.String()
}

func Fail(err error) {
	message := err.Error()
	first, rest, _ := strings.Cut(message, "\n")
	if Err && os.Getenv("NO_COLOR") == "" {
		first = "\x1b[31m✗\x1b[0m " + first
	} else {
		first = "yada: " + first
	}
	fmt.Fprintln(os.Stderr, first)
	for line := range strings.Lines(rest) {
		fmt.Fprintln(os.Stderr, "  "+strings.TrimSpace(line))
	}
}

func Logo() string {
	return "\n  " + Hex(DeviceColor(0), "●") + " " + Hex(DeviceColor(1), "●") + "  " + Bold("yada") + "  " + Dim("yet another device app") + "\n"
}

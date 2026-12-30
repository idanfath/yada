package control

import (
	"fmt"
	"slices"
	"strings"

	"yada/internal/ui"
)

type screen struct{ last string }

func (s *screen) status(text, color string) {
	line := ui.Hex(color, "●") + " " + text
	if color == colorIdle {
		line = ui.Dim("○") + " " + text
	}
	if !ui.Out {
		fmt.Println(text)
		return
	}
	s.last = line
	fmt.Print("\r\x1b[2K  " + line)
}

func (s *screen) log(text string) {
	if !ui.Out {
		fmt.Println(text)
		return
	}
	fmt.Print("\r\x1b[2K  " + text + "\n")
	if s.last != "" {
		fmt.Print("  " + s.last)
	}
}

func (s *screen) end() {
	if ui.Out {
		fmt.Print("\r\x1b[2K")
	}
	fmt.Println("  Stopped, keyboard + mouse are back on the PC")
}

func shorten(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		return slices.ContainsFunc(names, func(other string) bool { return strings.HasPrefix(name, other+" ") })
	})
}

func legend(devices []*device, inputs []string) string {
	rows := [][]string{
		{ui.Bold("Right Ctrl"), "PC / last device"},
		{ui.Bold("Right Ctrl + 0"), "PC"},
	}
	for _, d := range devices {
		rows = append(rows, []string{ui.Bold(fmt.Sprintf("Right Ctrl + %d", d.number)), ui.Hex(d.color, "●") + " " + d.Name})
	}
	rows = append(rows,
		[]string{ui.Bold("Right Ctrl + H B S"), "Home, Back, Recents"},
		[]string{ui.Bold("Right Ctrl + Q"), "Quit " + ui.Dim("(on the PC: Ctrl+C here)")})
	return "\n" + ui.Table(rows) + "\n  " + ui.Dim("Using "+strings.Join(shorten(inputs), ", ")) + "\n\n"
}

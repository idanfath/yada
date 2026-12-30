package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type style struct {
	fg, bg string
	bold   bool
}

func (s style) codes() string {
	codes := []string{"0"}
	if s.bold {
		codes = append(codes, "1")
	}
	for i, color := range []string{s.fg, s.bg} {
		var r, g, b int
		if n, _ := fmt.Sscanf(color, "#%02x%02x%02x", &r, &g, &b); n == 3 {
			codes = append(codes, fmt.Sprintf("%d8;2;%d;%d;%d", 3+i, r, g, b))
		}
	}
	return "\x1b[" + strings.Join(codes, ";") + "m"
}

type glyph struct {
	text  string
	style style
}

type hit struct {
	row, from, to int
	press         func()
}

type canvas struct {
	width, height, margin int
	cells                 [][]glyph
	hits                  []hit
}

func newCanvas(width, height, margin int) *canvas {
	c := &canvas{width: width, height: height, margin: margin, cells: make([][]glyph, height)}
	for y := range c.cells {
		c.cells[y] = make([]glyph, width)
		for x := range c.cells[y] {
			c.cells[y][x].text = " "
		}
	}
	return c
}

func (c *canvas) put(x, y int, text string, s style) int {
	if y < 0 || y >= c.height {
		return x
	}
	for _, r := range text {
		size := ansi.StringWidth(string(r))
		if size == 0 {
			continue
		}
		if x < 0 || x+size > c.width {
			break
		}
		if s.bg == "" {
			s.bg = c.cells[y][x].style.bg
		}
		c.cells[y][x] = glyph{string(r), s}
		for i := 1; i < size; i++ {
			c.cells[y][x+i] = glyph{"", s}
		}
		x += size
	}
	return x
}

func (c *canvas) fill(y int, bg string) {
	if y >= 0 && y < c.height {
		for x := range c.cells[y] {
			c.cells[y][x].style.bg = bg
		}
	}
}

func (c *canvas) click(x, y, size int, press func()) {
	c.hits = append(c.hits, hit{y, x, x + size, press})
}

func (c *canvas) pressed(x, y int) func() {
	for i := len(c.hits) - 1; i >= 0; i-- {
		if h := c.hits[i]; h.row == y && x-c.margin >= h.from && x-c.margin < h.to {
			return h.press
		}
	}
	return nil
}

func (c *canvas) String() string {
	var out strings.Builder
	for y, row := range c.cells {
		if y > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(strings.Repeat(" ", c.margin))
		current := style{}
		for _, g := range row {
			if g.style != current {
				out.WriteString(g.style.codes())
				current = g.style
			}
			out.WriteString(g.text)
		}
		if current != (style{}) {
			out.WriteString("\x1b[0m")
		}
	}
	return out.String()
}

func fit(text string, size int) string { return ansi.Truncate(clean(text), max(0, size), "…") }

func fitEnd(text string, size int) string {
	text = clean(text)
	if extra := ansi.StringWidth(text) - size; extra > 0 {
		return ansi.TruncateLeft(text, extra+1, "…")
	}
	return text
}

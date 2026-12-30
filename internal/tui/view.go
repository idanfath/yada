package tui

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"yada/internal/adb"
	"yada/internal/ui"
)

const (
	minWidth  = 70
	maxWidth  = 78
	minHeight = 16
	formLeft  = 18
	gridLeft  = 23
	nameSize  = 7
)

type palette struct{ text, soft, muted, faint, raised, block, blockText, onDevice, warn string }

var (
	darkPalette = palette{text: "#ededed", soft: "#b4b4b9", muted: "#8d8d93", faint: "#4a4a50", raised: "#232325",
		block: "#ededed", blockText: "#141415", onDevice: "#0f0f10", warn: "#e5645a"}
	lightPalette = palette{text: "#171717", soft: "#45454a", muted: "#6c6c72", faint: "#c4c4c9", raised: "#ececee",
		block: "#171717", blockText: "#fafafa", onDevice: "#0f0f10", warn: "#c0392f"}
)

type screen struct {
	*canvas
	palette
	model *model
	left  int
	right int
}

func (s *screen) text(x, y int, text string) int { return s.put(x, y, text, style{fg: s.palette.text}) }
func (s *screen) strong(x, y int, text string) int {
	return s.put(x, y, text, style{fg: s.palette.text, bold: true})
}
func (s *screen) soft(x, y int, text string) int { return s.put(x, y, text, style{fg: s.palette.soft}) }
func (s *screen) muted(x, y int, text string) int {
	return s.put(x, y, text, style{fg: s.palette.muted})
}
func (s *screen) rule(y int) {
	s.put(s.left, y, strings.Repeat("─", s.right-s.left), style{fg: s.faint})
}

func (s *screen) top(name, right string) {
	x := s.put(s.left, 1, "●", style{fg: ui.DeviceColor(0)})
	x = s.put(x+1, 1, "●", style{fg: ui.DeviceColor(1)})
	x = s.strong(x+2, 1, "yada")
	if name != "" {
		x = s.muted(x+2, 1, name)
	}
	right = fitEnd(right, s.right-x-2)
	s.muted(s.right-len([]rune(right)), 1, right)
	s.rule(2)
}

type hint struct {
	key, label string
	press      string
	optional   bool
}

func (s *screen) keys(y int, hints ...hint) {
	size := func(gap int) int {
		total := -gap
		for _, h := range hints {
			total += len([]rune(h.key)) + 1 + len(h.label) + gap
		}
		return total
	}
	gap := 3
	for size(gap) > s.right-s.left {
		if gap == 3 {
			gap = 2
			continue
		}
		i := slices.IndexFunc(hints, func(h hint) bool { return h.optional })
		if i < 0 {
			break
		}
		hints = slices.Delete(hints, i, i+1)
	}
	x := s.left
	for _, h := range hints {
		start := x
		x = s.strong(x, y, h.key)
		x = s.muted(x+1, y, h.label)
		if h.press != "" {
			s.click(start, y, x-start, func() { s.model.key(h.press, "") })
		}
		x += gap
	}
}

func clock(d time.Duration) string {
	if d >= time.Hour {
		return fmt.Sprintf("%dh%02d", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%02d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

func (m *model) age(s session) string {
	switch s.phase {
	case waiting:
		return "wait"
	case stopping:
		return "stop…"
	case ended:
		return clock(s.until.Sub(s.from))
	}
	return clock(max(0, m.now().Sub(s.from)))
}

func (m *model) color(name string) string {
	return ui.DeviceColor(slices.Index(m.config.Names(), name))
}

func (m *model) View() tea.View {
	v := tea.NewView(m.draw())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "yada"
	return v
}

func (m *model) draw() string {
	if m.width < minWidth || m.height < minHeight {
		m.frame = nil
		return ui.Dim(fmt.Sprintf("Make the terminal at least %dx%d", minWidth, minHeight))
	}
	width := min(m.width, maxWidth)
	s := &screen{canvas: newCanvas(width, m.height, (m.width-width)/2), palette: darkPalette, model: m, left: 2, right: width - 2}
	if !m.dark {
		s.palette = lightPalette
	}
	m.frame = s.canvas
	switch m.page {
	case logs:
		m.drawLog(s)
	case settings:
		m.drawSettings(s)
	default:
		m.drawHome(s)
	}
	return s.String()
}

func (m *model) drawHome(s *screen) {
	connected := 0
	for _, d := range m.config.Devices {
		if _, ok := m.status(d); ok {
			connected++
		}
	}
	s.top("", fmt.Sprintf("%d of %d connected", connected, len(m.config.Devices)))
	if len(m.config.Devices) == 0 {
		s.strong(s.left, 4, "No devices yet")
		s.soft(s.left, 5, "Turn on USB debugging on a device, plug it in, then add it in settings")
		bottom := m.panel(s, 6, 9)
		s.keys(bottom, hint{"s", "settings", "s", false}, hint{"q", "quit", "q", false})
		return
	}

	options := m.options()
	form := 5
	for _, a := range actions {
		form = max(form, len(optionsFor(m.config, cell{m.current().device, a})))
	}
	shown := min(len(m.config.Devices), max(1, s.height-4-12))
	form = min(form, s.height-4-shown-7)
	first := min(max(0, m.device-shown/2), len(m.config.Devices)-shown)
	all := m.sessions.snapshot()
	m.drawGrid(s, all, first, shown)

	y := 4 + shown
	s.rule(y)
	if m.asking != nil {
		bottom := m.panel(s, y+1, y+form+4)
		m.answerKeys(s, bottom)
		return
	}

	at := m.current()
	x := s.strong(s.left, y+1, at.action)
	x = s.muted(x+1, y+1, "on "+fit(strings.Join(m.targets(), ", "), s.right-x-4))
	live, isRunning := active(all, at)
	if isRunning && len(m.marked) == 0 {
		s.muted(x+2, y+1, m.age(live))
	}
	if len(options) == 0 {
		for i, text := range about[at.action] {
			s.soft(4, y+2+i, text)
		}
	}
	m.drawForm(s, options, y+2, form, isRunning && len(m.marked) == 0)
	m.drawCommand(s, y+form+3, options, live, isRunning && len(m.marked) == 0)
	s.rule(y + form + 4)
	if m.editing {
		s.keys(y+form+5, hint{"↑ ↓", "option", "", false}, hint{"← →", "change", "", false},
			hint{"Enter", "start", "enter", false}, hint{"Esc", "back", "esc", false})
		return
	}
	enter := "start"
	if isRunning && len(m.marked) == 0 {
		enter = "stop"
	}
	hints := []hint{{"Enter", enter, "enter", false}}
	if len(options) > 0 && !isRunning {
		hints = append(hints, hint{"Tab", "options", "tab", false})
	}
	if len(m.config.Devices) > 1 {
		hints = append(hints, hint{"Space", "mark", "space", true})
	}
	if len(m.offline()) > 0 {
		hints = append(hints, hint{"r", "reconnect", "r", false})
	}
	s.keys(y+form+5, append(hints, hint{"l", "log", "l", false}, hint{"s", "settings", "s", false}, hint{"q", "quit", "q", false})...)
}

func (m *model) drawGrid(s *screen, all []session, first, shown int) {
	step := (s.width - gridLeft) / len(actions)
	for i, action := range actions {
		look := style{fg: s.palette.muted}
		if i == m.action {
			look = style{fg: s.palette.text, bold: true}
		}
		s.put(gridLeft+i*step+2, 3, action, look)
	}
	for row := range shown {
		index := first + row
		d, y := m.config.Devices[index], 4+row
		status, connected := m.status(d)
		color, mark := m.color(d.Name), "●"
		look := style{fg: s.palette.soft}
		switch {
		case !connected:
			mark, look = "○", style{fg: s.palette.muted}
		case slices.Contains(m.marked, d.Name):
			mark = "✓"
		}
		if index == m.device {
			look = style{fg: s.palette.text, bold: true}
		}
		dot := style{fg: color}
		if !connected {
			dot.fg = s.faint
		}
		s.put(s.left, y, mark, dot)
		s.put(4, y, fit(d.Name, nameSize), look)
		s.muted(12, y, status)
		s.click(0, y, gridLeft-1, func() {
			m.device, m.editing = index, false
			if m.asking == nil {
				m.mark()
			}
		})
		for i, action := range actions {
			x := gridLeft + i*step
			live, ok := active(all, cell{d.Name, action})
			selected := index == m.device && i == m.action
			if selected {
				look, text := style{fg: s.onDevice, bg: color, bold: true}, "   start"
				if !connected {
					text = ""
				}
				if ok {
					text = " ● " + m.age(live)
				}
				if m.editing || m.asking != nil || !connected && !ok {
					look = style{fg: s.palette.text, bg: s.raised, bold: true}
				}
				s.put(x-1, y, text+strings.Repeat(" ", max(0, step-len([]rune(text)))), look)
			} else if ok {
				s.put(x, y, "●", style{fg: color})
				s.text(x+2, y, m.age(live))
			} else if connected {
				s.put(x+2, y, "·", style{fg: s.faint})
			}
			s.click(x-1, y, step, func() {
				switch {
				case m.asking != nil:
				case selected && !m.editing:
					m.key("enter", "")
				default:
					m.device, m.action, m.editing, m.note = index, i, false, ""
				}
			})
		}
	}
}

func (m *model) drawForm(s *screen, options []option, y, size int, locked bool) {
	first := 0
	if m.editing {
		first = min(max(0, m.option-size+1), max(0, len(options)-size))
	}
	for i, o := range options[first:min(len(options), first+size)] {
		index, row := first+i, y+i
		on := m.editing && index == m.option
		if on {
			s.canvas.fill(row, s.raised)
			s.strong(s.left, row, "›")
			s.text(4, row, fit(o.label, formLeft-6))
		} else {
			s.soft(4, row, fit(o.label, formLeft-6))
		}
		value := m.chosen[m.current()].of(o)
		x := formLeft
		for n, c := range o.choices {
			start := x
			switch {
			case n == value && on:
				s.put(x-1, row, " "+c.label+" ", style{fg: s.blockText, bg: s.block, bold: true})
				x += len(c.label)
			case n == value && !locked:
				x = s.strong(x, row, c.label)
			case n == value:
				x = s.soft(x, row, c.label)
			default:
				x = s.muted(x, row, c.label)
			}
			if !locked {
				s.click(start-1, row, x-start+2, func() {
					if m.asking == nil {
						m.option, m.editing, m.note = index, true, ""
						m.choose(o, n)
					}
				})
			}
			x += 3
		}
	}
}

func (m *model) drawNote(s *screen, y int) bool {
	if m.note == "" {
		return false
	}
	color := s.palette.soft
	if m.problem {
		color = s.warn
	}
	s.put(s.left, y, fit(m.note, s.right-s.left), style{fg: color})
	return true
}

func (m *model) drawCommand(s *screen, y int, options []option, live session, isRunning bool) {
	if m.drawNote(s, y) {
		return
	}
	at := m.current()
	names, args := m.targets(), arguments(options, m.chosen[at])
	if isRunning {
		names, args = live.devices, live.args
	}
	x := s.muted(s.left, y, "$ yada "+at.action+" ")
	for i, name := range names {
		if i > 0 {
			x = s.muted(x, y, ",")
		}
		x = s.put(x, y, name, style{fg: m.color(name)})
	}
	s.text(x+1, y, fit(strings.Join(args, " "), s.right-x-1))
}

func (m *model) panel(s *screen, y, bottom int) int {
	if q := m.asking; q != nil {
		s.strong(s.left, y, fit(q.title, s.right-s.left))
		s.soft(s.left, y+1, fit(q.text, s.right-s.left))
		if q.input != nil {
			s.muted(s.left, y+2, "›")
			x := s.strong(4, y+2, fitEnd(*q.input, s.right-6))
			s.put(x, y+2, " ", style{bg: s.block})
		}
	} else {
		m.drawNote(s, bottom-1)
	}
	s.rule(bottom)
	return bottom + 1
}

func (m *model) answerKeys(s *screen, y int) {
	if m.asking.input != nil {
		s.keys(y, hint{"Enter", m.asking.yes, "enter", false}, hint{"Esc", m.asking.no, "esc", false})
		return
	}
	s.keys(y, hint{"y", m.asking.yes, "y", false}, hint{"n", m.asking.no, "n", false})
}

func (m *model) drawLog(s *screen) {
	all := m.listed()
	count := 0
	for _, l := range all {
		if l.phase != ended {
			count++
		}
	}
	s.top("Log", fmt.Sprintf("%d running", count))
	last := s.height - 2
	if len(all) == 0 {
		s.soft(s.left, 3, "Nothing has run yet")
	}
	shown := min(len(all), 6)
	first := min(max(0, m.session-shown/2), len(all)-shown)
	for i, l := range all[first : first+shown] {
		y, index := 3+i, first+i
		if index == m.session {
			s.canvas.fill(y, s.raised)
			s.strong(s.left, y, "›")
		}
		mark, color := "●", m.color(l.devices[0])
		if l.phase == ended {
			mark, color = "○", s.palette.muted
		}
		s.put(4, y, mark, style{fg: color})
		s.text(6, y, l.action)
		s.soft(15, y, fit(strings.Join(l.devices, ", "), 30))
		state := m.age(l)
		if l.phase == ended {
			state = "stopped after " + state
			if l.failed {
				state = "failed after " + m.age(l)
			}
		}
		s.muted(47, y, state)
		s.click(0, y, s.width, func() { m.session, m.scroll = index, 0 })
	}
	y := 3 + max(1, shown)
	if len(all) > 0 {
		s.rule(y)
	}
	if len(all) > 0 && m.asking == nil {
		lines := all[min(m.session, len(all)-1)].lines
		room := last - y - 2
		m.scroll = min(m.scroll, max(0, len(lines)-room))
		from := max(0, len(lines)-room-m.scroll)
		for i, l := range lines[from:min(len(lines), from+room)] {
			s.put(s.left, y+1+i, l.at.Format("15:04:05"), style{fg: s.faint})
			color := s.palette.muted
			if strings.HasPrefix(l.text, "ERROR") || strings.HasPrefix(l.text, "yada: ") {
				color = s.warn
			}
			s.put(12, y+1+i, fit(l.text, s.right-12), style{fg: color})
		}
	}
	bottom := m.panel(s, y+1, last-1)
	if m.asking != nil {
		m.answerKeys(s, bottom)
		return
	}
	s.keys(bottom, hint{"↑ ↓", "session", "", false}, hint{"x", "stop", "x", false}, hint{"PgUp PgDn", "scroll", "", false}, hint{"Esc", "back", "esc", false})
}

func (m *model) drawSettings(s *screen) {
	file := m.config.Path
	if rest, ok := strings.CutPrefix(file, os.Getenv("HOME")+"/"); ok {
		file = "~/" + rest
	}
	s.top("Settings", file)
	const value, detail = 23, 47
	type entry struct {
		index int
		draw  func(y int)
	}
	var entries []entry
	add := func(index int, draw func(y int)) { entries = append(entries, entry{index, draw}) }
	gap := func() { add(-1, func(int) {}) }
	section, previous := "", ""
	names := map[string]string{"network": "Networks", "trust": "Networks", "device": "Devices", "add": "Devices"}
	for i, row := range m.settingRows() {
		section = names[row.kind]
		title := ""
		if section != previous {
			title, previous = section, section
			gap()
		}
		add(i, func(y int) {
			s.soft(4, y, title)
			switch row.kind {
			case "encrypt":
				s.soft(4, y, "Encrypt Wi-Fi")
				x := value
				for n, label := range []string{"off", "on"} {
					if (n == 1) == m.config.Encrypt {
						s.put(x-1, y, " "+label+" ", style{fg: s.blockText, bg: s.block, bold: true})
					} else {
						s.muted(x, y, label)
					}
					x += len(label) + 3
				}
				s.muted(detail, y, "experimental")
			case "network":
				s.text(value, y, fit(networkLabel(row.value), detail-value-2))
				if row.value == m.network {
					s.muted(detail, y, "connected now")
				}
			case "trust":
				s.muted(value, y, "+ trust "+fit(networkLabel(row.value), s.right-value-8))
			case "device":
				d, _ := m.config.Device(row.value)
				s.put(value, y, "●", style{fg: m.color(d.Name)})
				s.text(value+2, y, fit(d.Name, detail-value-4))
				s.muted(detail, y, fit(d.Model, 14))
				if m.busy[d.Name] > 0 {
					s.muted(detail+15, y, "working…")
				} else if adb.Address(d.Name) == "" {
					s.muted(detail+15, y, "USB only")
				}
			case "add":
				s.muted(value, y, "+ add a device over USB")
			}
		})
	}
	title := "Default args"
	for i, r := range m.config.Rules() {
		if i == 0 {
			gap()
		}
		label := title
		title = ""
		add(-1, func(y int) {
			s.soft(4, y, label)
			who := r.Commands
			if r.Devices != "*" {
				who = r.Devices + ": " + who
			}
			if r.Flag != "default" {
				who = r.Flag + " " + who
			}
			s.text(value, y, fit(who, detail-value-2))
			s.muted(detail, y, fit(r.Args, s.right-detail))
		})
	}

	room := s.height - 3 - 4
	at := slices.IndexFunc(entries, func(e entry) bool { return e.index == m.setting })
	first := 0
	if m.setting > 0 && len(entries) > room {
		first = min(max(0, at-room/2), len(entries)-room)
	}
	if m.setting == len(m.settingRows())-1 {
		first = max(0, len(entries)-room)
	}
	shown := entries[first:min(len(entries), first+room)]
	bottom := 3 + len(shown) + 1
	if m.asking != nil {
		shown = shown[:min(len(shown), s.height-3-6)]
		bottom = 3 + len(shown) + 4
	}
	for i, e := range shown {
		y := 3 + i
		if e.index >= 0 && e.index == m.setting {
			s.canvas.fill(y, s.raised)
			s.strong(s.left, y, "›")
		}
		e.draw(y)
		if e.index >= 0 {
			s.click(0, y, s.width, func() {
				switch {
				case m.asking != nil:
				case m.setting == e.index:
					m.key("enter", "")
				default:
					m.setting = e.index
				}
			})
		}
	}
	if m.asking != nil {
		s.rule(bottom - 4)
		m.answerKeys(s, m.panel(s, bottom-3, bottom))
		return
	}
	y := m.panel(s, bottom, bottom+1)
	hints := []hint{{"↑ ↓", "move", "", true}}
	switch m.settingRows()[m.setting].kind {
	case "encrypt":
		hints = append(hints, hint{"← →", "change", "enter", false})
	case "network":
		hints = append(hints, hint{"d", "remove", "d", false})
	case "trust":
		hints = append(hints, hint{"Enter", "trust", "enter", false})
	case "device":
		hints = append(hints, hint{"Enter", "set up over USB", "enter", false})
	case "add":
		hints = append(hints, hint{"Enter", "add", "enter", false})
	}
	s.keys(y, append(hints, hint{"e", "edit file", "e", false}, hint{"Esc", "back", "esc", false})...)
}

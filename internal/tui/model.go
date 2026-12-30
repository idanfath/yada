package tui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"yada/internal/adb"
	"yada/internal/config"
)

type page int

const (
	home page = iota
	logs
	settings
)

type question struct {
	title, text string
	yes, no     string
	input       *string
	accept      func(input string) tea.Cmd
}

type model struct {
	config   *config.Config
	modified time.Time
	sessions *sessions
	entries  []adb.Entry
	checked  bool
	checking bool
	busy     map[string]int
	dark     bool
	now      func() time.Time

	width, height int
	page          page
	device        int
	action        int
	editing       bool
	option        int
	chosen        map[cell]selection
	marked        []string

	session int
	scroll  int
	setting int
	network string

	asking  *question
	waiting []*question
	note    string
	problem bool
	closing bool
	queued  []tea.Cmd
	frame   *canvas
}

func newModel(c *config.Config, s *sessions) *model {
	return &model{config: c, modified: modified(c.Path), sessions: s, dark: true, now: time.Now,
		busy: map[string]int{}, chosen: map[cell]selection{}, width: 80, height: 24}
}

func Run(ctx context.Context, c *config.Config) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	var program *tea.Program
	s := newSessions(func(args []string) *exec.Cmd { return exec.Command(self, args...) },
		func() { program.Send(sessionMsg{}) })
	program = tea.NewProgram(newModel(c, s), tea.WithContext(ctx))
	_, err = program.Run()
	s.close()
	if ctx.Err() != nil || errors.Is(err, tea.ErrInterrupted) {
		return nil
	}
	return err
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, tick(), readEntries)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.queued = nil
	path := m.config.Path
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
	case tea.KeyPressMsg:
		m.key(msg.String(), msg.Key().Text)
	case tea.PasteMsg:
		if m.asking != nil && m.asking.input != nil {
			*m.asking.input += clean(msg.Content)
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft && m.frame != nil {
			if press := m.frame.pressed(msg.X, msg.Y); press != nil {
				press()
			}
		}
	case tea.MouseWheelMsg:
		if m.asking == nil {
			switch {
			case msg.Button == tea.MouseWheelUp && m.page == logs:
				m.key("pgup", "")
			case msg.Button == tea.MouseWheelDown && m.page == logs:
				m.key("pgdown", "")
			case msg.Button == tea.MouseWheelUp:
				m.key("up", "")
			case msg.Button == tea.MouseWheelDown:
				m.key("down", "")
			}
		}
	case tickMsg:
		m.queue(tick())
		if at := modified(m.config.Path); !at.Equal(m.modified) {
			m.modified = at
			m.queue(func() tea.Msg { return readConfig(path) })
		}
		if !m.checking {
			m.checking = true
			m.queue(readEntries)
		}
	case entriesMsg:
		m.checking = false
		m.entries = msg.entries
		if msg.err != nil {
			m.fail(msg.err)
		}
		if !m.checked {
			m.checked = true
			m.queue(connect(m.config.Path, m.offline(), true))
		}
	case configMsg:
		if msg.err != nil {
			m.fail(msg.err)
			break
		}
		m.config, m.modified = msg.config, msg.modified
		m.marked = slices.DeleteFunc(m.marked, func(name string) bool { return !slices.Contains(m.config.Names(), name) })
	case busyMsg:
		for _, name := range msg.names {
			m.busy[name]++
		}
		if msg.note != "" {
			m.say(msg.note)
		}
	case doneMsg:
		for _, name := range msg.names {
			m.busy[name]--
		}
		if msg.err != nil {
			m.fail(msg.err)
		} else if msg.note != "" {
			m.say(msg.note)
		}
		m.queue(readEntries)
		m.queue(func() tea.Msg { return readConfig(path) })
	case untrustedMsg:
		m.askTrust(msg.network, msg.then)
	case networkMsg:
		m.network = msg.name
	case unknownMsg:
		name := ""
		m.ask(&question{title: "New device " + msg.model, text: "Name it, for example tab or pixel", yes: "add", no: "cancel", input: &name,
			accept: func(name string) tea.Cmd { return addDevice(path, name, msg.model) }})
	case sessionMsg:
		m.settle()
	}
	m.clamp()
	return m, tea.Batch(m.queued...)
}

func (m *model) queue(cmd tea.Cmd) {
	if cmd != nil {
		m.queued = append(m.queued, cmd)
	}
}

func (m *model) say(text string) { m.note, m.problem = text, false }
func (m *model) fail(err error) {
	m.note, m.problem = strings.ReplaceAll(err.Error(), "\n", ". "), true
}
func (m *model) ask(q *question) { m.waiting = append(m.waiting, q); m.nextQuestion() }
func (m *model) nextQuestion() {
	if m.asking == nil && len(m.waiting) > 0 {
		m.asking, m.waiting = m.waiting[0], m.waiting[1:]
		m.editing = false
	}
}

func (m *model) askTrust(network string, then tea.Cmd) {
	title := "The network " + networkLabel(network) + " is not trusted yet"
	same := func(q *question) bool { return q != nil && q.title == title }
	if same(m.asking) || slices.ContainsFunc(m.waiting, same) {
		return
	}
	m.ask(&question{title: title, text: "Reach your devices over it?", yes: "trust it", no: "not now",
		accept: func(string) tea.Cmd { return trust(m.config.Path, network, then) }})
}

func (m *model) settle() {
	active := false
	for _, s := range m.sessions.snapshot() {
		active = active || s.phase != ended
		if s.phase == ended && s.failed {
			m.report(s)
		}
	}
	if m.closing && !active {
		m.queue(tea.Quit)
	}
}

func (m *model) report(s session) {
	m.sessions.lock.Lock()
	defer m.sessions.lock.Unlock()
	for _, real := range m.sessions.list {
		if real.id == s.id && !real.reported {
			real.reported = true
			m.fail(errors.New(s.title() + " stopped: " + s.reason()))
		}
	}
}

func (m *model) clamp() {
	m.device = min(max(0, m.device), max(0, len(m.config.Devices)-1))
	m.setting = min(max(0, m.setting), len(m.settingRows())-1)
	m.session = min(max(0, m.session), max(0, len(m.sessions.snapshot())-1))
	options := m.options()
	m.option = min(max(0, m.option), max(0, len(options)-1))
	if len(options) == 0 {
		m.editing = false
	}
}

func (m *model) status(d config.Device) (text string, connected bool) {
	if m.busy[d.Name] > 0 {
		text = "connect…"
	}
	if _, ok := adb.Find(m.entries, d, adb.USB); ok {
		return "USB", true
	}
	if serials := adb.FindAll(m.entries, d, adb.WiFi); len(serials) > 0 {
		if slices.ContainsFunc(serials, adb.Encrypted) {
			return "encrypted", true
		}
		return "Wi-Fi", true
	}
	if text == "" {
		text = "offline"
	}
	return text, false
}

func (m *model) offline() []string {
	var names []string
	for _, d := range m.config.Devices {
		if _, ok := m.status(d); !ok && adb.Address(d.Name) != "" && m.busy[d.Name] == 0 {
			names = append(names, d.Name)
		}
	}
	return names
}

func (m *model) current() cell {
	if len(m.config.Devices) == 0 {
		return cell{}
	}
	return cell{m.config.Devices[m.device].Name, actions[m.action]}
}

func (m *model) options() []option {
	if at := m.current(); at.device != "" {
		return optionsFor(m.config, at)
	}
	return nil
}

func active(all []session, at cell) (session, bool) {
	for _, s := range all {
		if s.phase != ended && s.action == at.action && s.on(at.device) {
			return s, true
		}
	}
	return session{}, false
}

func (m *model) targets() []string {
	if len(m.marked) > 0 {
		return m.marked
	}
	return []string{m.current().device}
}

func (m *model) key(key, text string) {
	if m.closing {
		return
	}
	if key == "ctrl+c" {
		m.quit()
		return
	}
	if m.asking != nil {
		m.answer(key, text)
		return
	}
	m.note = ""
	switch m.page {
	case home:
		if m.editing {
			m.editKey(key)
		} else {
			m.homeKey(key)
		}
	case logs:
		m.logKey(key)
	case settings:
		m.settingKey(key)
	}
}

func (m *model) quit() {
	var titles []string
	for _, s := range m.sessions.snapshot() {
		if s.phase != ended {
			titles = append(titles, s.title())
		}
	}
	if len(titles) == 0 {
		m.queue(tea.Quit)
		return
	}
	if m.asking != nil && m.asking.yes == "stop and quit" {
		m.leave()
		return
	}
	if m.asking != nil {
		m.waiting = slices.Insert(m.waiting, 0, m.asking)
	}
	m.editing = false
	m.asking = &question{title: "Quit yada", text: "This stops " + strings.Join(titles, " and "), yes: "stop and quit", no: "stay",
		accept: func(string) tea.Cmd { m.leave(); return nil }}
}

func (m *model) leave() {
	m.closing, m.asking = true, nil
	m.say("Stopping")
	m.sessions.stopAll()
	m.settle()
}

func (m *model) answer(key, text string) {
	q := m.asking
	accept := key == "y" || key == "Y"
	refuse := key == "n" || key == "N" || key == "esc"
	if q.input != nil {
		accept, refuse = key == "enter" && *q.input != "", key == "esc"
	}
	switch {
	case accept:
		m.asking = nil
		value := ""
		if q.input != nil {
			value = strings.TrimSpace(*q.input)
		}
		m.queue(q.accept(value))
		m.nextQuestion()
	case refuse:
		m.asking = nil
		m.nextQuestion()
	case q.input != nil && key == "backspace":
		runes := []rune(*q.input)
		*q.input = string(runes[:max(0, len(runes)-1)])
	case q.input != nil:
		*q.input += text
	}
}

func (m *model) homeKey(key string) {
	switch key {
	case "up":
		m.device--
	case "down":
		m.device++
	case "left":
		m.action = (m.action + len(actions) - 1) % len(actions)
	case "right":
		m.action = (m.action + 1) % len(actions)
	case "enter":
		m.toggle()
	case "x":
		if s, ok := active(m.sessions.snapshot(), m.current()); ok {
			m.sessions.stop(s.id)
		}
	case "tab":
		if _, running := active(m.sessions.snapshot(), m.current()); running {
			m.say("Stop it first to change its options")
		} else if len(m.options()) > 0 {
			m.editing = true
		}
	case "space":
		m.mark()
	case "esc":
		m.marked = nil
	case "r":
		if names := m.offline(); len(names) > 0 {
			m.queue(connect(m.config.Path, names, false))
		} else {
			m.say("Nothing to reconnect. New devices go in settings")
		}
	case "l":
		m.page, m.scroll = logs, 0
	case "s":
		m.page = settings
		m.queue(readNetwork(m.config.Path))
	case "q":
		m.quit()
	}
}

func (m *model) mark() {
	name := m.current().device
	if i := slices.Index(m.marked, name); i >= 0 {
		m.marked = slices.Delete(slices.Clone(m.marked), i, i+1)
	} else if name != "" {
		m.marked = append(slices.Clone(m.marked), name)
	}
}

func (m *model) toggle() {
	at := m.current()
	if at.device == "" {
		return
	}
	if s, ok := active(m.sessions.snapshot(), at); ok && len(m.marked) == 0 {
		m.sessions.stop(s.id)
		return
	}
	names := m.targets()
	for _, name := range names {
		device, err := m.config.Device(name)
		if err != nil {
			m.fail(err)
			return
		}
		if _, ok := m.status(device); !ok {
			m.fail(errors.New(name + " is not connected, press r to reconnect"))
			return
		}
	}
	var err error
	if at.action == "control" {
		err = m.sessions.start(at.action, names, nil)
	} else {
		for _, name := range names {
			target := cell{name, at.action}
			err = errors.Join(err, m.sessions.start(at.action, []string{name}, arguments(optionsFor(m.config, target), m.chosen[at])))
		}
	}
	if err != nil {
		m.fail(err)
	}
	m.marked, m.editing = nil, false
}

func (m *model) editKey(key string) {
	switch key {
	case "up":
		if m.option--; m.option < 0 {
			m.option, m.editing = 0, false
		}
	case "down":
		m.option++
	case "left":
		m.change(m.option, -1)
	case "right", "space":
		m.change(m.option, 1)
	case "enter":
		m.toggle()
	case "esc", "tab":
		m.editing = false
	case "q":
		m.quit()
	}
}

func (m *model) change(index, by int) {
	o := m.options()[index]
	at := m.current()
	m.choose(o, (m.chosen[at].of(o)+by+len(o.choices))%len(o.choices))
}

func (m *model) choose(o option, value int) {
	at := m.current()
	if m.chosen[at] == nil {
		m.chosen[at] = selection{}
	}
	m.chosen[at][o.label] = value
}

func (m *model) logKey(key string) {
	switch key {
	case "up":
		m.session--
		m.scroll = 0
	case "down":
		m.session++
		m.scroll = 0
	case "pgup":
		m.scroll += 5
	case "pgdown":
		m.scroll = max(0, m.scroll-5)
	case "x":
		if all := m.listed(); m.session < len(all) {
			m.sessions.stop(all[m.session].id)
		}
	case "esc", "l", "q":
		m.page = home
	case "s":
		m.page = settings
		m.queue(readNetwork(m.config.Path))
	}
}

func (m *model) listed() []session {
	all := m.sessions.snapshot()
	slices.SortStableFunc(all, func(a, b session) int {
		if (a.phase == ended) != (b.phase == ended) {
			if a.phase == ended {
				return 1
			}
			return -1
		}
		return b.id - a.id
	})
	return all
}

type settingRow struct {
	kind  string
	value string
}

func (m *model) settingRows() []settingRow {
	rows := []settingRow{{"encrypt", ""}}
	for _, name := range m.config.Networks {
		rows = append(rows, settingRow{"network", name})
	}
	if m.network != "" && !m.config.Trusts(m.network) {
		rows = append(rows, settingRow{"trust", m.network})
	}
	for _, d := range m.config.Devices {
		rows = append(rows, settingRow{"device", d.Name})
	}
	return append(rows, settingRow{"add", ""})
}

func (m *model) settingKey(key string) {
	row := m.settingRows()[m.setting]
	switch key {
	case "up":
		m.setting--
	case "down":
		m.setting++
	case "left", "right":
		if row.kind == "encrypt" {
			m.toggleEncrypt()
		}
	case "enter", "space":
		m.applySetting(row)
	case "a":
		m.queue(findNew(m.config.Path))
	case "d", "delete":
		if row.kind == "network" {
			m.ask(&question{title: "Stop trusting " + networkLabel(row.value), text: "Devices on it are disconnected from Wi-Fi", yes: "stop trusting", no: "keep",
				accept: func(string) tea.Cmd { return distrust(m.config.Path, row.value) }})
		}
	case "e":
		m.edit()
	case "l":
		m.page, m.scroll = logs, 0
	case "esc", "s", "q":
		m.page = home
	}
}

func (m *model) applySetting(row settingRow) {
	switch row.kind {
	case "encrypt":
		m.toggleEncrypt()
	case "trust":
		m.askTrust(row.value, connect(m.config.Path, m.offline(), true))
	case "device":
		m.queue(setUp(m.config.Path, row.value))
	case "add":
		m.queue(findNew(m.config.Path))
	}
}

func (m *model) toggleEncrypt() {
	var reachable []string
	for _, d := range m.config.Devices {
		if _, ok := m.status(d); ok && adb.Address(d.Name) != "" {
			reachable = append(reachable, d.Name)
		}
	}
	m.config.Encrypt = !m.config.Encrypt
	m.queue(setEncrypt(m.config.Path, m.config.Encrypt, reachable))
}

func (m *model) edit() {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "nano"
	}
	m.queue(tea.ExecProcess(exec.Command("sh", "-c", editor+` "$1"`, "sh", m.config.Path), func(err error) tea.Msg { return doneMsg{err: err} }))
}

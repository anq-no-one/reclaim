package main

import (
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var (
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("2"))
	dimStyle      = lipgloss.NewStyle().Faint(true)
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
)

type item struct {
	title   string
	detail  string
	checked bool
	rule    Rule
	open    func(*model) tea.Cmd
}

type kind int

const (
	menuScreen kind = iota
	listScreen
	checkScreen
	rulesScreen
	pageScreen
	busyScreen
)

type screen struct {
	kind    kind
	title   string
	items   []item
	cursor  int
	lines   []string
	scroll  int
	confirm func(*model) tea.Cmd
}

type model struct {
	home          string
	width, height int
	frame         int
	status        string
	picked        int
	screen        screen
}

type showMsg screen

type tickMsg struct{}

func tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func page(title, text string) screen {
	return screen{kind: pageScreen, title: title, lines: strings.Split(strings.TrimRight(text, "\n"), "\n")}
}

func failure(err error) showMsg {
	return showMsg(page("Error", errorStyle.Render(printable(err.Error()))))
}

func (m *model) work(title string, job func() tea.Msg) tea.Cmd {
	m.screen = screen{kind: busyScreen, title: title}
	return tea.Batch(job, tick())
}

func (m *model) report(title string, job func(io.Writer) error) tea.Cmd {
	return m.work(title, func() tea.Msg {
		var b strings.Builder
		if err := job(&b); err != nil {
			fmt.Fprintln(&b, errorStyle.Render(printable(err.Error())))
		}
		return showMsg(page(title, b.String()))
	})
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (m *model) menu() {
	home := m.home
	rules, err := loadRules(home)
	daily, updates := scheduled(home)
	m.status = fmt.Sprintf("%s free · %d rules · daily cleanup %s", human(freeBytes(home)), len(rules), onOff(daily))
	items := []item{
		{title: "Scan disk", detail: "See what takes space. No agent, no tokens.", open: func(m *model) tea.Cmd {
			return m.report("Scan", func(w io.Writer) error { printScan(w, home); return nil })
		}},
		{title: "Get cleanup rules", detail: "Your agent CLI looks at folder sizes and proposes rules. You pick.", open: (*model).chooseAgent},
		{title: "My rules", detail: "Preview or remove approved rules.", open: (*model).showRules},
		{title: "Clean now", detail: "Preview first, then delete.", open: (*model).preview},
		{title: "Daily cleanup: " + onOff(daily), detail: "Run the rules every day at 12:00.", open: func(m *model) tea.Cmd {
			if daily {
				return m.toggle(scheduleOff(home))
			}
			return m.toggle(scheduleOn(home, true))
		}},
	}
	if daily {
		items = append(items, item{title: "Automatic updates: " + onOff(updates), detail: "Install new releases after the daily run.", open: func(m *model) tea.Cmd {
			return m.toggle(scheduleOn(home, !updates))
		}})
	}
	items = append(items,
		item{title: "History", detail: "What was freed and how fast it grows back.", open: func(m *model) tea.Cmd {
			return m.report("History", func(w io.Writer) error { return printHistory(w, home) })
		}},
		item{title: "Check for updates", detail: "reclaim " + version, open: func(m *model) tea.Cmd {
			return m.report("Update", update)
		}},
		item{title: "Quit", open: func(*model) tea.Cmd { return tea.Quit }},
	)
	m.screen = screen{kind: menuScreen, items: items, cursor: min(m.picked, len(items)-1)}
	if err != nil {
		m.screen = screen(failure(err))
	}
}

func (m *model) toggle(err error) tea.Cmd {
	m.menu()
	if err != nil {
		m.screen = screen(failure(err))
	}
	return nil
}

func (m *model) chooseAgent() tea.Cmd {
	var items []item
	for _, a := range agents {
		if _, err := exec.LookPath(a.bin); err != nil {
			continue
		}
		detail := "Cannot read your files during this call. Receives folder paths and sizes."
		if !a.verified {
			detail = "Not verified that it cannot read your files during this call."
		}
		items = append(items, item{title: a.name, detail: detail, open: func(m *model) tea.Cmd { return m.ask(a) }})
	}
	if len(items) == 0 {
		m.screen = page("Get cleanup rules", "No agent CLI found. Install claude, cursor-agent, codex or copilot.")
		return nil
	}
	m.screen = screen{kind: listScreen, title: "Which agent?", items: items}
	return nil
}

func (m *model) ask(a agent) tea.Cmd {
	home := m.home
	return m.work("Scanning, then asking "+a.name, func() tea.Msg {
		proposal, err := propose(home, a)
		if err != nil {
			return failure(err)
		}
		var manual strings.Builder
		for _, entry := range proposal.Manual {
			fmt.Fprintf(&manual, "%s\n  %s\n", printable(entry.Path), printable(entry.Reason))
		}
		var items []item
		for _, r := range proposal.Rules {
			preview, err := describe(home, r)
			if err != nil {
				continue
			}
			items = append(items, item{title: ruleTitle(r), detail: printable(r.Reason) + "\n" + preview, rule: r})
		}
		next := page("Check by hand (never automated)", manual.String())
		if len(items) == 0 {
			return showMsg(next)
		}
		return showMsg(screen{kind: checkScreen, title: "Choose rules for daily cleanup", items: items, confirm: func(m *model) tea.Cmd {
			for _, it := range m.screen.items {
				if it.checked {
					if err := saveRule(home, it.rule); err != nil {
						m.screen = screen(failure(err))
						return nil
					}
				}
			}
			m.screen = next
			return nil
		}})
	})
}

func ruleTitle(r Rule) string {
	title := printable(strings.Join(strings.Fields(r.key()), " "))
	if r.MinAgeDays > 0 {
		title += fmt.Sprintf("  (idle %dd)", r.MinAgeDays)
	}
	return title
}

func (m *model) showRules() tea.Cmd {
	rules, err := loadRules(m.home)
	if err != nil {
		m.screen = screen(failure(err))
		return nil
	}
	if len(rules) == 0 {
		m.screen = page("My rules", "No rules yet. Choose \"Get cleanup rules\".")
		return nil
	}
	var items []item
	for _, r := range rules {
		items = append(items, item{title: ruleTitle(r), detail: printable(r.Reason), rule: r})
	}
	m.screen = screen{kind: rulesScreen, title: "My rules", items: items}
	return nil
}

func (m *model) preview() tea.Cmd {
	home := m.home
	rules, _ := loadRules(home)
	return m.work("Checking what would be deleted", func() tea.Msg {
		var b strings.Builder
		if err := runRules(&b, home, true); err != nil {
			return failure(err)
		}
		next := page("Would delete", b.String())
		if len(rules) > 0 {
			next.confirm = func(m *model) tea.Cmd {
				return m.report("Cleaning", func(w io.Writer) error { return runRules(w, home, false) })
			}
		}
		return showMsg(next)
	})
}

func (m *model) Init() tea.Cmd { return nil }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case showMsg:
		m.screen = screen(msg)
	case tickMsg:
		if m.screen.kind == busyScreen {
			m.frame++
			return m, tick()
		}
	case tea.KeyPressMsg:
		return m, m.key(msg.String())
	}
	return m, nil
}

func (m *model) key(key string) tea.Cmd {
	s := &m.screen
	if key == "ctrl+c" {
		return tea.Quit
	}
	if s.kind == busyScreen {
		return nil
	}
	switch key {
	case "q":
		if s.kind == menuScreen {
			return tea.Quit
		}
		m.menu()
	case "esc":
		m.menu()
	case "up", "k":
		if s.kind == pageScreen {
			s.scroll = max(s.scroll-1, 0)
		} else {
			s.cursor = max(s.cursor-1, 0)
		}
	case "down", "j":
		if s.kind == pageScreen {
			s.scroll = min(s.scroll+1, max(len(s.lines)-m.rows(), 0))
		} else {
			s.cursor = min(s.cursor+1, len(s.items)-1)
		}
	case "space":
		if s.kind == checkScreen {
			s.items[s.cursor].checked = !s.items[s.cursor].checked
		}
	case "d":
		if s.kind == rulesScreen {
			if err := removeRule(m.home, s.items[s.cursor].rule.key()); err != nil {
				m.screen = screen(failure(err))
				return nil
			}
			return m.showRules()
		}
	case "enter":
		switch {
		case s.confirm != nil:
			return s.confirm(m)
		case s.kind == pageScreen:
			m.menu()
		case s.kind == menuScreen:
			m.picked = s.cursor
			return s.items[s.cursor].open(m)
		case s.kind == listScreen:
			return s.items[s.cursor].open(m)
		case s.kind == rulesScreen:
			home, r := m.home, s.items[s.cursor].rule
			return m.report(ruleTitle(r), func(w io.Writer) error {
				preview, err := describe(home, r)
				fmt.Fprint(w, preview)
				return err
			})
		}
	}
	return nil
}

func (m *model) rows() int {
	return max(m.height-7, 3)
}

var help = map[kind]string{
	menuScreen:  "↑/↓ move · enter select · q quit",
	listScreen:  "↑/↓ move · enter select · esc back",
	checkScreen: "↑/↓ move · space check · enter save checked · esc cancel",
	rulesScreen: "↑/↓ move · enter preview · d remove · esc back",
	pageScreen:  "↑/↓ scroll · enter or esc back",
	busyScreen:  "ctrl+c quit",
}

func (m *model) View() tea.View {
	s := m.screen
	var b strings.Builder
	b.WriteString(titleStyle.Render("reclaim") + "  " + dimStyle.Render(m.status) + "\n\n")
	if s.title != "" {
		b.WriteString(titleStyle.Render(s.title) + "\n")
	}
	hint := help[s.kind]
	switch s.kind {
	case busyScreen:
		frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		b.WriteString(selectedStyle.Render(string(frames[m.frame%len(frames)])) + " This can take a few minutes.\n")
	case pageScreen:
		end := min(s.scroll+m.rows(), len(s.lines))
		b.WriteString(strings.Join(s.lines[s.scroll:end], "\n") + "\n")
		if s.confirm != nil {
			hint = "↑/↓ scroll · enter DELETE these · esc cancel"
		}
	default:
		detail := strings.Split(strings.TrimRight(s.items[s.cursor].detail, "\n"), "\n")
		visible := m.rows()
		if s.kind != menuScreen {
			visible = max(visible/2, 3)
		}
		start := max(s.cursor-visible+1, 0)
		for i := start; i < min(start+visible, len(s.items)); i++ {
			box := ""
			if s.kind == checkScreen {
				box = "[ ] "
				if s.items[i].checked {
					box = "[x] "
				}
			}
			if i == s.cursor {
				b.WriteString(selectedStyle.Render("› "+box+s.items[i].title) + "\n")
			} else {
				b.WriteString("  " + box + s.items[i].title + "\n")
			}
		}
		if room := m.rows() - min(visible, len(s.items)); s.kind != menuScreen && len(detail) > room && room > 0 {
			detail = append(detail[:room-1], "…")
		}
		b.WriteString("\n" + dimStyle.Render(strings.Join(detail, "\n")) + "\n")
	}
	b.WriteString("\n" + dimStyle.Render(hint))
	content := strings.ReplaceAll(b.String(), m.home, "~")
	view := tea.NewView(lipgloss.NewStyle().MaxWidth(max(m.width, 20)).Render(content))
	view.AltScreen = true
	return view
}

func menu(home string) error {
	m := &model{home: home, width: 80, height: 24}
	m.menu()
	_, err := tea.NewProgram(m).Run()
	return err
}

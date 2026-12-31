package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"tailscale.com/util/dnsname"
)

const appName = "Tailnet Lock Bunker"

type workspace struct {
	name    string
	actions []action
}

var modes = []workspace{
	{"Local", local},
	{"Offline", append(offline, history)},
	{"Relay", append(relay, history)},
}

type model struct {
	submenu                            string
	parentCursor, menuCursor           int
	suggestions                        nameHistory
	cfg                                config
	transfer                           string
	exportable                         bool
	tab, cursor, width, height, offset int
	page, notice, body, typed          string
	op                                 action
	input                              textinput.Model
	values                             []string
	peers                              []peer
	cancel                             context.CancelFunc
}

func newModel(c config) *model {
	m := &model{cfg: c, width: 80, height: 24, input: textinput.New(), page: "menu"}
	for i, w := range modes {
		if strings.EqualFold(c.Mode, w.name) {
			m.tab = i
		}
	}
	m.input.CharLimit = 1024
	m.input.Prompt = "› "
	m.input.SetWidth(68)
	return m
}
func (m *model) Init() tea.Cmd { return nil }
func (m *model) mode() string  { return modes[m.tab].name }
func (m *model) items() []action {
	if m.submenu != "" {
		return localMenus[m.submenu]
	}
	return modes[m.tab].actions
}
func (m *model) returnToMenu() {
	m.page = "menu"
	m.cursor, m.offset = m.menuCursor, 0
	m.values, m.peers = nil, nil
	m.body, m.notice, m.typed = "", "", ""
	m.input.Reset()
	m.suggestions = nameHistory{}
	m.transfer = ""
	m.exportable = false
}

func (m *model) begin(op action, values ...string) tea.Cmd {
	m.op = op
	m.values = values
	m.typed, m.notice = "", ""
	if len(values) < len(op.fields) {
		m.page = "input"
		m.input.Reset()
		if op.fields[len(values)] == registrationName {
			name := m.cfg.SignerHostname
			if name == "" {
				name = suggestName()
			}
			m.suggestions = nameHistory{names: []string{name}}
			m.input.SetValue(name)
			m.input.CursorEnd()
		}
		return m.input.Focus()
	}
	if len(op.fields) > 0 && op.fields[0] == source {
		return m.loadTransfer()
	}
	if op.id == "sign" || op.id == "request" {
		if err := checkKeys(values[0], values[1]); err != nil {
			m.page = "output"
			m.body = err.Error()
			return nil
		}
	}
	if op.confirm != "" {
		m.page = "review"
		return nil
	}
	return m.start()
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch t := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = t.Width, t.Height
		m.input.SetWidth(max(8, m.contentWidth()-5))
	case loaded:
		return m, m.reviewTransfer(t)
	case result:
		m.exportable = t.err == nil && (m.op.id == "request" || m.op.id == "offline-sign")
		if m.exportable {
			m.transfer = t.text
		}
		m.page = "output"
		m.cancel = nil
		m.offset = 0
		m.body = clean(t.text)
		if t.err != nil {
			m.notice = "Operation failed"
			m.body = clean(t.err.Error()) + "\n" + m.body
		} else if len(t.peers) > 0 {
			m.page = "peers"
			m.peers = t.peers
			m.cursor = 0
		} else if m.body == "" {
			m.body = "Completed."
		}
	case tea.KeyPressMsg:
		k := t.String()
		if m.page == "running" {
			if k == "ctrl+c" || k == "esc" {
				m.cancel()
				m.notice = "Cancelling • check the operation outcome before retrying"
			}
			return m, nil
		}
		if k == "ctrl+c" || (m.page == "menu" && k == "q") {
			return m, tea.Quit
		}
		if k == "esc" && (m.page == "qr" || m.page == "save") {
			m.page = "output"
			m.notice = ""
			return m, nil
		}
		if k == "esc" {
			if m.page == "menu" {
				if m.submenu != "" {
					m.cursor, m.submenu = m.parentCursor, ""
				}
				return m, nil
			}
			m.returnToMenu()
			return m, nil
		}
		if m.width < 42 || m.height < 14 {
			return m, nil
		}
		switch m.page {
		case "menu", "peers":
			size := len(m.items())
			if m.page == "peers" {
				size = len(m.peers)
			}
			switch k {
			case "up", "k":
				m.cursor = (m.cursor + size - 1) % size
			case "down", "j":
				m.cursor = (m.cursor + 1) % size
			case "tab", "right", "left", "shift+tab":
				if m.page == "menu" {
					step := 1
					if k == "left" || k == "shift+tab" {
						step = -1
					}
					m.tab = (m.tab + step + len(modes)) % len(modes)
					m.submenu, m.cursor = "", 0
				}
			case "enter":
				if m.page == "peers" {
					return m, m.begin(action{"sign", "Sign device", "Verify the selected node and enter its rotation key.", "SIGN", keys}, m.peers[m.cursor].NodeKey)
				}
				item := m.items()[m.cursor]
				if _, ok := localMenus[item.id]; ok {
					m.parentCursor, m.submenu, m.cursor = m.cursor, item.id, 0
					return m, nil
				}
				m.menuCursor = m.cursor
				return m, m.begin(item)
			}
		case "save":
			if k == "enter" {
				if err := saveTransfer(m.input.Value(), m.transfer); err != nil {
					m.notice = err.Error()
				} else {
					m.page = "output"
					m.notice = "Saved transfer."
				}
				return m, nil
			}
		case "input":
			naming := m.op.fields[len(m.values)] == registrationName
			if naming && (k == "down" || k == "up") {
				if k == "down" {
					m.chooseName(1)
				} else {
					m.chooseName(-1)
				}
				return m, nil
			}
			if k == "enter" {
				value := strings.TrimSpace(m.input.Value())
				if value == "" || clean(value) != value || strings.Contains(value, "\n") {
					m.notice = "Enter a single line."
					return m, nil
				}
				if naming && dnsname.ValidLabel(value) != nil {
					m.notice = "Enter a valid DNS label up to 63 characters."
					return m, nil
				}
				return m, m.begin(m.op, append(m.values, value)...)
			}
		case "review":
			if !m.fitsReview() {
				return m, nil
			}
			switch k {
			case "backspace":
				if len(m.typed) > 0 {
					m.typed = m.typed[:len(m.typed)-1]
				}
			case "enter":
				if m.typed == m.op.confirm {
					return m, m.start()
				}
				m.notice = "Type the exact confirmation first."
			default:
				if len(t.Text) == 1 && t.Text[0] >= 'A' && t.Text[0] <= 'Z' && len(m.typed) < len(m.op.confirm) {
					m.typed += t.Text
				}
			}
		case "output":
			if m.exportable {
				if k == "r" {
					m.page = "qr"
					return m, nil
				}
				if k == "s" {
					m.page = "save"
					m.input.Reset()
					m.notice = ""
					return m, m.input.Focus()
				}
			}
			switch k {
			case "down", "j":
				m.offset++
			case "up", "k":
				m.offset--
			case "pgdown":
				m.offset += m.rows()
			case "pgup":
				m.offset -= m.rows()
			case "enter", "q":
				m.returnToMenu()
			}
		}
	}
	if m.page == "input" || m.page == "save" {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

var (
	accent   = lipgloss.NewStyle().Foreground(lipgloss.Color("#61D9C2")).Bold(true)
	muted    = lipgloss.NewStyle().Foreground(lipgloss.Color("#899BB1"))
	warn     = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFBE76")).Bold(true)
	selected = lipgloss.NewStyle().Background(lipgloss.Color("#174653")).Foreground(lipgloss.Color("#DEFFFA")).Bold(true)
)

func (m *model) contentWidth() int { return max(10, min(96, m.width-6)) }
func (m *model) rows() int         { return max(2, m.height-10) }
func (m *model) target() string {
	switch m.mode() {
	case "Offline":
		return "TPM signing key  ·  Docker network disabled"
	case "Relay":
		return m.cfg.RelayHostname + "  ·  Online relay"
	}
	volume := os.Getenv("SIGNER_VOLUME")
	if volume == "" {
		volume = "tailnet-lock-state"
	}
	return "Docker  ·  " + volume
}
func (m *model) review() string {
	lines := []string{m.op.hint}
	if m.mode() == "Local" {
		lines = append(lines, m.target())
	}
	for i, v := range m.values {
		lines = append(lines, m.op.fields[i], v)
	}
	if m.op.id == "sign" || m.op.id == "offline-sign" || m.op.id == "submit" {
		lines = append(lines, "Verify BOTH keys independently before approval.")
	}
	return ansi.Hardwrap(clean(strings.Join(lines, "\n")), m.contentWidth(), true)
}
func (m *model) fitsReview() bool { return lipgloss.Height(m.review()) <= m.rows() }
func (m *model) content() (string, string, string) {
	w := m.contentWidth()
	switch m.page {
	case "menu", "peers":
		title := "Operations"
		items := m.items()
		hint := items[min(m.cursor, len(items)-1)].hint
		help := "↑↓ Select   Enter Open   Tab Mode   q Quit"
		if m.submenu != "" {
			title = local[m.parentCursor].title
			help = "↑↓ Select   Enter Open   Esc Back   Tab Mode   q Quit"
			if w < lipgloss.Width(help) {
				help = "↑↓ Move  Enter Open  Esc Back"
			}
		}
		if m.page == "peers" {
			title = "Filtered peers"
			items = nil
			for _, p := range m.peers {
				items = append(items, action{title: p.DNSName + "  " + p.NodeKey})
			}
			hint = "Select a peer to review its keys."
			help = "↑↓ Select   Enter Review   Esc Back"
		}
		start := max(0, m.cursor-m.rows()+1)
		var lines []string
		for i := start; i < min(len(items), start+m.rows()); i++ {
			label := ansi.Truncate(strings.ReplaceAll(clean(items[i].title), "\n", " "), w-5, "…")
			if _, ok := localMenus[items[i].id]; ok {
				label += "  ›"
			}
			line := "    " + label
			if i == m.cursor {
				line = selected.Width(w).Render("  › " + label)
			}
			lines = append(lines, line)
		}
		return fmt.Sprintf("%s   %d/%d", title, m.cursor+1, len(items)), strings.Join(lines, "\n") + "\n\n" + muted.Render(ansi.Truncate(hint, w, "…")), help
	case "save":
		return "Save transfer", "New file path\n" + m.input.View(), "Enter Save   Esc Cancel"
	case "input":
		prompt := m.op.fields[len(m.values)]
		help := "Enter Continue   Esc Cancel"
		if prompt == registrationName {
			help = "↓ Next   ↑ Back   Enter Review   Esc Cancel"
		}
		return m.op.title, ansi.Wrap(m.op.hint, w, "") + "\n\n" + accent.Render(prompt) + "\n" + m.input.View(), help
	case "review":
		if !m.fitsReview() {
			return m.op.title, "Enlarge the terminal to review all fields.", "Esc Cancel"
		}
		return m.op.title, m.review() + "\n\n" + warn.Render("Type "+m.op.confirm+"  › "+m.typed+"▏"), "Enter Confirm   Esc Cancel"
	case "running":
		return m.op.title, "Working…", "Ctrl+C Cancel"
	default:
		lines := strings.Split(ansi.Hardwrap(m.body, w, true), "\n")
		m.offset = max(0, min(m.offset, len(lines)-m.rows()))
		end := min(len(lines), m.offset+m.rows())
		help := "↑↓ Scroll   PgUp/PgDn   Esc Back"
		if m.exportable {
			help = "r QR code   s Save   ↑↓ Scroll   Esc Back"
		}
		return fmt.Sprintf("%s   %d/%d", m.op.title, end, len(lines)), strings.Join(lines[m.offset:end], "\n"), help
	}
}

func (m *model) View() tea.View {
	title, body, help := m.content()
	w := m.contentWidth()
	var tabs []string
	for i, t := range modes {
		label := muted.Render(t.name)
		if i == m.tab {
			label = accent.Render(t.name)
		}
		tabs = append(tabs, label)
	}
	header := accent.Render("◆ "+appName) + "    " + strings.Join(tabs, "   ")
	if lipgloss.Width(header) > w {
		header = accent.Render("◆ " + appName + "   " + m.mode())
	}
	rule := muted.Render(strings.Repeat("─", w))
	lines := []string{header, muted.Render(ansi.Truncate(clean(m.target()), w, "…")), rule, accent.Render(title), "", body}
	footer := warn.Render(ansi.Truncate(clean(m.notice), w, "…")) + "\n" + muted.Render(ansi.Truncate(help, w, "…"))
	content := strings.Join(lines, "\n")
	content += strings.Repeat("\n", max(1, m.height-lipgloss.Height(content)-3)) + footer
	if m.page == "qr" {
		content = renderQR(m.transfer, m.width, m.height) + "\nEsc Back"
	}
	if m.width < 42 || m.height < 14 {
		content = "Resize to 42 × 14 or larger"
	}
	v := tea.NewView(lipgloss.NewStyle().PaddingLeft(2).Render(content))
	v.AltScreen = true
	return v
}

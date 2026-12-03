package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"pgmon/internal/monitor"
	"pgmon/internal/tui/views/shared"
)

// contextPickerModel switches the kubectl context used by the session. It is
// searchable because every printable key edits the filter.
type contextPickerModel struct {
	cfg           monitor.Config
	previous      tea.Model
	contexts      []string
	cursor        int
	filter        string
	width, height int
	loading       bool
	err           error
	notice        string
}

func listContextsCmd() tea.Cmd {
	return func() tea.Msg { return monitor.ListContexts() }
}

func (m contextPickerModel) Init() tea.Cmd { return listContextsCmd() }

func (m contextPickerModel) filteredContexts() []string {
	if m.filter == "" {
		return m.contexts
	}
	needle := strings.ToLower(m.filter)
	var matches []string
	for _, name := range m.contexts {
		if strings.Contains(strings.ToLower(name), needle) {
			matches = append(matches, name)
		}
	}
	return matches
}

func (m contextPickerModel) move(delta int) contextPickerModel {
	n := len(m.filteredContexts())
	if n == 0 {
		m.cursor = 0
		return m
	}
	m.cursor = (m.cursor + delta + n) % n
	return m
}

func (m contextPickerModel) selectContext() (tea.Model, tea.Cmd) {
	matches := m.filteredContexts()
	if m.loading || m.err != nil || len(matches) == 0 {
		return m, nil
	}
	chosen := matches[min(m.cursor, len(matches)-1)]
	cfg := m.cfg
	if chosen != cfg.Context {
		// A different cluster must not inherit the previous cluster's scope.
		cfg.Namespace, cfg.Cluster = "", ""
	}
	cfg.Context = chosen
	next := discoveryModel{cfg: cfg, width: m.width, height: m.height, loading: true}
	return next, discoverCmd(cfg)
}

func (m contextPickerModel) previousScreen() (tea.Model, tea.Cmd) {
	switch previous := m.previous.(type) {
	case discoveryModel:
		return previous, nil
	case model:
		// Collection results sent while the picker was open were discarded.
		previous.sqlBusy, previous.kubeBusy, previous.replayBusy, previous.busy = false, false, false, false
		return previous, previous.Init()
	default:
		return m, tea.Quit
	}
}

func (m contextPickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case monitor.ContextList:
		m.loading, m.err, m.contexts, m.cursor = false, msg.Err, msg.Contexts, 0
	case monitor.DiscoveryResult:
		// Discovery may finish while the picker is open. Keep the result on the
		// screen we return to instead of dropping it with the picker.
		if previous, ok := m.previous.(discoveryModel); ok {
			previous.cfg, previous.clusters, previous.err = msg.Config, msg.Clusters, msg.Err
			previous.loading, previous.cursor = false, 0
			m.previous = previous
			// Discovery may have resolved the current context while loading.
			m.cfg = msg.Config
		}
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			if m.filter != "" {
				m.filter, m.cursor = "", 0
				return m, nil
			}
			return m.previousScreen()
		case "ctrl+r":
			m.loading, m.err, m.cursor = true, nil, 0
			return m, m.Init()
		case "backspace", "ctrl+h":
			runes := []rune(m.filter)
			if len(runes) > 0 {
				m.filter, m.cursor = string(runes[:len(runes)-1]), 0
			}
		case "up", "shift+tab":
			m = m.move(-1)
		case "down", "tab":
			m = m.move(1)
		case "home":
			m.cursor = 0
		case "end":
			m.cursor = max(0, len(m.filteredContexts())-1)
		case "enter":
			return m.selectContext()
		default:
			if msg.Type == tea.KeyRunes {
				m.filter += string(msg.Runes)
				m.cursor = 0
			} else if msg.Type == tea.KeySpace {
				m.filter += " "
				m.cursor = 0
			}
		}
	}
	return m, nil
}

func (m contextPickerModel) View() string {
	w, h := m.width, m.height
	if w == 0 {
		w = 100
	}
	if h == 0 {
		h = 24
	}
	if w < 32 || h < 10 {
		return shared.FitLine("pgmon · enlarge terminal to 32×10", w)
	}
	width := w - 2
	title := shared.Cyan.Bold(true).Render("pg") + shared.Bright.Bold(true).Render("mon") + shared.Muted.Render(" / SELECT KUBERNETES CLUSTER")
	subtitle := shared.Muted.Render("current " + shared.ValueOr(m.cfg.Context, "context unknown") + " · search your kubeconfig contexts")
	header := []string{title, subtitle}
	if m.notice != "" {
		for _, line := range strings.Split(ansi.Hardwrap(m.notice, width, true), "\n") {
			header = append(header, shared.Amber.Render(line))
		}
	}
	// Keep at least one selectable row visible on short terminals.
	maxHeader := max(0, h-7)
	if len(header) > maxHeader {
		header = header[:maxHeader]
	}
	bodyHeight := max(0, h-len(header)-4)
	body := m.bodyLines(width, bodyHeight)
	if len(body) > bodyHeight {
		body = body[:bodyHeight]
	}
	for len(body) < bodyHeight {
		body = append(body, "")
	}
	search := "Search  "
	if m.filter == "" {
		search += shared.Muted.Render("type to filter contexts")
	} else {
		search += m.filter
	}
	search += shared.Cyan.Render("▏")
	separator := shared.Muted.Render(strings.Repeat("─", width))
	lines := append([]string{}, header...)
	lines = append(lines, search, separator)
	lines = append(lines, body...)
	lines = append(lines, separator, shared.Muted.Render(m.footer(width)))
	for i := range lines {
		lines[i] = " " + shared.FitLine(lines[i], width)
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m contextPickerModel) bodyLines(width, height int) []string {
	if height <= 0 {
		return nil
	}
	switch {
	case m.loading:
		return []string{shared.Cyan.Render("◌ Reading kubeconfig contexts…")}
	case m.err != nil:
		lines := []string{shared.Amber.Render("Unable to read kubeconfig contexts.")}
		for _, line := range strings.Split(ansi.Hardwrap(m.err.Error(), width, true), "\n") {
			lines = append(lines, line)
		}
		return append(lines, "", shared.Muted.Render("Press ctrl+r to retry or esc to go back."))
	case len(m.contexts) == 0:
		return []string{
			shared.Amber.Render("No kubectl contexts found."),
			"",
			"Add a context to your kubeconfig, then press ctrl+r to reload.",
		}
	}
	matches := m.filteredContexts()
	if len(matches) == 0 {
		return []string{
			shared.Amber.Render(fmt.Sprintf("No contexts match %q.", m.filter)),
			"",
			shared.Muted.Render("Backspace to edit the search, or esc to clear it."),
		}
	}
	count := fmt.Sprintf("%d contexts found · choose one to switch", len(matches))
	if len(matches) == 1 {
		count = "1 context found · choose one to switch"
	}
	prefix := []string{shared.Bright.Render(count), ""}
	suffix := 0
	if height >= 6 {
		suffix = 2
	} else if height >= 4 {
		suffix = 1
	}
	rowCapacity := max(1, height-len(prefix)-suffix)
	start := max(0, min(m.cursor-rowCapacity/2, len(matches)-rowCapacity))
	end := min(len(matches), start+rowCapacity)
	lines := append([]string(nil), prefix...)
	for i := start; i < end; i++ {
		name := matches[i]
		marker, style := "  ", shared.Bright
		if i == m.cursor {
			marker, style = "▸ ", shared.Cyan.Bold(true)
		}
		row := style.Render(marker + name)
		if name == m.cfg.Context {
			row += shared.Muted.Render("  (current)")
		}
		lines = append(lines, row)
	}
	if len(lines) < height {
		lines = append(lines, "")
	}
	if len(matches) > rowCapacity && len(lines) < height {
		lines = append(lines, shared.Muted.Render(fmt.Sprintf("Showing %d–%d of %d", start+1, end, len(matches))))
	}
	return lines
}

func (m contextPickerModel) footer(width int) string {
	if width < 45 {
		switch {
		case m.err != nil:
			return "ctrl+r retry · esc · ^C quit"
		case m.filter != "":
			return "esc clear · ↑↓ · enter · ^C"
		default:
			return "type · ↑↓ · enter · esc · ^C"
		}
	}
	short := width < 60
	if m.err != nil {
		if short {
			return "ctrl+r retry · esc back · ^C quit"
		}
		return "ctrl+r retry · esc back · ctrl+c quit"
	}
	if m.filter != "" {
		if short {
			return "type · esc clear · ↑↓ · enter · ^C quit"
		}
		return "type to search · esc clear · ↑↓ select · enter switch · ctrl+c quit"
	}
	if short {
		return "type search · ↑↓ · enter switch · esc back · ^C quit"
	}
	return "type to search · ↑↓ select · enter switch · esc back · ctrl+c quit"
}

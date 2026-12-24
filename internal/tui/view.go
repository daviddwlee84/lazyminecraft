package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/daviddwlee84/lazyminecraft/internal/logview"
)

var (
	accent   = lip.NewStyle().Foreground(lip.Color("6")).Bold(true)
	muted    = lip.NewStyle().Foreground(lip.Color("8"))
	selected = lip.NewStyle().Foreground(lip.Color("6")).Reverse(true).Bold(true)
	warning  = lip.NewStyle().Foreground(lip.Color("3")).Bold(true)
	failure  = lip.NewStyle().Foreground(lip.Color("1")).Bold(true)
)

func (m *model) paint(style lip.Style, s string) string {
	if m.color {
		return style.Render(s)
	}
	return s
}
func fit(s string, w int) string {
	s = ansi.Truncate(s, max(0, w), "…")
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}
func (m *model) bodyHeight() int  { return max(1, m.height-5) }
func (m *model) first() int       { return max(0, m.index-m.bodyHeight()+1) }
func (m *model) firstOption() int { return max(0, m.option-m.bodyHeight()+1) }
func (m *model) listWidth() int {
	if m.width < 72 {
		if (m.mode == browse && !m.detail && len(m.rows) > 0) || m.mode == filter {
			return m.width
		}
		return 0
	}
	return min(42, m.width/3)
}
func (m *model) contents() string {
	if m.mode == help {
		return `Navigation
↑/↓ or k/j    Move selection or scroll
Tab / Shift+Tab, h/l    Change pane
Home / End, PgUp / PgDn    Jump
/    Filter by server, target or edition
Esc    Back / clear filter

Tabs
1–7 or [ ]    Select view
Logs: Space pause/resume · b game/backup · : command
Players: online roster every 20s · o grant / O revoke operator
Allowlist: a add · d remove · y confirm
Cost: b estimate headroom · r refresh
Settings: e edit one key=value · restart separately
Backups: s/S source, b create, d download, i inspect
v verify, u upload local to private GitHub, R restore

Operations
Enter    Choose an action
r    Refresh selected server
y / Y    Yank game invitation / host:port
c    Copy current view (may contain private details)
m    Toggle mouse / terminal selection
y    Confirm after reviewing the plan
Ctrl+C    Interrupt (not rollback)
q    Quit when no write is pending`
	}
	s := m.selected()
	if len(m.servers) == 0 {
		return "No registered servers.\n\nEdit config.toml or run:\n\nlazyminecraft servers add ID --host local --dir /absolute/path --edition bedrock --version VERSION --players NAME --accept-eula --yes"
	}
	if len(m.rows) == 0 {
		return "No matches. Esc clears the filter."
	}
	info := fmt.Sprintf("%s · %s\nHost    %s\nWorld   %s\nBackup  %s", s.ID, s.Edition, s.Target, s.World, s.Backup)
	if m.mode == preview {
		return info + "\n\nPreparing preview…"
	}
	if m.mode == review {
		return info + "\n\n" + m.plan
	}
	if m.page != overview {
		return m.panelText()
	}
	rec := m.records[s.ID]
	if rec.output != "" {
		info += "\n\n" + rec.output
	}
	if rec.statusError != "" {
		info += "\n\n" + rec.statusError
	}
	if rec.status != "" {
		info += "\n\n" + rec.status
	}
	return info
}
func (m *model) lines() []string {
	width := max(1, m.width-m.listWidth()-4)
	content := clean(m.contents())
	if m.mode == adminResult || m.mode == confirmPlayer {
		return strings.Split(ansi.Wrap(content, width, ""), "\n")
	}
	if m.color && m.page == logs && m.mode == browse {
		rows := strings.Split(content, "\n")
		for i := 2; i < len(rows); i++ {
			rows[i] = logview.Line(rows[i], true)
		}
		content = strings.Join(rows, "\n")
	}
	return strings.Split(ansi.Hardwrap(content, width, true), "\n")
}
func (m *model) maxScroll() int { return max(0, len(m.lines())-m.bodyHeight()) }
func (m *model) pane(isList bool, width int) string {
	if width == 0 {
		return ""
	}
	focused := isList == (!m.detail && (m.mode == browse || m.mode == filter)) || width == m.width
	style := muted
	title := tabs[m.page] + " · " + m.selected().ID
	if !isList && m.mode == browse && m.page == logs {
		source := "game"
		if m.backup {
			source = "backup"
		}
		state := "follow"
		if m.paused {
			state = "paused"
		}
		title = "Logs · " + source + " · " + state + " · " + m.selected().ID
	}
	if !isList && m.mode == browse && m.page == backups {
		title = "Backups · " + sources[m.source] + " · " + m.selected().ID
	}
	if isList {
		title = fmt.Sprintf("Servers %d", len(m.rows))
	} else {
		switch m.mode {
		case typing:
			title = "Input"
		case confirmPlayer:
			title = "Review: " + m.verb
		case adminResult:
			title = "Result: " + m.verb
		case menu:
			title = "Actions · " + m.selected().ID
		case help:
			title = "Help"
		case preview, review:
			title = "Review: " + commands[m.option].name
		}
	}
	if focused {
		style = accent
		title = "* " + title
	}
	title = ansi.Truncate("─ "+title+" ", width-2, "…")
	rows := []string{m.paint(style, "╭"+title+strings.Repeat("─", width-2-ansi.StringWidth(title))+"╮")}
	edge := m.paint(style, "│")
	var lines []string
	if !isList && m.mode != menu {
		lines = m.lines()
	}
	start := min(m.offset, max(0, len(lines)-m.bodyHeight()))
	for i := 0; i < m.bodyHeight(); i++ {
		label := ""
		active := false
		switch {
		case isList:
			j := m.first() + i
			if j < len(m.rows) {
				item := m.rows[j]
				active = j == m.index
				label = fit(item.ID, width-14) + " " + item.Edition
			} else if i == 0 {
				label = "No servers"
			}
		case m.mode == menu:
			j := m.firstOption() + i
			if j < len(commands) {
				label = commands[j].label
				active = j == m.option
				if commands[j].mutates {
					label += " …"
				}
			}
		case i+start < len(lines):
			label = lines[i+start]
		}
		if isList || m.mode == menu {
			if active {
				label = m.paint(selected, fit("> "+label, width-4))
			} else {
				label = "  " + label
			}
		} else if m.mode == browse && (m.page == allowlist || m.page == backups) && strings.HasPrefix(label, "> ") {
			label = m.paint(selected, fit(label, width-4))
		} else if i+start == 0 {
			label = m.paint(accent, label)
		} else if m.mode == browse && m.page == overview && i+start == 5 && m.records[m.selected().ID].failed {
			label = m.paint(failure, label)
		}
		rows = append(rows, edge+" "+fit(label, width-4)+" "+edge)
	}
	rows = append(rows, m.paint(style, "╰"+strings.Repeat("─", width-2)+"╯"))
	return strings.Join(rows, "\n")
}
func (m *model) footer() string {
	switch m.mode {
	case typing:
		return "Enter submit   Ctrl+U clear   Esc cancel"
	case confirmPlayer:
		if m.offset < m.maxScroll() {
			return "↓ scroll to review   Esc cancel"
		}
		return "y confirm change   Esc cancel"
	case adminResult:
		return "↑↓ scroll   Enter/Esc back"
	case help:
		return "↑↓/jk scroll   Esc back"
	case preview:
		return "Esc cancel preview"
	case review:
		if m.offset < m.maxScroll() {
			return "↓ scroll to review   Esc cancel"
		}
		return "y confirm " + commands[m.option].name + "   Esc cancel"
	case filter:
		return "Enter keep   Esc cancel   Ctrl+U clear"
	case menu:
		return "↑↓/jk select   Enter choose   Esc back"
	}
	if m.pending.write {
		if m.page != overview {
			return "Working · Ctrl+C interrupts waiting, not rollback"
		}
		return "Ctrl+C interrupt (not rollback)   Tab focus"
	}
	if len(m.rows) == 0 {
		return "? help   Esc clear   q quit"
	}
	switch m.page {
	case backups:
		return m.backupFooter()
	case logs:
		if !m.backup {
			return ": command  Space pause/resume  b backup  ↑↓ scroll  r refresh  ? help"
		}
		return "Space pause/resume  b game logs  ↑↓ scroll  r refresh  ? help  q quit"
	case players:
		return "o grant operator  O revoke  r refresh  Tab pane  ? help  q quit"
	case settings:
		return "e edit key=value  r refresh  Tab pane  ? help  q quit"
	case allowlist:
		if len(m.cache[m.key()].Names) > 0 {
			return "a add   d remove   ↑↓ select   r refresh   ? help   q quit"
		}
	case cost:
		if m.cache[m.key()].Cost != nil {
			return "b monthly limit   r refresh   [ ] tabs   ? help   q quit"
		}
	}
	if m.width < 72 {
		return "Enter actions  Tab pane  ? help  q quit"
	}
	return "↑↓/jk move   Tab pane   Enter actions   r refresh   / filter   ? help   q quit"
}
func (m *model) View() tea.View {
	if m.width < 28 || m.height < 8 {
		v := tea.NewView(ansi.Truncate("Resize or q to quit", max(0, m.width), ""))
		v.AltScreen = true
		return v
	}
	w := m.listWidth()
	panes := m.pane(true, w)
	if w == 0 {
		panes = m.pane(false, m.width)
	} else if w < m.width {
		panes = lip.JoinHorizontal(lip.Top, panes, m.pane(false, m.width-w))
	}
	head := m.tabBar()
	if m.query != "" {
		head = " Filter: " + m.query
	}
	if m.mode == filter {
		head = " / " + m.query + "│"
	}
	note := m.note
	if note == "" {
		note = "m: toggle mouse"
		if m.mode == browse {
			note = "y invite · Y host:port · c view · m mouse"
		}
		if m.mode == filter {
			note = "Type to search"
		}
		if !m.mouse {
			note = "Mouse off · m: enable"
		}
	}
	if m.mode == browse && m.page != overview {
		o := m.cache[m.key()]
		if o.problem != "" {
			note = "! " + o.problem
		} else if m.note == "" && !o.at.IsZero() {
			note = "Updated " + o.at.Format("15:04:05") + " · y invite · Y host:port · c view"
		}
	}
	if m.pending.name != "" {
		note = m.pending.id + " · " + m.pending.name + " …"
		if m.pending.preview {
			note += " (preview)"
		}
	}
	footerStyle := accent
	if m.mode == review || m.mode == confirmPlayer {
		footerStyle = warning
		note = "Review changes for " + m.selected().ID
	}
	v := tea.NewView(fit(head, m.width) + "\n" + panes + "\n" + m.paint(muted, fit(" "+note, m.width)) + "\n" + m.paint(footerStyle, fit(" "+m.footer(), m.width)))
	v.AltScreen = true
	if m.mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

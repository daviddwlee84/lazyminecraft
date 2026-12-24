package tui

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
)

type Panel func(context.Context, string, string, string) (ops.PanelData, error)

const (
	overview = iota
	logs
	players
	allowlist
	cost
	settings
	backups
)

var tabs = []string{"Overview", "Logs", "Players", "Allowlist", "Cost", "Settings", "Backups"}

type panelKey struct {
	source int
	id     string
	page   int
	backup bool
}
type observation struct {
	entries []ops.Backup
	ops.PanelData
	at      time.Time
	problem string
	index   int
	limit   *float64
}
type panelReply struct {
	request
	key  panelKey
	data ops.PanelData
	err  error
}
type tick struct {
	seq int
	key panelKey
}
type panels struct {
	load           Panel
	page           int
	backup, paused bool
	cache          map[panelKey]observation
	input, verb    string
}

func (m *model) key() panelKey {
	k := panelKey{id: m.selected().ID, page: m.page, backup: m.page == logs && m.backup}
	if k.page == backups {
		k.source = m.source
	}
	return k
}
func (m *model) open(page int) tea.Cmd {
	if m.pending.write || len(m.rows) == 0 || m.mode != browse {
		return nil
	}
	m.page, m.detail, m.offset, m.paused = page, true, 0, false
	if page == cost && time.Since(m.cache[m.key()].at) < 5*time.Minute {
		m.clearRequest()
		m.note = "Cached subscription estimate · r refresh"
		return nil
	}
	return m.refresh()
}
func (m *model) fetchPanel(verb, arg string) tea.Cmd {
	if m.load == nil || m.pending.write || len(m.rows) == 0 {
		return nil
	}
	m.clearRequest()
	k := m.key()
	write := verb != ""
	if !write {
		switch k.page {
		case logs:
			verb, arg = "logs", "game"
			if k.backup {
				arg = "backup"
			}
		case settings:
			verb = "config show"
		case players:
			verb = "players"
		case allowlist:
			verb = "allowlist list"
		case cost:
			verb = "cost"
		}
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	req := request{seq: m.pending.seq, id: k.id, name: verb, write: write}
	m.pending = req
	m.note = ""
	load := m.load
	return func() tea.Msg {
		defer cancel()
		data, err := load(ctx, k.id, verb, arg)
		return panelReply{req, k, data, err}
	}
}
func (m *model) acceptPanel(r panelReply) tea.Cmd {
	if m.pending != r.request {
		return nil
	}
	m.clearRequest()
	if r.write && r.key.page != allowlist {
		m.mode = adminResult
		m.offset = 0
		m.note = ""
		m.input = ""
		m.plan = clean(r.data.Text)
		if r.err != nil {
			m.plan = "! Could not confirm result; check server state before retrying.\n" + clean(r.err.Error())
		}
		return nil
	}
	old := m.cache[r.key]
	old.problem = ""
	if r.err != nil {
		old.problem = clean(r.err.Error())
		if r.write {
			old.problem += " · verify with r"
		}
	} else {
		selected := ""
		if old.index < len(old.Names) {
			selected = old.Names[old.index]
		}
		old.PanelData = r.data
		old.Text = clean(old.Text)
		old.at = time.Now()
		old.index = 0
		for i, n := range old.Names {
			if n == selected {
				old.index = i
			}
		}
		if r.write {
			m.note = "✓ " + r.name + " · verified on " + r.id
		}
	}
	m.cache[r.key] = old
	if m.key() != r.key || m.mode != browse {
		return nil
	}
	if m.page == logs && !m.paused && r.err == nil {
		m.offset = m.maxScroll()
	}
	if m.page == allowlist && r.err == nil {
		m.showPlayer()
	}
	if r.err != nil || m.paused || (m.page != logs && m.page != players) {
		return nil
	}
	delay := 4 * time.Second
	if m.page == players {
		delay = 20 * time.Second
	}
	next := tick{m.pending.seq, r.key}
	return tea.Tick(delay, func(time.Time) tea.Msg { return next })
}
func (m *model) showPlayer() {
	row := m.cache[m.key()].index + 2
	m.offset = max(0, min(m.offset, row), row-m.bodyHeight()+1)
}
func (m *model) movePlayer(delta int) {
	k := m.key()
	obs := m.cache[k]
	obs.index = max(0, min(len(obs.Names)-1, obs.index+delta))
	m.cache[k] = obs
	m.showPlayer()
}
func (m *model) panelText() string {
	k := m.key()
	o := m.cache[k]
	header := k.id + " · " + tabs[m.page]
	if m.page == logs {
		if m.backup {
			header += " / backup"
		} else {
			header += " / game"
		}
		if m.paused {
			header += " · paused"
		} else {
			header += " · follow"
		}
	}
	if !o.at.IsZero() {
		header += " · " + o.at.Format("15:04:05")
	}
	if m.mode == adminResult {
		return header + "\n\n" + m.plan
	}
	if m.page == backups && m.mode == typing {
		var choices []string
		for _, server := range m.servers {
			if server.ID != k.id && server.Edition == m.selected().Edition {
				choices = append(choices, server.ID)
			}
		}
		hint := "Register another compatible server first."
		if len(choices) > 0 {
			hint = "Registered: " + strings.Join(choices, ", ")
		}
		return "Restore to a different server ID\n" + hint + "\nSource: " + k.id + "\n" + m.operation.Ref + "\n\nDestination ID > " + m.input + "│"
	}
	if m.page == backups && m.mode == browse {
		return m.backupText()
	}
	if m.mode == typing && m.verb == "command" {
		tail := strings.Split(o.Text, "\n")
		tail = tail[max(0, len(tail)-6):]
		return header + "\n" + strings.Join(tail, "\n") + "\n\nServer console · one command\n: " + m.input + "│"
	}
	if m.mode == typing {
		return header + "\n\n" + m.verb + "\n> " + m.input + "│"
	}
	if m.mode == confirmPlayer {
		if m.page != allowlist {
			return fmt.Sprintf("%s · %s · %s\nWorld: %s\n\n%s", k.id, m.selected().Edition, m.verb, m.selected().World, m.plan)
		}
		return fmt.Sprintf("Review change · %s\n\nServer   %s\nWorld    %s\nPlayer   %s\nAction   %s\n\n%s", m.selected().Edition, k.id, m.selected().World, m.input, m.verb, m.selected().Target)
	}
	if o.problem != "" {
		header += "\n! " + o.problem
		if !o.at.IsZero() {
			header += "\nLast known (stale)"
		}
	}
	if o.at.IsZero() {
		if o.problem == "" {
			return header + "\nLoading…"
		}
		return header
	}
	body := o.Text
	switch m.page {
	case settings:
		body = "server.properties · disk, not live\n" + body + "\n\ne  Edit key=value (requires restart)"
	case cost:
		if o.Cost != nil {
			r := *o.Cost
			r.Limit = o.limit
			if r.Limit != nil && r.Projected != nil {
				left := *r.Limit - *r.Projected
				r.Remaining = &left
			}
			body = r.String()
		}
	case allowlist:
		var names []string
		for i, n := range o.Names {
			prefix := "  "
			if i == o.index {
				prefix = "> "
			}
			names = append(names, prefix+clean(n))
		}
		body = strings.Join(names, "\n")
	}
	if body == "" {
		body = "No entries."
	}
	return header + "\n\n" + body
}
func (m *model) editPanel(key, text string) tea.Cmd {
	if key == "esc" {
		m.input, m.plan = "", ""
		m.mode, m.note, m.offset = browse, "", 0
		if m.page == allowlist {
			m.showPlayer()
		} else if m.page == logs || m.page == players || m.page == settings {
			return m.refresh()
		}
		return nil
	}
	if m.mode == confirmPlayer {
		if key == "y" && m.offset >= m.maxScroll() {
			m.mode, m.offset = browse, 0
			if m.page == backups {
				return m.loadBackups(m.operation)
			}
			return m.fetchPanel(m.verb, m.input)
		}
		if key == "down" || key == "j" {
			m.navigate(1)
		}
		if key == "up" || key == "k" {
			m.navigate(-1)
		}
		return nil
	}
	switch key {
	case "ctrl+u":
		m.input = ""
	case "backspace":
		r := []rune(m.input)
		if len(r) > 0 {
			m.input = string(r[:len(r)-1])
		}
	case "enter":
		if m.page == backups {
			m.operation.To = m.input
			m.reviewBackup()
			return nil
		}
		if m.page == cost {
			k := m.key()
			o := m.cache[k]
			o.limit = nil
			if m.input != "" {
				v, e := strconv.ParseFloat(m.input, 64)
				if e != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
					m.note = "Enter a finite nonnegative amount"
					return nil
				}
				o.limit = &v
			}
			m.cache[k] = o
			m.mode, m.note, m.offset = browse, "", 0
			return nil
		}
		if m.page != allowlist {
			line, note, err := ops.AdminPlan(m.selected().Edition, m.verb, m.input)
			if err != nil {
				m.note = err.Error()
				return nil
			}
			m.plan = line + "\n\n" + note
		} else if !ops.ValidPlayer(m.input) {
			m.note = "Enter a valid Gamertag"
			return nil
		}
		m.mode, m.offset, m.note = confirmPlayer, 0, ""
		return nil
	default:
		limit := 64
		if m.verb == "command" {
			limit = 1024
		}
		if len(m.input)+len(text) > limit || strings.ContainsAny(text, "\n\r\x1b\t") {
			m.note = "Rejected multiline or oversized input"
			return nil
		}
		m.input += text
	}
	m.offset = m.maxScroll()
	return nil
}
func (m *model) panelKeyPress(s string) (tea.Cmd, bool) {
	if m.pending.write {
		return nil, true
	}
	if len(s) == 1 && s[0] >= '1' && s[0] <= '7' {
		return m.open(int(s[0] - '1')), true
	}
	if s == "[" || s == "]" {
		step := 1
		if s == "[" {
			step = -1
		}
		return m.open((m.page + step + len(tabs)) % len(tabs)), true
	}
	if m.page == overview || len(m.rows) == 0 {
		return nil, false
	}
	if m.page == backups {
		return m.backupKeys(s)
	}
	o := m.cache[m.key()]
	if (m.page == logs && s == ":" && !m.backup) || (m.page == players && (s == "o" || s == "O")) || (m.page == settings && s == "e") {
		m.clearRequest()
		m.detail = true
		m.mode = typing
		m.offset = 0
		m.input = ""
		m.note = ""
		m.plan = ""
		m.verb = map[string]string{":": "command", "o": "op", "O": "deop", "e": "config set"}[s]
		m.offset = m.maxScroll()
		return nil, true
	}
	switch m.page {
	case logs:
		if s == "b" {
			m.backup = !m.backup
			return m.open(logs), true
		}
		if s == " " || s == "space" {
			m.paused = !m.paused
			if !m.paused {
				return m.refresh(), true
			}
			m.clearRequest()
			return nil, true
		}
	case allowlist:
		if s == "a" || s == "d" {
			if o.problem != "" || len(o.Names) == 0 || m.pending.name != "" {
				m.note = "Refresh the list first"
				return nil, true
			}
			m.detail = true
			m.offset = 0
			m.note = ""
			if s == "a" {
				m.mode, m.verb, m.input = typing, "allowlist add", ""
			} else if len(o.Names) > 1 {
				m.mode, m.verb, m.input = confirmPlayer, "allowlist remove", o.Names[o.index]
			} else {
				m.note = "Cannot remove the last player"
			}
			return nil, true
		}
	case cost:
		if s == "b" && o.Cost != nil {
			m.detail = true
			m.mode, m.verb, m.input, m.offset = typing, "Monthly limit ("+o.Cost.Currency+") · blank clears", "", 0
			return nil, true
		}
	}
	return nil, false
}
func (m *model) tabLabel(i int) string {
	label := tabs[i]
	if m.width < 74 {
		label = []string{"Home", "Log", "Who", "List", "Cost", "Set", "Back"}[i]
	}
	if m.width < 35 {
		if i == m.page {
			return fmt.Sprintf("[%d]", i+1)
		}
		return fmt.Sprintf(" %d ", i+1)
	}
	if m.width < 54 {
		label = label[:1]
	}
	v := fmt.Sprintf(" %d %s ", i+1, label)
	if i == m.page {
		return "[" + strings.TrimSpace(v) + "]"
	}
	return v
}
func (m *model) tabBar() string {
	var b strings.Builder
	for i := range tabs {
		label := m.tabLabel(i)
		if i == m.page {
			label = m.paint(selected, label)
		}
		b.WriteString(label)
	}
	if m.width >= 92 {
		b.WriteString(m.paint(muted, "   lazyminecraft"))
	}
	return fit(b.String(), m.width)
}
func (m *model) clickTab(x int) tea.Cmd {
	for i := range tabs {
		x -= ansi.StringWidth(m.tabLabel(i))
		if x < 0 {
			return m.open(i)
		}
	}
	return nil
}

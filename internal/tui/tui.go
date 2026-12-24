// Package tui presents the same operations as the CLI, without owning a terminal subprocess.
package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
	"github.com/rivo/uniseg"
)

type Server struct{ ID, Edition, Target, World, Backup string }
type Action func(ctx context.Context, id, action string, preview bool) (string, error)

type command struct {
	name, label string
	mutates     bool
}

var commands = []command{
	{"status", "Refresh status", false},
	{"backup list", "Backup Manager", false},
	{"azure plan", "Estimate Azure cost", false},
	{"deploy", "Deploy server", true},
	{"start", "Start server", true},
	{"stop", "Stop + snapshot", true},
}
var (
	up   = key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up"))
	down = key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down"))
)

type mode int

const (
	browse mode = iota
	filter
	menu
	preview
	review
	help
	typing
	confirmPlayer
	adminResult
)

type request struct {
	seq            int
	id, name       string
	preview, write bool
}
type reply struct {
	request
	output string
	err    error
}
type record struct {
	status, output, statusError string
	failed                      bool
}
type model struct {
	managerState
	sharing
	panels
	ctx                        context.Context
	act                        Action
	servers, rows              []Server
	records                    map[string]record
	index, option, offset      int
	width, height              int
	detail, mouse, color       bool
	mode                       mode
	query, priorQuery, priorID string
	plan, note                 string
	pending                    request
	cancel                     context.CancelFunc
}

func Run(ctx context.Context, servers []Server, action Action, load Panel, invite Invite, manager BackupManager) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := newModel(ctx, servers, action)
	m.load = load
	m.invite = invite
	m.manager = manager
	_, err := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	return err
}

func newModel(ctx context.Context, servers []Server, action Action) *model {
	m := &model{panels: panels{cache: make(map[panelKey]observation)}, ctx: ctx, servers: servers, rows: servers, act: action, width: 80, height: 24, mouse: true, color: os.Getenv("NO_COLOR") == "", records: map[string]record{}}
	return m
}
func (m *model) Init() tea.Cmd { return m.refresh() }
func (m *model) selected() Server {
	if len(m.rows) == 0 {
		return Server{}
	}
	return m.rows[m.index]
}
func (m *model) clearRequest() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.pending = request{seq: m.pending.seq + 1}
}
func (m *model) refresh() tea.Cmd {
	if len(m.rows) == 0 || m.pending.write {
		return nil
	}
	if m.page == backups {
		return m.loadBackups(ops.BackupRequest{Action: "catalog", Source: sources[m.source]})
	}
	if m.page != overview {
		return m.fetchPanel("", "")
	}
	return m.begin(commands[0], false)
}
func (m *model) begin(c command, dry bool) tea.Cmd {
	m.clearRequest()
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	m.pending = request{m.pending.seq, m.selected().ID, c.name, dry, c.mutates && !dry}
	req, act := m.pending, m.act
	m.note = ""
	return func() tea.Msg {
		defer cancel()
		output, err := act(ctx, req.id, req.name, req.preview)
		return reply{req, clean(output), err}
	}
}
func (m *model) complete(r reply) tea.Cmd {
	if r.request != m.pending {
		return nil
	}
	m.clearRequest()
	rec := m.records[r.id]
	if r.preview && r.err == nil && r.output != "" {
		m.mode, m.plan, m.offset = review, r.output, 0
		return nil
	}
	if r.preview {
		m.mode = browse
		if r.err == nil {
			r.err = fmt.Errorf("no plan returned; refusing to apply")
		}
	}
	if r.name == "status" {
		if r.err == nil {
			rec.status, rec.statusError = r.output, ""
		} else {
			rec.statusError = "Status unavailable: " + clean(r.err.Error())
			if rec.status != "" {
				rec.statusError += "\nLast known (stale)"
			}
		}
	} else {
		rec.failed = r.err != nil
		rec.output = r.name + " complete\n" + r.output
		if r.err != nil {
			rec.output = r.name + " failed: " + clean(r.err.Error()) + "\n" + r.output
		}
		if r.write {
			rec.status, rec.statusError = "", ""
			m.note = r.id + ": " + strings.SplitN(rec.output, "\n", 2)[0]
		}
	}
	m.records[r.id] = rec
	if r.write && m.mode == browse {
		return m.refresh()
	}
	return nil
}

// Normalize external terminal text before measuring or rendering it.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(s)))
}
func (m *model) refilter(q, id string) {
	m.query = q
	m.rows = nil
	m.index = 0
	m.offset = 0
	for _, s := range m.servers {
		if strings.Contains(strings.ToLower(s.ID+" "+s.Edition+" "+s.Target), strings.ToLower(q)) {
			if s.ID == id {
				m.index = len(m.rows)
			}
			m.rows = append(m.rows, s)
		}
	}
}
func (m *model) edit(s string) {
	s = strings.Join(strings.FieldsFunc(s, unicode.IsControl), " ")
	if q := m.query + s; len(q) <= 256 {
		m.refilter(q, m.selected().ID)
	}
}
func (m *model) navigate(delta int) tea.Cmd {
	switch {
	case m.mode == menu:
		m.option = max(0, min(len(commands)-1, m.option+delta))
	case m.mode == browse && m.detail && m.page == backups && m.cache[m.key()].problem == "":
		m.moveBackup(delta)
	case m.mode == browse && m.detail && m.page == allowlist && m.cache[m.key()].problem == "":
		m.movePlayer(delta)
	case m.mode == browse && m.detail && m.page == logs:
		m.paused = true
		m.offset = max(0, min(m.maxScroll(), m.offset+delta))
	case m.mode == adminResult || m.mode == confirmPlayer || m.mode == review || m.mode == help || (m.mode == browse && m.detail):
		m.offset = max(0, min(m.maxScroll(), m.offset+delta))
	case len(m.rows) > 0:
		next := max(0, min(len(m.rows)-1, m.index+delta))
		if m.index != next {
			m.index, m.offset = next, 0
			if m.mode == browse {
				return m.refresh()
			}
		}
	}
	return nil
}
func (m *model) choose() tea.Cmd {
	m.page = overview
	c := commands[m.option]
	if c.name == "backup list" && m.manager != nil {
		m.mode = browse
		return m.open(backups)
	}
	m.mode, m.detail, m.offset = browse, true, 0
	if c.mutates {
		m.mode = preview
	}
	return m.begin(c, c.mutates)
}
func (m *model) keyPress(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if s == "ctrl+c" {
		if m.pending.write {
			m.records[m.pending.id] = record{output: "Interrupted. Remote state unknown; refresh before retrying.", failed: true}
			m.clearRequest()
			m.note = "Remote state unknown; refresh before retrying."
			return nil
		}
		m.clearRequest()
		return tea.Quit
	}
	if m.pending.write && m.page != overview {
		return nil
	}
	if m.mode == adminResult && (s == "esc" || s == "q" || s == "enter") {
		m.mode, m.offset, m.plan = browse, 0, ""
		return m.refresh()
	}
	if m.mode == typing || m.mode == confirmPlayer {
		return m.editPanel(s, k.Text)
	}
	if m.mode == filter {
		switch s {
		case "esc", "enter":
			if s == "esc" {
				m.refilter(m.priorQuery, m.priorID)
			}
			m.mode = browse
			return m.refresh()
		case "backspace":
			parts := uniseg.NewGraphemes(m.query)
			last := 0
			for parts.Next() {
				last, _ = parts.Positions()
			}
			m.refilter(m.query[:last], m.selected().ID)
		case "ctrl+u":
			m.refilter("", m.selected().ID)
		case "up":
			return m.navigate(-1)
		case "down":
			return m.navigate(1)
		default:
			m.edit(k.Text)
		}
		return nil
	}
	if s == "m" {
		m.mouse = !m.mouse
		return nil
	}
	if s == "esc" || (s == "q" && m.mode != browse) || (s == "?" && m.mode == help) {
		if m.mode == preview {
			m.clearRequest()
		}
		if m.mode == browse && m.query != "" {
			m.refilter("", m.selected().ID)
			return m.refresh()
		}
		prior := m.mode
		m.mode, m.offset, m.plan = browse, 0, ""
		if prior == browse && m.page != overview {
			return m.open(overview)
		}
		if m.page == logs || m.page == players {
			return m.refresh()
		}
		return nil
	}
	if m.height < 8 || m.width < 28 {
		if s == "q" && !m.pending.write {
			return tea.Quit
		}
		return nil
	}
	if m.mode == preview {
		return nil
	}
	if m.mode == browse && !m.pending.write {
		if cmd, ok := m.panelKeyPress(s); ok {
			return cmd
		}
	}
	if key.Matches(k, up) {
		return m.navigate(-1)
	}
	if key.Matches(k, down) {
		return m.navigate(1)
	}
	switch s {
	case "pgdown":
		return m.navigate(m.bodyHeight())
	case "pgup":
		return m.navigate(-m.bodyHeight())
	case "home":
		return m.navigate(-1 << 30)
	case "end", "G":
		return m.navigate(1 << 30)
	}
	switch m.mode {
	case menu:
		if s == "enter" {
			return m.choose()
		}
	case review:
		if s == "y" && m.offset >= m.maxScroll() {
			m.mode, m.offset, m.plan = browse, 0, ""
			return m.begin(commands[m.option], false)
		}
	case browse:
		switch s {
		case "q":
			if !m.pending.write {
				m.clearRequest()
				return tea.Quit
			}
		case "?":
			m.mode, m.offset = help, 0
		case "tab", "shift+tab":
			m.detail = !m.detail
		case "left", "h":
			m.detail = false
		case "right", "l":
			m.detail = true
		case "r":
			return m.refresh()
		case "y", "Y":
			if !m.pending.write {
				return m.yank(s == "Y")
			}
		case "c":
			return tea.SetClipboard(m.contents())
		case "/":
			m.mode, m.priorQuery, m.priorID, m.detail = filter, m.query, m.selected().ID, false
		case "enter":
			if len(m.rows) > 0 && !m.pending.write {
				m.mode, m.option, m.offset = menu, 0, 0
			}
		}
	}
	return nil
}
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch x := msg.(type) {
	case invitationReady:
		return m, m.copyInvitation(x)
	case copied:
		if x.seq == m.yankSeq && m.selected().ID == x.id {
			m.note = x.note
		}
	case tea.WindowSizeMsg:
		m.width, m.height = x.Width, x.Height
		m.offset = min(m.offset, m.maxScroll())
	case backupReply:
		m.acceptBackup(x)
	case panelReply:
		return m, m.acceptPanel(x)
	case tick:
		if m.pending.seq == x.seq && m.mode == browse && x.key == m.key() && !m.paused {
			return m, m.refresh()
		}
	case reply:
		return m, m.complete(x)
	case tea.PasteMsg:
		if m.mode == typing {
			return m, m.editPanel("", x.Content)
		}
		if m.mode == filter {
			m.edit(clean(x.Content))
		}
	case tea.KeyPressMsg:
		return m, m.keyPress(x)
	case tea.MouseClickMsg:
		if m.pending.write && m.page != overview {
			break
		}
		if m.mouse && x.Button == tea.MouseLeft && x.Y == 0 && m.mode == browse {
			return m, m.clickTab(x.X)
		}
		if !m.mouse || x.Button != tea.MouseLeft || x.Y < 2 || x.Y >= 2+m.bodyHeight() {
			break
		}
		if m.mode == browse {
			m.detail = x.X >= m.listWidth()
			if m.detail && m.page == backups {
				row := m.firstBackup() + x.Y - 5
				obs := m.cache[m.key()]
				if x.Y >= 5 && row >= 0 && row < len(obs.entries) {
					m.moveBackup(row - obs.index)
				}
			}
			if m.detail && m.page == allowlist {
				row := m.offset + x.Y - 4
				obs := m.cache[m.key()]
				if row >= 0 && row < len(obs.Names) {
					m.movePlayer(row - obs.index)
				}
			}
			if !m.detail {
				row := m.first() + x.Y - 2
				if row < len(m.rows) {
					return m, m.navigate(row - m.index)
				}
			}
		} else if m.mode == menu && x.X >= m.listWidth() {
			row := m.firstOption() + x.Y - 2
			if row < len(commands) {
				m.option = row
			}
		}
	case tea.MouseWheelMsg:
		if m.pending.write && m.page != overview {
			break
		}
		if !m.mouse || m.mode == preview || m.mode == typing {
			break
		}
		if m.mode == browse {
			m.detail = x.X >= m.listWidth()
		}
		if x.Button == tea.MouseWheelUp {
			return m, m.navigate(-1)
		}
		if x.Button == tea.MouseWheelDown {
			return m, m.navigate(1)
		}
	}
	return m, nil
}

package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
)

type BackupManager interface {
	Manage(context.Context, string, ops.BackupRequest) (ops.BackupResult, error)
	BackupPlan(string, ops.BackupRequest) (string, error)
}

var sources = []string{"server", "restic", "local", "github"}

type managerState struct {
	manager   BackupManager
	source    int
	operation ops.BackupRequest
}
type backupReply struct {
	request
	key    panelKey
	result ops.BackupResult
	err    error
}

func (m *model) loadBackups(q ops.BackupRequest) tea.Cmd {
	if m.manager == nil || m.pending.write || len(m.rows) == 0 {
		return nil
	}
	m.clearRequest()
	k := m.key()
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	req := request{seq: m.pending.seq, id: k.id, name: "backup " + q.Action, write: q.Action != "catalog"}
	m.pending = req
	m.note = ""
	svc := m.manager
	return func() tea.Msg { defer cancel(); r, err := svc.Manage(ctx, k.id, q); return backupReply{req, k, r, err} }
}
func (m *model) acceptBackup(r backupReply) {
	if r.request != m.pending || m.key() != r.key {
		return
	}
	m.clearRequest()
	if r.write {
		m.mode = adminResult
		m.offset = 0
		m.plan = clean(r.result.Message)
		if r.err != nil {
			m.plan = "! " + clean(r.err.Error()) + "\n\nCheck the source and destination before retrying."
		}
		return
	}
	o := m.cache[r.key]
	o.problem = ""
	if r.err != nil {
		o.problem = clean(r.err.Error())
	} else {
		prev := ""
		if o.index < len(o.entries) {
			prev = o.entries[o.index].Ref
		}
		o.entries = r.result.Entries
		o.index = 0
		o.at = time.Now()
		for i, b := range o.entries {
			if b.Ref == prev {
				o.index = i
				break
			}
		}
	}
	m.cache[r.key] = o
	if m.mode == browse {
		m.offset = 0
	}
}
func (m *model) moveBackup(delta int) {
	k := m.key()
	o := m.cache[k]
	o.index = max(0, min(len(o.entries)-1, o.index+delta))
	m.cache[k] = o
	m.offset = 0
}
func (m *model) firstBackup() int { return max(0, m.cache[m.key()].index-max(1, m.bodyHeight()-3)+1) }
func sizeLabel(size int64) string {
	if size <= 0 {
		return "—"
	}
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	for _, u := range []struct {
		n     int64
		label string
	}{{1 << 30, "GiB"}, {1 << 20, "MiB"}, {1 << 10, "KiB"}} {
		if size >= u.n {
			return fmt.Sprintf("%.1f %s", float64(size)/float64(u.n), u.label)
		}
	}
	return "—"
}
func (m *model) backupText() string {
	o := m.cache[m.key()]
	w := max(1, m.width-m.listWidth()-4)
	if o.problem != "" {
		return "! " + o.problem + "\n\nPress r to retry or s to change source."
	}
	if o.at.IsZero() {
		return "Reading " + sources[m.source] + " backups…"
	}
	if len(o.entries) == 0 {
		return "No matching backups in " + sources[m.source] + ".\n\nb  Create an archive on the server\ns  Switch source"
	}
	var lines []string
	sourcesLine := "s  Server / Restic / Local / GitHub"
	if w < 36 {
		sourcesLine = "s switch source"
	}
	b := o.entries[o.index]
	ref := b.Ref
	if b.Source == "restic" {
		ref = ref[:min(12, len(ref))]
	}
	lines = append(lines, sourcesLine, fmt.Sprintf("%d/%d  %s", o.index+1, len(o.entries), ref), "  UTC               Kind     Size")
	for i := m.firstBackup(); i < len(o.entries); i++ {
		item := o.entries[i]
		marker := "  "
		if i == o.index {
			marker = "> "
		}
		date := item.Time.UTC().Format("2006-01-02 15:04")
		if w < 36 {
			date = item.Time.UTC().Format("01-02 15:04")
		}
		row := fmt.Sprintf("%s%s  %-7s  %s", marker, date, item.Kind, sizeLabel(item.Size))
		if w > 57 {
			label := item.Ref
			if item.Source == "restic" {
				label = label[:min(12, len(label))] + "  " + item.Name
			}
			row += "  " + label
		}
		lines = append(lines, row)
	}
	for i, line := range lines {
		lines[i] = strings.TrimRight(fit(clean(line), w), " ")
	}
	return strings.Join(lines, "\n")
}
func (m *model) backupKeys(s string) (tea.Cmd, bool) {
	if m.manager == nil {
		return nil, false
	}
	if s == "s" || s == "S" {
		step := 1
		if s == "S" {
			step = -1
		}
		m.source = (m.source + step + len(sources)) % len(sources)
		return m.open(backups), true
	}
	action := map[string]string{"b": "create", "d": "download", "i": "inspect", "enter": "inspect", "v": "verify", "u": "upload", "R": "restore"}[s]
	if action == "" {
		return nil, false
	}
	k := m.key()
	o := m.cache[k]
	q := ops.BackupRequest{Action: action, Source: sources[m.source]}
	if action != "create" {
		if m.pending.name != "" || o.problem != "" || o.index >= len(o.entries) {
			m.note = "Refresh and select a backup first"
			return nil, true
		}
		b := o.entries[o.index]
		q.Ref = b.Ref
		if action == "download" && (b.Kind == "full" || b.Source == "local") {
			m.note = "Download requires a remote world archive"
			return nil, true
		}
	} else {
		q.Source = "server"
	}
	m.clearRequest()
	m.operation = q
	m.verb = "backup " + action
	m.note = ""
	m.detail = true
	m.input = ""
	if action == "restore" {
		m.mode = typing
		m.offset = 0
		return nil, true
	}
	if action == "inspect" || action == "verify" {
		return m.loadBackups(q), true
	}
	m.reviewBackup()
	return nil, true
}
func (m *model) reviewBackup() {
	plan, e := m.manager.BackupPlan(m.selected().ID, m.operation)
	if e != nil {
		m.note = clean(e.Error())
		return
	}
	m.mode, m.plan, m.offset, m.note = confirmPlayer, plan, 0, ""
}
func (m *model) backupFooter() string {
	hint := "s source  b create"
	o := m.cache[m.key()]
	if o.problem == "" && o.index < len(o.entries) {
		b := o.entries[o.index]
		if b.Kind != "full" {
			if b.Source == "local" {
				hint += "  u upload"
			} else {
				hint += "  d download"
			}
		}
		hint += "  i inspect  v verify  R restore"
	}
	hint += "  r refresh"
	if m.width < 46 {
		return "s b d/u i/v R r · ? help"
	}
	if len(hint) > m.width-1 {
		return "s source · b new · d/u · i/v · R · r · ? help"
	}
	return hint
}

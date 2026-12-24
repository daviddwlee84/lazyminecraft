package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
)

type fakeManager struct {
	calls []ops.BackupRequest
	added bool
}

func (f *fakeManager) BackupPlan(_ string, q ops.BackupRequest) (string, error) {
	return q.Action + " " + q.Ref + " " + q.To, nil
}
func (f *fakeManager) Manage(_ context.Context, _ string, q ops.BackupRequest) (ops.BackupResult, error) {
	f.calls = append(f.calls, q)
	r := ops.BackupResult{Message: "receipt"}
	if q.Action == "catalog" {
		start := 1
		if f.added {
			start = 0
		}
		for i := start; i <= 42; i++ {
			r.Entries = append(r.Entries, ops.Backup{Ref: fmt.Sprintf("%s-%02d", q.Source, i), Source: q.Source, Kind: "archive"})
		}
	}
	return r, nil
}
func TestBackupActions(t *testing.T) {
	m := example(t)
	f := &fakeManager{}
	m.manager = f
	late := press(m, '7')
	m.Update(press(m, 's')())
	m.Update(late())
	if !strings.Contains(m.contents(), "restic-01") {
		t.Fatal(m.contents())
	}
	press(m, 'G')
	if !strings.Contains(m.contents(), "restic-42") || !strings.Contains(m.View().Content, "42/42") {
		t.Fatal(m.contents())
	}
	f.added = true
	m.Update(press(m, 'r')())
	if !strings.Contains(m.contents(), "43/43") {
		t.Fatal(m.contents())
	}
	press(m, 'd')
	if m.mode != confirmPlayer || !strings.Contains(m.contents(), "restic-42") {
		t.Fatal(m.contents())
	}
	press(m, tea.KeyEsc)
	if len(f.calls) != 3 {
		t.Fatal(f.calls)
	}
	press(m, 'R')
	m.Update(tea.PasteMsg{Content: "second"})
	press(m, tea.KeyEnter)
	if !strings.Contains(m.contents(), "second") {
		t.Fatal(m.contents())
	}
	m.Update(press(m, 'y')())
	if f.calls[3].To != "second" || f.calls[3].Ref != "restic-42" || m.mode != adminResult {
		t.Fatal(f.calls)
	}
	m.Update(press(m, tea.KeyEsc)())
	m.Update(press(m, 's')())
	press(m, 'u')
	if !strings.Contains(m.contents(), "upload local-") {
		t.Fatal(m.contents())
	}
	press(m, tea.KeyEsc)
	press(m, 'b')
	if m.mode != confirmPlayer {
		t.Fatal("missing review")
	}
	press(m, tea.KeyEsc)
	for _, w := range []int{28, 44, 60, 72, 80, 120} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 18})
		for _, line := range strings.Split(m.View().Content, "\n") {
			if ansi.StringWidth(line) > w {
				t.Fatal(w, line)
			}
		}
	}
}

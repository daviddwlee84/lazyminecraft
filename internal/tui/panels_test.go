package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/daviddwlee84/lazyminecraft/internal/azure"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
)

func panelExample(t *testing.T) (*model, *[]string) {
	m := example(t)
	var calls []string
	m.load = func(_ context.Context, id, op, arg string) (ops.PanelData, error) {
		calls = append(calls, id+":"+op+":"+arg)
		switch op {
		case "logs":
			return ops.PanelData{Text: strings.Repeat("\x1b[31mhello\x1b[0m\n", 40)}, nil
		case "players":
			return ops.PanelData{Text: "Online   0 / 10"}, nil
		case "cost":
			v := 12.5
			return ops.PanelData{Cost: &azure.CostReport{Currency: "USD", Projected: &v}}, nil
		default:
			return ops.PanelData{Names: []string{"First", "Second"}}, nil
		}
	}
	return m, &calls
}
func TestTabsAndStaleResponses(t *testing.T) {
	m, calls := panelExample(t)
	late := press(m, '2')
	now := press(m, '3')
	m.Update(now())
	m.Update(late())
	if !strings.Contains(m.contents(), "Online") || len(m.cache) != 1 {
		t.Fatal(m.contents())
	}
	m.Update(press(m, '2')())
	if strings.Contains(m.contents(), "\x1b") || m.offset == 0 {
		t.Fatal("not following")
	}
	press(m, ' ')
	if !strings.Contains(m.View().Content, "paused") {
		t.Fatal(m.View().Content)
	}
	m.Update(press(m, 'b')())
	if (*calls)[len(*calls)-1] != "family:logs:backup" {
		t.Fatal(*calls)
	}
	seq := m.pending.seq
	k := m.key()
	m.Update(press(m, '5')())
	if _, cmd := m.Update(tick{seq, k}); cmd != nil {
		t.Fatal("old timer refreshed another tab")
	}
	press(m, 'b')
	m.Update(tea.PasteMsg{Content: "25"})
	press(m, tea.KeyEnter)
	if !strings.Contains(m.contents(), "headroom: USD 12.50") {
		t.Fatal(m.contents())
	}
	m.Update(press(m, '3')())
	if press(m, '5') != nil {
		t.Fatal("cost was not cached")
	}
}
func TestPlayerReview(t *testing.T) {
	m, calls := panelExample(t)
	m.Update(press(m, '4')())
	press(m, 'j')
	press(m, 'd')
	if !strings.Contains(m.contents(), "Second") {
		t.Fatal(m.contents())
	}
	press(m, tea.KeyEsc)
	if len(*calls) != 1 {
		t.Fatal("cancel mutated")
	}
	press(m, 'a')
	for _, c := range "jq5" {
		press(m, c)
	}
	press(m, tea.KeyEnter)
	if m.mode != confirmPlayer || m.input != "jq5" || press(m, tea.KeyEnter) != nil {
		t.Fatal("input escaped form")
	}
	cmd := press(m, 'y')
	if !m.pending.write || press(m, '3') != nil {
		t.Fatal("write not guarded")
	}
	press(m, tea.KeyLeft)
	press(m, 'j')
	if m.selected().ID != "family" {
		t.Fatal("changed target mid-write")
	}
	m.Update(cmd())
	if len(*calls) != 2 || (*calls)[1] != "family:allowlist add:jq5" {
		t.Fatal(*calls)
	}
}
func TestTabBoundsAndClick(t *testing.T) {
	m, _ := panelExample(t)
	m.color = false
	_, cmd := m.Update(tea.MouseClickMsg{X: 14, Y: 0, Button: tea.MouseLeft})
	if cmd == nil || m.page != logs {
		t.Fatal("log click")
	}
	for _, width := range []int{28, 45, 72, 80, 120} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		for i := 1; i <= 4; i++ {
			if c := m.open(i); c != nil {
				m.Update(c())
			}
			for _, line := range strings.Split(m.View().Content, "\n") {
				if ansi.StringWidth(line) > width || strings.Contains(line, "\x1b") {
					t.Fatalf("%d: %s", width, line)
				}
			}
		}
	}
}

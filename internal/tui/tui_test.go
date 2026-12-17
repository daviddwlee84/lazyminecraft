package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func example(t *testing.T) *model {
	t.Helper()
	return newModel(t.Context(), []Server{
		{"family", "bedrock", "cloud", "world", "blob"},
		{"lab", "java", "local", "試玩 🌏", "restic"},
	}, func(_ context.Context, id, name string, dry bool) (string, error) { return id + ": " + name, nil })
}
func press(m *model, c rune) tea.Cmd {
	k := tea.KeyPressMsg{Code: c}
	if c >= 32 && c < 127 {
		k.Text = string(c)
	}
	_, cmd := m.Update(k)
	return cmd
}
func TestStop(t *testing.T) {
	m := example(t)
	press(m, tea.KeyEnter)
	press(m, tea.KeyEnd)
	late := press(m, tea.KeyEnter)
	if !m.pending.preview || m.pending.name != "stop" {
		t.Fatal(m.pending)
	}
	press(m, tea.KeyEsc)
	m.Update(late())
	if m.mode != browse {
		t.Fatal("late preview reopened")
	}
	press(m, tea.KeyEnter)
	press(m, 'G')
	previewCmd := press(m, tea.KeyEnter)
	m.Update(previewCmd())
	if m.mode != review || !strings.Contains(m.contents(), "family: stop") {
		t.Fatal(m.contents())
	}
	if press(m, tea.KeyEnter) != nil {
		t.Fatal("enter must not confirm")
	}
	apply := press(m, 'y')
	if !m.pending.write || m.pending.preview {
		t.Fatal("not applying")
	}
	press(m, 'j')
	press(m, tea.KeyEnter)
	if !m.pending.write || m.mode != browse {
		t.Fatal("accepted second action")
	}
	_, refresh := m.Update(apply())
	m.Update(refresh())
	if m.records["family"].status != "family: status" {
		t.Fatal(m.records)
	}
}
func TestFocusAndFilter(t *testing.T) {
	m := example(t)
	late := m.Init()
	cmd := press(m, 'j')
	m.Update(cmd())
	m.Update(late())
	if m.selected().ID != "lab" || m.records["family"].status != "" {
		t.Fatal(m.records)
	}
	press(m, '/')
	press(m, 'q')
	press(m, 'j')
	press(m, '/')
	m.Update(tea.PasteMsg{Content: "y\n"})
	if m.query != "qj/y" || len(m.rows) > 0 || m.mode != filter {
		t.Fatal(m.query)
	}
	press(m, tea.KeyEsc)
	if m.selected().ID != "lab" {
		t.Fatal("lost selection")
	}
	m.Update(tea.MouseClickMsg{X: 2, Y: 2, Button: tea.MouseLeft})
	if m.selected().ID != "family" {
		t.Fatal("click")
	}
	m.Update(tea.MouseWheelMsg{X: 2, Y: 2, Button: tea.MouseWheelDown})
	if m.selected().ID != "lab" {
		t.Fatal("wheel")
	}
	press(m, 'm')
	if m.View().MouseMode != tea.MouseModeNone {
		t.Fatal("mouse capture")
	}
}
func TestFailClosed(t *testing.T) {
	m := example(t)
	m.act = func(context.Context, string, string, bool) (string, error) { return "", errors.New("unavailable") }
	press(m, tea.KeyEnter)
	press(m, tea.KeyEnd)
	cmd := press(m, tea.KeyEnter)
	m.Update(cmd())
	if press(m, 'y') != nil || !strings.Contains(m.contents(), "unavailable") {
		t.Fatal("failed preview enabled confirmation")
	}
	m.act = func(context.Context, string, string, bool) (string, error) { return strings.Repeat("line\n", 40), nil }
	press(m, tea.KeyEnter)
	press(m, tea.KeyEnd)
	cmd = press(m, tea.KeyEnter)
	m.Update(cmd())
	if press(m, 'y') != nil {
		t.Fatal("confirmed clipped plan")
	}
	press(m, tea.KeyEnd)
	if press(m, 'y') == nil {
		t.Fatal("cannot confirm after reading")
	}
}
func TestRefreshFailureRetainsReceipt(t *testing.T) {
	m := example(t)
	m.records["family"] = record{status: "online", output: "snapshot verified"}
	m.act = func(context.Context, string, string, bool) (string, error) { return "", errors.New("unreachable") }
	m.Update(m.refresh()())
	for _, expected := range []string{"snapshot verified", "stale", "unreachable"} {
		if !strings.Contains(m.contents(), expected) {
			t.Fatal(m.contents())
		}
	}
}

func TestScreens(t *testing.T) {
	for _, w := range []int{1, 28, 60, 72, 80, 130} {
		for _, h := range []int{1, 8, 24} {
			m := example(t)
			m.color = false
			m.index = 1
			m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			for _, screen := range []mode{browse, filter, menu, preview, review, help} {
				m.mode = screen
				v := m.View()
				lines := strings.Split(v.Content, "\n")
				if len(lines) > h || strings.Contains(v.Content, "\033") {
					t.Fatalf("bad view: %q", v.Content)
				}
				for _, line := range lines {
					if ansi.StringWidth(line) > w {
						t.Fatalf("width %d: %q", w, line)
					}
				}
			}
		}
	}
	m := newModel(t.Context(), nil, nil)
	if m.Init() != nil || !strings.Contains(m.contents(), "servers add") {
		t.Fatal("empty guidance")
	}
}

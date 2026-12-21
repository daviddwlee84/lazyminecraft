package tui

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"
)

func TestAdminReview(t *testing.T) {
	for _, tc := range []struct {
		tab, key      rune
		input, action string
	}{{'2', ':', "list", "command"}, {'3', 'o', "Test", "op"}, {'3', 'O', "Test", "deop"}, {'6', 'e', "difficulty=normal", "config set"}} {
		m, calls := panelExample(t)
		m.Update(press(m, tc.tab)())
		press(m, tc.key)
		if m.mode != typing {
			t.Fatalf("not editing %v", tc)
		}
		m.Update(tea.PasteMsg{Content: tc.input})
		press(m, tea.KeyEnter)
		if m.mode != confirmPlayer || !strings.Contains(m.contents(), tc.input) || len(*calls) != 1 {
			t.Fatal(m.contents())
		}
		press(m, tea.KeyEsc)
		if len(*calls) != 1 {
			t.Fatal("sent on cancel")
		}
		press(m, tc.key)
		m.Update(tea.PasteMsg{Content: tc.input})
		press(m, tea.KeyEnter)
		cmd := press(m, 'y')
		if cmd == nil {
			t.Fatal(m.contents())
		}
		m.Update(cmd())
		if m.mode != adminResult || len(*calls) != 2 || (*calls)[1] != "family:"+tc.action+":"+tc.input {
			t.Fatalf("%v %v", tc, *calls)
		}
	}
}

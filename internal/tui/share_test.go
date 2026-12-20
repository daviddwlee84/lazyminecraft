package tui

import (
	"context"
	"github.com/charmbracelet/x/ansi"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
	"strings"
	"testing"
	"time"
)

func TestYank(t *testing.T) {
	m := example(t)
	m.invite = func(context.Context, string) (ops.Invitation, error) {
		return ops.Invitation{Address: "host.example.com", Port: 19132, Edition: "bedrock", Version: "1.0"}, nil
	}
	y := press(m, 'y')()
	if !strings.Contains(y.(invitationReady).text, "Address:") {
		t.Fatal(y)
	}
	short := press(m, 'Y')()
	if short.(invitationReady).text != "host.example.com:19132" {
		t.Fatal(short)
	}
	if _, cmd := m.Update(y); cmd != nil {
		t.Fatal("stale result")
	}
	press(m, 'j')
	if _, cmd := m.Update(short); cmd != nil {
		t.Fatal("wrong server")
	}
}
func TestLogPlainCopy(t *testing.T) {
	m := example(t)
	m.page = logs
	m.color = true
	m.cache[m.key()] = observation{PanelData: ops.PanelData{Text: "[INFO] Player connected: test"}}
	o := m.cache[m.key()]
	o.at = time.Now()
	m.cache[m.key()] = o
	colored := strings.Join(m.lines(), "\n")
	m.color = false
	plain := strings.Join(m.lines(), "\n")
	if !strings.Contains(colored, "\x1b[") || ansi.Strip(colored) != plain || strings.Contains(m.contents(), "\x1b") {
		t.Fatal(colored)
	}
}

package logview

import (
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestColorAndPlain(t *testing.T) {
	for _, s := range []string{"[2026-12-19 12:34:56:123 INFO] Player connected: Alex", "[21:23:12] [Server thread/WARN]: message", "[10:43:35.003][info    ] Full Backup Complete", "ERROR: boom", "[INFO] Player disconnected: Alex"} {
		v := Line(s, true)
		if ansi.Strip(v) != s || !strings.Contains(v, "\x1b[") || Line(s, false) != s {
			t.Fatalf("%q", v)
		}
	}
}
func TestStream(t *testing.T) {
	var b strings.Builder
	w := Writer{Out: &b}
	for _, p := range []string{"\x1b[3", "1mred\x1b[0m\r\n\x1b]52;c;AAAA\a", "OK"} {
		if _, err := w.Write([]byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil || b.String() != "red\nOK" {
		t.Fatalf("%q %v", b.String(), err)
	}
}

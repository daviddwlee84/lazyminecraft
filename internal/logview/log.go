// Package logview styles untrusted game output without replaying terminal escapes.
package logview

import (
	"bytes"
	"io"
	"regexp"
	"strings"
	"unicode"

	lip "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	stamp    = regexp.MustCompile(`^(?:\[?\d{4}-\d\d-\d\d[ T])?\[?\d\d:\d\d:\d\d(?:[:.]\d+)?(?:Z|\])?`)
	severity = regexp.MustCompile(`(?i)\b(ERROR|SEVERE|FATAL|PANIC|WARN(?:ING)?|INFO|DEBUG|TRACE)\b`)
	join     = regexp.MustCompile(`(?i)\b(player (connected|spawned)|joined the game|server started|full backup complete|backed up as)\b`)
	leave    = regexp.MustCompile(`(?i)\b(player disconnected|left the game|stopping server)\b`)
	failed   = regexp.MustCompile(`(?i)\b(failed|exception|fatal|panic)\b`)
	muted    = lip.NewStyle().Foreground(lip.Color("8"))
	info     = lip.NewStyle().Foreground(lip.Color("6"))
	warn     = lip.NewStyle().Foreground(lip.Color("3")).Bold(true)
	bad      = lip.NewStyle().Foreground(lip.Color("1")).Bold(true)
	good     = lip.NewStyle().Foreground(lip.Color("2")).Bold(true)
	gone     = lip.NewStyle().Foreground(lip.Color("5"))
)

func Line(s string, color bool) string {
	s = strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(s))
	if !color || s == "" {
		return s
	}
	prefix := stamp.FindString(s)
	s = s[len(prefix):]
	ts := muted.Render(prefix)
	match := severity.FindStringIndex(s)
	if match != nil && match[0] < 64 {
		level := s[match[0]:match[1]]
		style := info
		switch strings.ToUpper(level) {
		case "ERROR", "SEVERE", "FATAL", "PANIC":
			return ts + bad.Render(s)
		case "WARN", "WARNING":
			return ts + warn.Render(s)
		case "DEBUG", "TRACE":
			style = muted
		}
		ts += s[:match[0]] + style.Render(level)
		s = s[match[1]:]
	}
	switch {
	case failed.MatchString(s):
		return ts + bad.Render(s)
	case join.MatchString(s):
		return ts + good.Render(s)
	case leave.MatchString(s):
		return ts + gone.Render(s)
	}
	return ts + s
}

// Writer handles partial UTF-8, CSI sequences and lines split across docker/ssh reads.
type Writer struct {
	Out     io.Writer
	Color   bool
	pending []byte
}

func (w *Writer) Write(p []byte) (int, error) {
	size := len(p)
	for len(p) > 0 {
		line, rest, ok := bytes.Cut(p, []byte{'\n'})
		w.pending = append(w.pending, line...)
		if !ok {
			if len(w.pending) > 1<<20 {
				return size, w.Flush()
			}
			break
		}
		if _, err := io.WriteString(w.Out, Line(string(w.pending), w.Color)+"\n"); err != nil {
			return 0, err
		}
		w.pending = w.pending[:0]
		p = rest
	}
	return size, nil
}
func (w *Writer) Flush() error {
	if len(w.pending) == 0 {
		return nil
	}
	_, err := io.WriteString(w.Out, Line(string(w.pending), w.Color))
	w.pending = nil
	return err
}

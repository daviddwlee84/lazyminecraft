package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"errors"
	"github.com/daviddwlee84/lazyminecraft/internal/clipboard"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
)

type Invite func(context.Context, string) (ops.Invitation, error)
type sharing struct {
	invite  Invite
	yankSeq int
}
type invitationReady struct {
	seq                int
	id, text, endpoint string
	err                error
}
type copied struct {
	seq      int
	id, note string
}

func (m *model) yank(short bool) tea.Cmd {
	id := m.selected().ID
	if id == "" || m.invite == nil {
		return nil
	}
	m.yankSeq++
	seq, ctx, resolve := m.yankSeq, m.ctx, m.invite
	m.note = "Looking up game address for " + id + " …"
	return func() tea.Msg {
		info, err := resolve(ctx, id)
		text := info.String()
		if short {
			text = info.Endpoint()
		}
		return invitationReady{seq, id, text, info.Endpoint(), err}
	}
}
func (m *model) copyInvitation(x invitationReady) tea.Cmd {
	if x.seq != m.yankSeq || x.id != m.selected().ID {
		return nil
	}
	if x.err != nil {
		m.note = "! " + clean(x.err.Error())
		return nil
	}
	ctx := m.ctx
	return func() tea.Msg {
		err := clipboard.Copy(ctx, x.text)
		note := "Copied · " + x.endpoint
		if errors.Is(err, clipboard.NoDesktop) {
			return tea.Batch(tea.SetClipboard(x.text), func() tea.Msg { return copied{x.seq, x.id, "Sent OSC 52 · " + x.endpoint} })()
		}
		if err != nil {
			note = "Clipboard unavailable · use lazyminecraft info " + x.id
		}
		return copied{x.seq, x.id, note}
	}
}

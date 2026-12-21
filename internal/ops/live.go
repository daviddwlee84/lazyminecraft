package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/daviddwlee84/lazyminecraft/internal/azure"
	"github.com/daviddwlee84/lazyminecraft/internal/host"
)

type Roster struct {
	Online   int      `json:"online"`
	Capacity *int     `json:"capacity"`
	Names    []string `json:"names"`
}

func (r Roster) String() string {
	count := fmt.Sprint(r.Online)
	if r.Capacity != nil {
		count += fmt.Sprintf(" / %d", *r.Capacity)
	}
	names := strings.Join(r.Names, "\n")
	if r.Online == 0 {
		names = "Nobody connected."
	} else if len(r.Names) != r.Online {
		names = "Player names unavailable."
	}
	return "Online   " + count + "\n\n" + names
}
func (o Service) Players(ctx context.Context, id string) (Roster, error) {
	var r Roster
	if _, ok := o.Config.Servers[id]; !ok {
		return r, fmt.Errorf("unknown server %q", id)
	}
	out, e := o.Host(ctx, o.Config, host.Request{ID: id, Action: "players"})
	if e != nil {
		return r, e
	}
	e = json.Unmarshal([]byte(out), &r)
	return r, e
}

var gamertag = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_ ]{0,31}$`)

func ValidPlayer(name string) bool {
	return gamertag.MatchString(name) && name == strings.TrimSpace(name)
}

type PanelData struct {
	Text  string
	Names []string
	Cost  *azure.CostReport
}

// Panel reuses the CLI's host operations. Administrative writes require explicit confirmation by the caller.
func (o Service) Panel(ctx context.Context, id, op, arg string) (PanelData, error) {
	s, ok := o.Config.Servers[id]
	if !ok {
		return PanelData{}, fmt.Errorf("unknown server %q", id)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	switch op {
	case "config show", "config set", "command", "op", "deop":
		text, err := o.Admin(ctx, id, op, arg, false)
		return PanelData{Text: text}, err
	case "players":
		r, e := o.Players(ctx, id)
		return PanelData{Text: r.String()}, e
	case "cost":
		t := o.Config.Hosts[s.Host].Azure
		if t == nil {
			return PanelData{}, fmt.Errorf("no Azure subscription configured for this host")
		}
		r, e := azure.Costs(ctx, *t, nil)
		return PanelData{Cost: &r}, e
	case "logs":
		if arg != "game" && arg != "backup" {
			return PanelData{}, fmt.Errorf("invalid log source")
		}
		text, e := o.Host(ctx, o.Config, host.Request{ID: id, Action: "logs", Service: arg, Lines: 120})
		return PanelData{Text: text}, e
	case "allowlist list", "allowlist add", "allowlist remove":
		if s.Edition != "bedrock" {
			return PanelData{}, fmt.Errorf("live allowlist requires Bedrock")
		}
		if op != "allowlist list" && !ValidPlayer(arg) {
			return PanelData{}, fmt.Errorf("invalid Gamertag")
		}
		out, e := o.Host(ctx, o.Config, host.Request{ID: id, Action: op, Player: arg})
		if e != nil {
			return PanelData{}, e
		}
		var r PanelData
		e = json.Unmarshal([]byte(out), &r.Names)
		return r, e
	}
	return PanelData{}, fmt.Errorf("unsupported panel operation")
}

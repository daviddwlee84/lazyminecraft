package ops

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/daviddwlee84/lazyminecraft/internal/host"
	"github.com/daviddwlee84/lazyminecraft/internal/logview"
)

var javaUser = regexp.MustCompile(`^[a-zA-Z0-9_]{1,16}$`)
var commandName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.:-]*$`)

// AdminPlan normalizes one game-console line or one supported property assignment.
// It is shared by CLI preview, TUI review and dispatch, never evaluated as shell text.
func AdminPlan(edition, action, arg string) (string, string, error) {
	if len(arg) > 1024 || !utf8.ValidString(arg) || strings.IndexFunc(arg, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp, unicode.Cf) }) >= 0 {
		return "", "", fmt.Errorf("use one printable line of at most 1024 bytes")
	}
	arg = strings.TrimSpace(arg)
	switch action {
	case "config show":
		return "", "Read selected server.properties values (not live state)", nil
	case "config set":
		k, v, ok := strings.Cut(arg, "=")
		if !ok || v == "" {
			return "", "", fmt.Errorf("use key=value")
		}
		number := func(low, high int) bool {
			n, e := strconv.Atoi(v)
			return e == nil && v == strconv.Itoa(n) && n >= low && n <= high
		}
		boolean := v == "true" || v == "false"
		valid := false
		switch k {
		case "difficulty":
			valid = v == "peaceful" || v == "easy" || v == "normal" || v == "hard"
		case "gamemode":
			valid = v == "survival" || v == "creative" || v == "adventure"
		case "force-gamemode":
			valid = boolean
		case "max-players":
			valid = number(1, 1000)
		case "player-idle-timeout":
			valid = number(0, 1440)
		case "view-distance":
			valid = number(5, 32)
		case "tick-distance":
			valid = edition == "bedrock" && number(4, 12)
		case "allow-cheats":
			valid = edition == "bedrock" && boolean
		case "simulation-distance":
			valid = edition == "java" && number(3, 32)
		}
		if !valid {
			return "", "", fmt.Errorf("unsupported %s setting or invalid value: %s", edition, k)
		}
		note := "Write server.properties; restart required. No automatic restart."
		if arg == "allow-cheats=true" || arg == "gamemode=creative" && edition == "bedrock" {
			note += " WARNING: achievements may be permanently disabled for this world."
		}
		return arg, note, nil
	case "op", "deop":
		if !ValidPlayer(arg) || (edition == "java" && !javaUser.MatchString(arg)) {
			return "", "", fmt.Errorf("enter a single player name, not a selector")
		}
		if edition == "bedrock" {
			arg = `"` + arg + `"`
		}
		return action + " " + arg, "Change one player's operator privileges now. Have the player join first.", nil
	case "command":
		arg = strings.TrimSpace(strings.TrimPrefix(arg, "/"))
		fields := strings.Fields(arg)
		if len(fields) == 0 || !commandName.MatchString(fields[0]) {
			return "", "", fmt.Errorf("enter a game command, for example list")
		}
		name := strings.ToLower(fields[0])
		if i := strings.LastIndex(name, ":"); i >= 0 {
			name = name[i+1:]
		}
		switch name {
		case "op", "deop":
			return AdminPlan(edition, name, strings.Trim(strings.TrimSpace(arg[len(fields[0]):]), `"`))
		case "stop", "restart", "save", "save-off", "save-on", "save-all":
			return "", "", fmt.Errorf("use managed lifecycle and backup operations instead")
		}
		return arg, "Run as the server console. Changes may persist; no undo.", nil
	}
	return "", "", fmt.Errorf("invalid admin action")
}
func (o Service) Admin(ctx context.Context, id, action, arg string, dry bool) (string, error) {
	s, ok := o.Config.Servers[id]
	if !ok {
		return "", fmt.Errorf("unknown server %q", id)
	}
	line, note, err := AdminPlan(s.Edition, action, arg)
	if err != nil {
		return "", err
	}
	if dry {
		return fmt.Sprintf("%s (%s, world %s) · %s\n%s\n%s", id, s.Edition, s.World, action, line, note), nil
	}
	if action == "op" || action == "deop" {
		action = "command"
	}
	out, err := o.Host(ctx, o.Config, host.Request{ID: id, Action: action, Admin: line})
	if err != nil {
		return "", err
	}
	lines := strings.Split(out, "\n")
	for i, v := range lines {
		lines[i] = logview.Line(v, false)
	}
	return strings.Join(lines, "\n"), nil
}

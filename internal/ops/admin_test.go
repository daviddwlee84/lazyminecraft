package ops

import (
	"context"
	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/host"
	"strings"
	"testing"
)

func TestAdmin(t *testing.T) {
	for _, a := range []struct{ verb, arg string }{{"op", "@a"}, {"command", "op @a"}, {"command", "stop"}, {"command", "list\nstop"}, {"command", "--help"}, {"config set", "online-mode=false"}, {"config set", "max-players=-1"}, {"config set", "tick-distance=13"}} {
		if _, _, err := AdminPlan("bedrock", a.verb, a.arg); err == nil {
			t.Error(a)
		}
	}
	o := New(config.Config{Servers: map[string]config.Server{"lab": {Edition: "bedrock"}}})
	calls := 0
	o.Host = func(_ context.Context, _ config.Config, r host.Request) (string, error) {
		calls++
		if r.Action != "command" || r.Admin != `op "Test Player"` {
			t.Fatal(r)
		}
		return "ok", nil
	}
	if note, e := o.Admin(t.Context(), "lab", "config set", "allow-cheats=true", true); e != nil || calls != 0 || !strings.Contains(note, "achievements") {
		t.Fatal(note, e)
	}
	if _, e := o.Admin(t.Context(), "lab", "op", "Test Player", false); e != nil || calls != 1 {
		t.Fatal(e)
	}
	if line, _, e := AdminPlan("java", "command", "/say hello world"); e != nil || line != "say hello world" {
		t.Fatal(line, e)
	}
}

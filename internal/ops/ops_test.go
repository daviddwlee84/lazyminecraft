package ops

import (
	"context"
	"errors"
	"github.com/daviddwlee84/lazyminecraft/internal/azure"
	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/host"
	"strings"
	"testing"
)

func TestDeallocationBarrier(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := context.Background()
	o := New(config.Config{Servers: map[string]config.Server{"family": {Host: "az"}}, Hosts: map[string]config.Host{"az": {Azure: &azure.Target{}}}})
	for _, tc := range []struct {
		receipt, state        string
		fail, called, success bool
	}{
		{"", "", true, false, false}, {"deadbeef", "", false, false, false}, {strings.Repeat("a", 64), "PowerState/stopped", false, true, false}, {strings.Repeat("a", 64), "PowerState/deallocated", false, true, true}} {
		var called bool
		o.Host = func(context.Context, config.Config, host.Request) (string, error) {
			if tc.fail {
				return "", errors.New("backup failed")
			}
			return tc.receipt, nil
		}
		o.Deallocate = func(context.Context, azure.Target) error { called = true; return nil }
		o.Power = func(context.Context, azure.Target) (string, error) { return tc.state, nil }
		if _, err := o.Run(ctx, "family", "stop", false); (err == nil) != tc.success || called != tc.called {
			t.Fatalf("%+v: %v, called=%v", tc, err, called)
		}
	}
}
func TestPreflightBlocksShutdown(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	o := New(config.Config{Servers: map[string]config.Server{"a": {}, "b": {Accept: true}}})
	o.To = "b"
	calls := 0
	o.Host = func(_ context.Context, _ config.Config, r host.Request) (string, error) {
		calls++
		if r.Action != "preflight" || r.ID != "b" {
			t.Fatal(r)
		}
		return "", errors.New("occupied")
	}
	if _, err := o.Run(context.Background(), "a", "migrate", true); err != nil || calls != 0 {
		t.Fatal(err)
	}
	if _, err := o.Run(context.Background(), "a", "migrate", false); err == nil || calls != 1 {
		t.Fatal(err)
	}
}

package cli

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestLive(t *testing.T) {
	for _, tc := range []struct {
		args []string
		ok   bool
	}{
		{[]string{"logs", "family", "--tail", "-1", "--dry-run"}, false},
		{[]string{"logs", "family", "--follow", "--json"}, false},
		{[]string{"logs", "family", "--dry-run"}, true},
		{[]string{"allowlist", "add", "family", "New Player"}, false},
		{[]string{"allowlist", "remove", "family", "Bad\nName", "--dry-run"}, false},
		{[]string{"allowlist", "add", "family", "New Player", "--dry-run"}, true},
	} {
		cmd := Root()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(append([]string{"--config", "../../examples/config.toml"}, tc.args...))
		err := cmd.Execute()
		if (err == nil) != tc.ok || (tc.ok && !json.Valid(out.Bytes())) {
			t.Fatalf("%v: %v %s", tc.args, err, out.String())
		}
	}
}

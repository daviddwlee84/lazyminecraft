package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShare(t *testing.T) {
	d := t.TempDir()
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("WAYLAND_DISPLAY", "fake")
	t.Setenv("PATH", d)
	path := filepath.Join(d, "invite")
	t.Setenv("DEST", path)
	for _, cmd := range []string{"wl-copy", "pbcopy"} {
		if e := os.WriteFile(filepath.Join(d, cmd), []byte("#!/bin/sh\n/bin/cat > \"$DEST\"\n"), 0700); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.WriteFile(filepath.Join(d, "az"), []byte(`#!/bin/sh
printf '%s' '{"ipAddress":"203.0.113.1","dnsSettings":{"fqdn":"play.example.org"}}'
`), 0700); e != nil {
		t.Fatal(e)
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := Root()
		var b bytes.Buffer
		cmd.SetOut(&b)
		cmd.SetArgs(append([]string{"--config", "../../examples/config.toml"}, args...))
		if e := cmd.Execute(); e != nil {
			t.Fatal(e)
		}
		return strings.TrimSpace(b.String())
	}
	info := run("info", "family")
	if info != "Minecraft Bedrock Edition 1.26.71.1\nAddress: play.example.org\nPort: 19132" {
		t.Fatal(info)
	}
	if s := run("yank", "family", "--dry-run"); s != info {
		t.Fatal(s)
	}
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("preview touched clipboard")
	}
	if s := run("yank", "family", "-e"); s != "play.example.org:19132" {
		t.Fatal(s)
	}
	if b, _ := os.ReadFile(path); string(b) != "play.example.org:19132" {
		t.Fatal(string(b))
	}
	if s := run("info", "family", "--json"); strings.Contains(s, "mc-cloud") || strings.Contains(s, "subscription") || strings.Contains(s, "/home/") {
		t.Fatal(s)
	}
}

package cli

import (
	"bytes"
	"encoding/json"
	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"os"
	"testing"
)

func TestRegistry(t *testing.T) {
	d := t.TempDir()
	p := d + "/custom.toml"
	t.Setenv("LAZYMINECRAFT_CONFIG", d+"/env.toml")
	t.Setenv("XDG_CONFIG_HOME", d)
	t.Setenv("XDG_STATE_HOME", d+"/state")
	run := func(args ...string) string {
		t.Helper()
		cmd := Root()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(append([]string{"--config", p, "--json"}, args...))
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if !json.Valid(out.Bytes()) {
			t.Fatal(out.String())
		}
		return out.String()
	}
	add := []string{"servers", "add", "family", "--edition", "java", "--version", "1.21.4", "--dir", d + "/game", "--accept-eula", "--players", "Steve"}
	run(append(add, "--dry-run")...)
	if files, _ := os.ReadDir(d); len(files) > 0 {
		t.Fatal("preview wrote files")
	}
	run(append(add, "--yes")...)
	run("deploy", "family", "--dry-run")
	run("servers", "list")
	if files, _ := os.ReadDir(d); len(files) != 1 || files[0].Name() != "custom.toml" {
		t.Fatal(files)
	}
	if config.Path("") != d+"/env.toml" {
		t.Fatal("env")
	}
	t.Setenv("LAZYMINECRAFT_CONFIG", "")
	if config.Path("") != d+"/lazyminecraft/config.toml" {
		t.Fatal("xdg")
	}
}

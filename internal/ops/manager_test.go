package ops

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/host"
)

const sampleName = "world.20260102-030405.mcworld"

func setupManager(t *testing.T) Service {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LAZYMINECRAFT_RELEASE_REPO", "")
	s := config.Server{World: "world", Edition: "bedrock", Accept: true, Version: "1.26.71.1", Host: "local", Dir: "/srv/source"}
	dest := s
	dest.Dir = "/srv/empty"
	return New(config.Config{Servers: map[string]config.Server{"src": s, "new": dest}})
}
func save(t *testing.T, dir string) {
	t.Helper()
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	f, e := os.Create(filepath.Join(dir, sampleName))
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	for _, p := range []string{"level.dat", "db/CURRENT"} {
		w, e := z.Create(p)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte("sample")); e != nil {
			t.Fatal(e)
		}
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
}
func TestLocalIdentity(t *testing.T) {
	o := setupManager(t)
	dir, _ := backupDir("src")
	save(t, dir)
	save(t, filepath.Join(dir, "copy"))
	if e := os.Symlink(dir, filepath.Join(dir, "symlink")); e != nil {
		t.Fatal(e)
	}
	items, e := o.Catalog(t.Context(), "src", "local")
	if e != nil || len(items) != 2 || items[0].Ref == items[1].Ref {
		t.Fatalf("%+v %v", items, e)
	}
	q := BackupRequest{Action: "verify", Source: "local", Ref: sampleName}
	if _, e = o.Manage(t.Context(), "src", q); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(strings.Repeat("0", 64)+"  "+sampleName), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = o.Manage(t.Context(), "src", q); e == nil || !strings.Contains(e.Error(), "mismatch") {
		t.Fatal(e)
	}
	q.Ref = "../" + sampleName
	if _, e = o.Manage(t.Context(), "src", q); e == nil {
		t.Fatal("bad ref")
	}
	q.Ref = "copy/" + sampleName
	q.Action = "restore"
	q.To = "src"
	if _, e = o.Manage(t.Context(), "src", q); e == nil {
		t.Fatal("restore onto source")
	}
	q.To = "new"
	calls := 0
	o.Host = func(_ context.Context, _ config.Config, r host.Request) (string, error) {
		calls++
		if !r.RequireNew || r.ID != "new" || r.Action != "import" || r.WorldPath == "" {
			t.Fatal(r)
		}
		return "private boot", nil
	}
	if _, e = o.Manage(t.Context(), "src", q); e != nil || calls != 1 {
		t.Fatal(e, calls)
	}
}
func TestCatalogScope(t *testing.T) {
	o := setupManager(t)
	snap := strings.Repeat("a", 64)
	calls := 0
	o.Host = func(_ context.Context, _ config.Config, r host.Request) (string, error) {
		calls++
		switch r.Action {
		case "backup list":
			return fmt.Sprintf(`[{"id":%q,"tags":["src","full"]},{"id":%q,"tags":["other","archive"]}]`, snap, strings.Repeat("c", 64)), nil
		case "backup catalog":
			return `[{"name":"other.20261010-123456.mcworld"}]`, nil
		case "restore":
			if !r.RequireNew || r.ID != "new" || r.Snapshot != snap || r.From != "src" {
				t.Fatal(r)
			}
			return "ok", nil
		}
		t.Fatal(r)
		return "", nil
	}
	q := BackupRequest{Action: "restore", Source: "restic", Ref: snap, To: "new", Preview: true}
	if _, err := o.Manage(t.Context(), "src", q); err != nil || calls != 0 {
		t.Fatal(err, calls)
	}
	q.Preview = false
	if _, err := o.Manage(t.Context(), "src", q); err != nil || calls != 2 {
		t.Fatal(err, calls)
	}
	q.Action = "download"
	if _, err := o.Manage(t.Context(), "src", q); err == nil {
		t.Fatal("downloaded full snapshot")
	}
	q.Source = "server"
	q.Ref = sampleName
	if _, err := o.Manage(t.Context(), "src", q); err == nil {
		t.Fatal("rotated archive")
	}
	q.Action = "upload"
	q.Source = "local"
	if _, err := o.BackupPlan("src", q); err == nil {
		t.Fatal("implicit repo")
	}
	t.Setenv("LAZYMINECRAFT_RELEASE_REPO", "example/private")
	plan, e := o.BackupPlan("src", q)
	if e != nil || !strings.Contains(plan, "example/private @ world-20260102-030405Z") {
		t.Fatal(plan, e)
	}
}

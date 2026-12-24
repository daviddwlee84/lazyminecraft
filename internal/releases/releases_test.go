package releases

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testRepo = "example/worlds"
const testTag = "testworld-20260102-030405Z"
const testName = "testworld.20260102-030405.mcworld"

// Replace gh on PATH. Tests never use a real account, token, or network.
func mockGH(t *testing.T) (string, Asset) {
	t.Helper()
	d := t.TempDir()
	a := Asset{Tag: testTag, Name: testName, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("world"))), Size: 5}
	sums := a.SHA256 + "  " + testName
	t.Setenv("SUMS", sums)
	t.Setenv("D", d)
	t.Setenv("MODE", "")
	t.Setenv("META", fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":%q,"state":"uploaded","size":5,"created_at":"2026-01-02T03:04:05Z","digest":"sha256:%s"},{"name":"SHA256SUMS","state":"uploaded","size":98,"digest":"sha256:%x"}]}`, a.Tag, a.Name, a.SHA256, sha256.Sum256([]byte(sums+"\n"))))
	script := `#!/bin/sh
set -eu
case "$1 $2" in
 'repo view')
   [ "$3" = 'github.com/example/worlds' ]
   if [ "$MODE" = error ]; then printf 'PRIVATE-URL' >&2; exit 1; fi
   if [ "$MODE" = public ] || { [ "$MODE" = changed ] && [ -f "$D/checked" ]; }; then
     printf '{"nameWithOwner":"example/worlds","visibility":"PUBLIC"}'
   else
     printf '{"nameWithOwner":"example/worlds","visibility":"PRIVATE"}'
   fi
   : > "$D/checked" ;;
 'api --hostname')
   [ "$3" = github.com ]
   case "$*" in
    *'/git/matching-refs/tags/'*)
      if [ "$MODE" = duplicate ]; then printf '[{"ref":"refs/tags/testworld-20260102-030405Z"}]'; else printf '[]'; fi ;;
    *'/releases/tags/'*) printf '%s' "$META" ;;
    *'--paginate --slurp repos/example/worlds/releases?'*)
      if [ "$MODE" = listing ]; then printf '[[{"tag_name":"draft","draft":true}],[%s]]' "$META"; else printf '[[]]'; fi ;;
    *) exit 2;;
   esac ;;
 'release download')
   [ "$5" = github.com/example/worlds ]
   if [ "$MODE" = corrupt ]; then printf wrong; else printf world; fi > "$9/$7" ;;
 'release create')
   [ "$5" = github.com/example/worlds ] && [ "$6" = --latest=false ] || exit 3
   [ "$(/bin/cat "${11}")" = world ]
   [ "$(/bin/cat "${12}")" = "$SUMS" ]
   : > "$D/created" ;;
 *) exit 9 ;;
esac
`
	if err := os.WriteFile(filepath.Join(d, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d)
	return d, a
}

func TestListFetch(t *testing.T) {
	_, a := mockGH(t)
	t.Setenv("MODE", "listing")
	got, err := List(t.Context(), testRepo)
	if err != nil || len(got) != 1 || got[0].SHA256 != a.SHA256 || got[0].Created.IsZero() {
		t.Fatal(got, err)
	}
	d := t.TempDir()
	p, err := Fetch(t.Context(), testRepo, got[0], d)
	if err != nil || p != filepath.Join(d, a.Name) {
		t.Fatal(p, err)
	}
	if _, err = Fetch(t.Context(), testRepo, a, d); err == nil {
		t.Fatal("overwrote download")
	}
	t.Setenv("MODE", "corrupt")
	empty := t.TempDir()
	if _, err = Fetch(t.Context(), testRepo, a, empty); err == nil {
		t.Fatal("accepted corrupt content")
	}
	if files, err := os.ReadDir(empty); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	a.SHA256 = ""
	if _, err = Fetch(t.Context(), testRepo, a, t.TempDir()); err == nil {
		t.Fatal("accepted missing digest")
	}
}
func TestPublish(t *testing.T) {
	for _, mode := range []string{"public", "error", "changed", "listing", "duplicate", ""} {
		t.Run("mode-"+mode, func(t *testing.T) {
			d, a := mockGH(t)
			t.Setenv("MODE", mode)
			p := filepath.Join(d, a.Name)
			if err := os.WriteFile(p, []byte("world"), 0600); err != nil {
				t.Fatal(err)
			}
			url, err := Publish(t.Context(), testRepo, a.Tag, p, a.SHA256)
			_, created := os.Stat(filepath.Join(d, "created"))
			if mode == "" {
				if err != nil || created != nil || !strings.HasSuffix(url, a.Tag) {
					t.Fatal(url, err, created)
				}
				return
			}
			if err == nil || !os.IsNotExist(created) || strings.Contains(err.Error(), "PRIVATE-URL") {
				t.Fatal("expected safe refusal", mode, err, created)
			}
		})
	}
}
func TestUnsafeReferences(t *testing.T) {
	for _, repo := range []string{"", "/worlds", "other.example/o/r", "owner/../r", "-R/anything", "a/b?private", "a/b.git"} {
		if Validate(repo) == nil {
			t.Error(repo)
		}
	}
	for _, s := range []string{"../data", "-v", "foo*.zip", "a/other.zip", "n\n", "a.lock"} {
		if safe(s) {
			t.Error(s)
		}
	}
}

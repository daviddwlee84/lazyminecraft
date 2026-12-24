package ops

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"

	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/host"
)

func TestDownload(t *testing.T) {
	for _, edition := range []string{"bedrock", "java"} {
		t.Run(edition, func(t *testing.T) {
			var b bytes.Buffer
			z := zip.NewWriter(&b)
			paths := []string{"level.dat", "db/CURRENT"}
			name := "world.20260101-010203.mcworld"
			if edition == "java" {
				paths = []string{"world/level.dat", "world/region/r.0.0.mca"}
				name = "world.20260101-010203.zip"
			}
			for _, p := range paths {
				w, e := z.Create(p)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = w.Write([]byte("sample")); e != nil {
					t.Fatal(e)
				}
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			o := New(config.Config{Servers: map[string]config.Server{"lab": {Edition: edition, World: "world"}}})
			dir := t.TempDir()
			calls := 0
			data := b.Bytes()
			hash := sha256.Sum256(data)
			o.Host = func(_ context.Context, _ config.Config, r host.Request) (string, error) {
				calls++
				if r.Action == "backup fresh" {
					return fmt.Sprintf(`{"name":%q,"sha256":"%x","size":%d}`, name, hash, len(data)), nil
				}
				if r.Archive != name || r.Action != "backup stream" {
					t.Fatal(r)
				}
				_, err := r.Stream.Write(data)
				return "", err
			}
			if _, err := o.Download(t.Context(), "lab", dir, true, true); err != nil || calls != 0 {
				t.Fatal(err, calls)
			}
			data = []byte("truncated")
			if _, err := o.Download(t.Context(), "lab", dir, true, false); err == nil {
				t.Fatal("accepted corrupt transfer")
			}
			hash = sha256.Sum256(data)
			if _, err := o.Download(t.Context(), "lab", dir, true, false); err == nil {
				t.Fatal("accepted malformed zip")
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal(err, files)
			}
			data = b.Bytes()
			hash = sha256.Sum256(data)
			r, err := o.Download(t.Context(), "lab", dir, true, false)
			if err != nil {
				t.Fatal(err)
			}
			if _, e := o.Download(t.Context(), "lab", dir, true, false); e == nil {
				t.Fatal("overwrote existing file")
			}
			if out, e := os.ReadFile(r.Path); e != nil || !bytes.Equal(out, data) {
				t.Fatal("archive lost")
			}
		})
	}
}

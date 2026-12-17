package world

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func makeZip(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range files {
		header := &zip.FileHeader{Name: name}
		if data == "link" {
			header.SetMode(os.ModeSymlink | 0777)
		}
		f, err := w.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "copy.mcworld")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestIPadAndMultiWorld(t *testing.T) {
	var level bytes.Buffer
	level.WriteString("\x09\x15\x00lastOpenedWithVersion\x03")
	for _, v := range []uint32{5, 1, 26, 40, 0, 0} {
		if err := binary.Write(&level, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, prefix := range []string{"", "worlds/a-123=/"} {
		files := map[string]string{prefix + "level.dat": level.String(), prefix + "levelname.txt": "Ha\x1bppy\n", prefix + "db/000001.ldb": "abc"}
		if prefix != "" {
			files["worlds/b/level.dat"] = "java"
			files["worlds/b/region/r.0.0.mca"] = "data"
		}
		src := makeZip(t, files)
		b, err := Prepare(t.Context(), src)
		if err != nil {
			t.Fatal(err)
		}
		if prefix != "" {
			if _, err := b.Select(0, "bedrock", "1.26.40"); err == nil {
				t.Fatal("implicit choice of multiple worlds")
			}
		}
		c, err := b.Select(1, "bedrock", "1.26.40.1")
		if err != nil {
			t.Fatal(err)
		}
		if c.Name != "Happy" || c.Version != "1.26.40" || c.Bytes == 0 || !filepath.IsAbs(c.Root) {
			t.Fatalf("bad inspection: %+v", c)
		}
		if _, err = b.Select(1, "bedrock", "1.21.50"); err == nil {
			t.Fatal("downgrade")
		}
		if _, err = b.Select(1, "java", "1.26.40"); err == nil {
			t.Fatal("wrong edition")
		}
		if err = b.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(c.Root); !os.IsNotExist(err) {
			t.Fatal("copy not removed")
		}
		if _, err := os.Stat(src); err != nil {
			t.Fatal("source altered")
		}
	}
}

func TestReject(t *testing.T) {
	for _, name := range []string{"../escape", "/absolute", "a/../../escape", "db\\escape", "db/./file", "file\nname", "scripts/file", "file.js", "data/a.mcfunction", ".git/info", "x.jar", "link"} {
		data := "test"
		if name == "link" {
			data = "link"
		}
		src := makeZip(t, map[string]string{"level.dat": "data", "db/ok": "data", name: data})
		if b, err := Prepare(t.Context(), src); err == nil {
			b.Close()
			t.Errorf("accepted %q", name)
		}
	}
	src := makeZip(t, map[string]string{"level.dat": "data", "db/ok": "data"})
	bad, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	bad[bytes.Index(bad, []byte("data"))] = 'z'
	if err := os.WriteFile(src, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if b, err := Prepare(t.Context(), src); err == nil {
		b.Close()
		t.Error("bad CRC accepted")
	}
	if err := os.Truncate(src, 15); err != nil {
		t.Fatal(err)
	}
	if b, err := Prepare(t.Context(), src); err == nil {
		b.Close()
		t.Error("accepted corrupted archive")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Prepare(ctx, src); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestDirectoryAndSplitZip(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{"region", "DIM-1", "playerdata"} {
		if err := os.Mkdir(filepath.Join(dir, path), 0700); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	gzipper := gzip.NewWriter(&buf)
	gzipper.Write([]byte("\x0a\x00\x07Version\x08\x00\x04Name\x00\x061.17.1"))
	gzipper.Close()
	data := make([]byte, 150000)
	rand.New(rand.NewSource(1)).Read(data)
	for name, data := range map[string][]byte{"level.dat": buf.Bytes(), "playerdata/sample.dat": {1}, "region/r.0.0.mca": data[:50000], "region/r.0.1.mca": data[50000:100000], "region/r.0.2.mca": data[100000:]} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(src string) {
		b, err := Prepare(t.Context(), src)
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		c, err := b.Select(0, "java", "1.17.1")
		if err != nil {
			t.Fatal(err)
		}
		if c.Version != "1.17.1" || c.PlayerFiles != 1 || len(c.Dimensions) != 1 {
			t.Fatalf("bad Java preview: %+v", c)
		}
	}
	check(dir)
	if _, err := exec.LookPath("zip"); err != nil {
		t.Skip("requires Info-ZIP")
	}
	src := filepath.Join(t.TempDir(), "save.zip")
	cmd := exec.Command("zip", "-q", "-0", "-r", "-s", "64k", src, ".")
	cmd.Dir = dir
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("zip: %s %v", output, err)
	}
	check(src)
	if err := os.Remove(strings.TrimSuffix(src, ".zip") + ".z02"); err != nil {
		t.Fatal(err)
	}
	if b, err := Prepare(t.Context(), src); err == nil {
		b.Close()
		t.Error("accepted incomplete archive")
	}
}

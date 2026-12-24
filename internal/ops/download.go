package ops

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/daviddwlee84/lazyminecraft/internal/host"
)

// Download targets a coordinated host archive, not a restic host snapshot.
type Download struct {
	Path    string `json:"path"`
	Digest  string `json:"sha256,omitempty"`
	Size    int64  `json:"bytes,omitempty"`
	Fresh   bool   `json:"fresh"`
	Preview bool   `json:"preview"`
}

func (o Service) Download(ctx context.Context, id, dir string, fresh, preview bool) (Download, error) {
	return o.serverDownload(ctx, id, dir, "", fresh, preview)
}

func (o Service) serverDownload(ctx context.Context, id, dir, name string, fresh, preview bool) (Download, error) {
	var result Download
	s, ok := o.Config.Servers[id]
	if !ok {
		return result, fmt.Errorf("unknown server %q", id)
	}
	if dir == "" {
		home, e := os.UserHomeDir()
		if e != nil {
			return result, e
		}
		dir = filepath.Join(home, "Downloads", "lazyminecraft", id)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return result, err
	}
	result = Download{Path: dir, Fresh: fresh, Preview: preview}
	if preview {
		return result, nil
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return result, err
	}
	tmp, err := os.CreateTemp(dir, ".lmc-*.partial")
	if err != nil {
		return result, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	request := host.Request{ID: id, Action: "backup latest"}
	if name != "" {
		request.Action = "backup named"
		request.Archive = name
	} else if fresh {
		request.Action = "backup fresh"
	}
	raw, err := o.Host(ctx, o.Config, request)
	if err != nil {
		return result, err
	}
	var meta struct {
		Name, SHA256 string
		Size         int64
	}
	if err = json.Unmarshal([]byte(raw), &meta); err != nil {
		return result, err
	}
	ext := ".zip"
	if s.Edition == "bedrock" {
		ext = ".mcworld"
	}
	pattern := `^` + regexp.QuoteMeta(s.World) + `\.[0-9]{8}-[0-9]{6}` + regexp.QuoteMeta(ext) + `$`
	if (name != "" && meta.Name != name) || !regexp.MustCompile(pattern).MatchString(meta.Name) || meta.Size <= 0 || meta.Size > 32<<30 {
		return result, fmt.Errorf("invalid world archive name or size")
	}
	dest := filepath.Join(dir, meta.Name)
	if _, e := os.Lstat(dest); !os.IsNotExist(e) {
		if e != nil {
			return result, e
		}
		return result, fmt.Errorf("destination already exists: %s", dest)
	}
	hash := sha256.New()
	request.Action = "backup stream"
	request.Archive = meta.Name
	request.Stream = io.MultiWriter(tmp, hash)
	if _, err = o.Host(ctx, o.Config, request); err != nil {
		return result, err
	}
	n, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return result, err
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if n != meta.Size || digest != meta.SHA256 {
		return result, fmt.Errorf("archive size or SHA-256 mismatch")
	}
	if err = verifyWorld(ctx, tmp, n, s.Edition); err != nil {
		return result, err
	}
	if err = tmp.Sync(); err != nil {
		return result, err
	}
	if err = tmp.Close(); err != nil {
		return result, err
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	// Same-directory hard link is atomic and, unlike Rename, never replaces a file.
	if err = os.Link(tmp.Name(), dest); err != nil {
		return result, err
	}
	result.Path, result.Size, result.Digest = dest, n, digest
	return result, nil
}

func verifyWorld(ctx context.Context, r io.ReaderAt, n int64, edition string) error {
	z, err := zip.NewReader(r, n)
	if err != nil {
		return err
	}
	var level, data bool
	var remaining uint64 = 32 << 30
	for _, f := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.UncompressedSize64 > remaining || !filepath.IsLocal(f.Name) || strings.Contains(f.Name, `\`) || (!f.Mode().IsRegular() && !f.Mode().IsDir()) {
			return fmt.Errorf("invalid archive entry")
		}
		remaining -= f.UncompressedSize64
		if f.FileInfo().IsDir() {
			continue
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		_, err = io.Copy(io.Discard, src)
		src.Close()
		if err != nil {
			return err
		}
		if f.UncompressedSize64 == 0 {
			continue
		}
		if edition == "bedrock" {
			level = level || f.Name == "level.dat"
			data = data || f.Name == "db/CURRENT"
		} else {
			level = level || filepath.Base(f.Name) == "level.dat"
			data = data || strings.Contains("/"+f.Name, "/region/")
		}
	}
	if !level || !data {
		return fmt.Errorf("missing %s world data in archive", edition)
	}
	return nil
}

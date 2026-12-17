// Package world stages untrusted world copies without touching a live server.
package world

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const maxBytes int64 = 32 << 30
const maxEntries = 200000

type Bundle struct {
	Worlds []Candidate
	dir    string
}

// Close removes the private copy, never the source.
func (b *Bundle) Close() error {
	if b.dir == "" {
		return nil
	}
	return os.RemoveAll(b.dir)
}

func Prepare(ctx context.Context, source string) (*Bundle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tmp, err := filepath.Abs(os.TempDir())
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(tmp, "lazyminecraft-")
	if err != nil {
		return nil, err
	}
	b := &Bundle{dir: dir}
	if err = b.prepare(ctx, source); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}

func (b *Bundle) prepare(ctx context.Context, source string) error {
	if strings.HasPrefix(source, "gh:") {
		var err error
		source, err = download(ctx, b.dir, source)
		if err != nil {
			return err
		}
	}
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	target := filepath.Join(b.dir, "worlds")
	if err = os.Mkdir(target, 0700); err != nil {
		return err
	}
	s := stage{ctx: ctx, target: target, remaining: maxBytes}
	switch {
	case info.IsDir():
		root, err := os.OpenRoot(source)
		if err != nil {
			return err
		}
		defer root.Close()
		err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if name == "." {
				return nil
			}
			if entry.IsDir() && entry.Name() == filepath.Base(b.dir) {
				return errors.New("source contains the staging directory; choose a narrower source")
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			return s.add(name, info, func() (io.ReadCloser, error) { return root.Open(name) })
		})
		if err != nil {
			return err
		}
	case info.Mode().IsRegular() && archiveName(source):
		archive, err := joinParts(ctx, b.dir, source)
		if err != nil {
			return err
		}
		reader, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer reader.Close()
		if len(reader.File) > maxEntries {
			return errors.New("too many ZIP entries")
		}
		for _, file := range reader.File {
			if err := s.add(strings.TrimSuffix(file.Name, "/"), file.FileInfo(), file.Open); err != nil {
				return err
			}
		}
	default:
		return errors.New("choose a stopped world copy, ZIP or .mcworld (not a link)")
	}
	return b.discover(ctx, target, filepath.Base(filepath.Clean(source)))
}

type stage struct {
	ctx       context.Context
	target    string
	count     int
	remaining int64
}

func (s *stage) add(name string, info fs.FileInfo, open func() (io.ReadCloser, error)) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	s.count++
	if s.count > maxEntries || strings.Count(name, "/") > 40 || !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return fmt.Errorf("invalid path or entry limit exceeded: %q", name)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return fmt.Errorf("links and special files are not accepted: %q", name)
	}
	if strings.HasPrefix(name, "__MACOSX/") || filepath.Base(name) == ".DS_Store" || strings.HasPrefix(filepath.Base(name), "._") {
		return nil
	}
	dest := filepath.Join(s.target, name)
	if info.IsDir() {
		return os.MkdirAll(dest, 0700)
	}
	if info.Size() < 0 || info.Size() > s.remaining {
		return errors.New("world exceeds 32 GiB staging limit")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	in, err := open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(cancelReader{s.ctx, in}, info.Size()+1))
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n != info.Size() {
		return fmt.Errorf("size changed while copying %q: stop the server first", name)
	}
	s.remaining -= n
	return nil
}

type cancelReader struct {
	ctx context.Context
	r   io.Reader
}

func (r cancelReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func archiveName(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".zip" || ext == ".mcworld"
}

var release = regexp.MustCompile(`^gh:([A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*)@([A-Za-z0-9][A-Za-z0-9_.+-]*)/([A-Za-z0-9][A-Za-z0-9_.+-]*)$`)

func download(ctx context.Context, dir, ref string) (string, error) {
	parts := release.FindStringSubmatch(ref)
	if parts == nil || !archiveName(parts[3]) {
		return "", errors.New("use gh:owner/repo@tag/asset.zip or gh:owner/repo@tag/asset.mcworld")
	}
	dest := filepath.Join(dir, "download")
	if err := os.Mkdir(dest, 0700); err != nil {
		return "", err
	}
	args := []string{"release", "download", parts[2], "--repo", parts[1], "--dir", dest, "--pattern", parts[3]}
	if strings.HasSuffix(parts[3], ".zip") {
		args = append(args, "--pattern", strings.TrimSuffix(parts[3], ".zip")+".z[0-9][0-9]*")
	}
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1")
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("gh release download: %w", err)
	}
	return filepath.Join(dest, parts[3]), nil
}

// Info-ZIP prompts indefinitely for missing disks, even with stdin closed.
// The last disk number in the end-of-central-directory record is zero based.
func lastDisk(source string) (int, error) {
	f, err := os.Open(source)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	tail := make([]byte, min(info.Size(), 22+65535))
	if _, err = f.ReadAt(tail, info.Size()-int64(len(tail))); err != nil {
		return 0, err
	}
	for i := len(tail) - 22; i >= 0; i-- {
		if bytes.Equal(tail[i:i+4], []byte("PK\x05\x06")) && int(binary.LittleEndian.Uint16(tail[i+20:])) == len(tail)-i-22 {
			n := binary.LittleEndian.Uint16(tail[i+4:])
			if n == 65535 {
				return 0, errors.New("unsupported split ZIP disk count")
			}
			return int(n), nil
		}
	}
	return 0, errors.New("missing ZIP end record")
}

func joinParts(ctx context.Context, dir, source string) (string, error) {
	if !strings.HasSuffix(source, ".zip") {
		return source, nil
	}
	abs, err := filepath.Abs(source)
	if err != nil {
		return "", err
	}
	stem := strings.TrimSuffix(abs, ".zip")
	last, err := lastDisk(abs)
	if err != nil {
		return "", err
	}
	if last == 0 {
		return source, nil
	}
	// Give Info-ZIP a dedicated directory containing only verified regular parts.
	parts := filepath.Join(dir, "parts")
	if err := os.Mkdir(parts, 0700); err != nil {
		return "", err
	}
	s := stage{ctx: ctx, target: parts, remaining: maxBytes}
	for i := 0; i <= last; i++ {
		ext := fmt.Sprintf(".z%02d", i)
		if i == 0 {
			ext = ".zip"
		}
		file := stem + ext
		info, err := os.Lstat(file)
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", errors.New("invalid split archive part")
		}
		if err = s.add("world"+ext, info, func() (io.ReadCloser, error) { return os.Open(file) }); err != nil {
			return "", err
		}
	}
	joined := filepath.Join(dir, "joined.zip")
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "zip", "-q", "-s", "0", filepath.Join(parts, "world.zip"), "--out", joined)
	cmd.Env = append(os.Environ(), "ZIPOPT=", "ZIP=")
	cmd.Stdin = strings.NewReader("q\n")
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("could not rejoin split ZIP with Info-ZIP: %w", err)
	}
	return joined, nil
}

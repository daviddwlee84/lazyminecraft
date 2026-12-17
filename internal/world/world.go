package world

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Candidate is a staged copy. Root is private and valid only until Close.
type Candidate struct {
	Root                         string `json:"-"`
	Index                        int
	Path, Name, Edition, Version string
	Bytes                        int64
	PlayerFiles                  int
	Dimensions, Warnings         []string
}

func (b *Bundle) discover(ctx context.Context, dir, fallback string) error {
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || entry.Name() != "level.dat" {
			return nil
		}
		root := filepath.Dir(path)
		rel, err := filepath.Rel(dir, root)
		if err != nil {
			return err
		}
		name := filepath.Base(root)
		if rel == "." {
			name = fallback
		}
		c := Candidate{Root: root, Index: len(b.Worlds) + 1, Name: display(name), Path: rel}
		if err := c.inspect(ctx); err != nil {
			return fmt.Errorf("world %q: %w", rel, err)
		}
		b.Worlds = append(b.Worlds, c)
		return nil
	})
	if err != nil {
		return err
	}
	if len(b.Worlds) == 0 {
		return errors.New("no world found: expected level.dat and db/ or region/")
	}
	return nil
}

func display(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

func (c *Candidate) inspect(ctx context.Context) error {
	dir := func(name string) bool {
		info, err := os.Stat(filepath.Join(c.Root, name))
		return err == nil && info.IsDir()
	}
	java, bedrock := dir("region"), dir("db")
	if java == bedrock {
		return errors.New("ambiguous or unsupported layout: expected either region/ (Java) or db/ (Bedrock)")
	}
	c.Edition = "java"
	marker := "region/"
	if bedrock {
		c.Edition = "bedrock"
		marker = "db/"
		if f, err := os.Open(filepath.Join(c.Root, "levelname.txt")); err == nil {
			data, _ := io.ReadAll(io.LimitReader(f, 256))
			f.Close()
			if name := display(string(data)); name != "" {
				c.Name = name
			}
		}
		c.Warnings = append(c.Warnings, "Check required behavior and resource packs; host inventory may not map to a server account.")
	} else {
		c.Warnings = append(c.Warnings, "Check required mods and datapacks separately; verify single-player owner data after login.")
		for _, d := range []string{"DIM-1", "DIM1", "dimensions"} {
			if dir(d) {
				c.Dimensions = append(c.Dimensions, d)
			}
		}
	}
	hasData := false
	err := filepath.WalkDir(c.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(c.Root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch strings.ToLower(d.Name()) {
			case "plugins", "mods", "scripts", ".git", "node_modules":
				return fmt.Errorf("remove server code or unrelated directory %q from the copy", rel)
			}
			return nil
		}
		if d.Name() == "level.dat" && rel != "level.dat" {
			return errors.New("nested worlds are unsupported; select a single world folder")
		}
		switch strings.ToLower(filepath.Ext(rel)) {
		case ".jar", ".class", ".js", ".mjs", ".sh", ".ps1", ".bat", ".exe", ".dll", ".so", ".py", ".mcfunction", ".zip", ".mcpack", ".mcaddon":
			return fmt.Errorf("active or bundled content %q is not accepted; review and install packs separately", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if rel == "level.dat" && info.Size() == 0 {
			return errors.New("empty level.dat")
		}
		c.Bytes += info.Size()
		if strings.HasPrefix(rel, marker) && info.Size() > 0 {
			hasData = true
		}
		if strings.HasPrefix(rel, "playerdata/") && strings.HasSuffix(rel, ".dat") {
			c.PlayerFiles++
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !hasData {
		return fmt.Errorf("empty %s: not a populated world", marker)
	}
	c.Version = versionHint(filepath.Join(c.Root, "level.dat"), java)
	if c.Version == "" {
		c.Warnings = append(c.Warnings, "Unknown save version: check compatibility before importing.")
	}
	return nil
}

func (b *Bundle) Select(index int, edition, version string) (Candidate, error) {
	if index == 0 && len(b.Worlds) == 1 {
		index = 1
	}
	if index < 1 || index > len(b.Worlds) {
		return Candidate{}, fmt.Errorf("choose --index 1..%d from world inspect", len(b.Worlds))
	}
	c := b.Worlds[index-1]
	if c.Edition != edition {
		return Candidate{}, fmt.Errorf("cannot import %s into %s; conversion is separate", c.Edition, edition)
	}
	if newer(c.Version, version) {
		return Candidate{}, fmt.Errorf("refusing downgrade from %s to %s", c.Version, version)
	}
	return c, nil
}

var numeric = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4}){1,3}$`)

// Bedrock release binaries can have a fourth build number not present
// in the save's lastOpenedWithVersion. Compare release components only.
func newer(a, b string) bool {
	if !numeric.MatchString(a) || !numeric.MatchString(b) {
		return false
	}
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var l, r int
		if i < len(left) {
			l, _ = strconv.Atoi(left[i])
		}
		if i < len(right) {
			r, _ = strconv.Atoi(right[i])
		}
		if l != r {
			return l > r
		}
	}
	return false
}

// Read bounded, best-effort NBT signatures, not a full parser or proof of compatibility.
func versionHint(path string, java bool) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var reader io.Reader = f
	if java {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return ""
		}
		defer gz.Close()
		reader = gz
	}
	data, err := io.ReadAll(io.LimitReader(reader, 4<<20))
	if err != nil {
		return ""
	}
	if java {
		_, compound, ok := bytes.Cut(data, []byte("\x0a\x00\x07Version"))
		if !ok {
			return ""
		}
		_, val, ok := bytes.Cut(compound[:min(256, len(compound))], []byte("\x08\x00\x04Name"))
		if !ok || len(val) < 2 {
			return ""
		}
		n := int(binary.BigEndian.Uint16(val))
		if len(val) < 2+n {
			return ""
		}
		if name := string(val[2 : 2+n]); numeric.MatchString(name) {
			return name
		}
	} else {
		tag := "lastOpenedWithVersion"
		_, val, ok := bytes.Cut(data, []byte{9, byte(len(tag)), 0})
		for ok {
			if len(val) >= len(tag)+17 && string(val[:len(tag)]) == tag {
				v := val[len(tag):]
				if v[0] != 3 || binary.LittleEndian.Uint32(v[1:]) < 3 {
					return ""
				}
				le := binary.LittleEndian.Uint32
				name := fmt.Sprintf("%d.%d.%d", le(v[5:]), le(v[9:]), le(v[13:]))
				if numeric.MatchString(name) {
					return name
				}
				return ""
			}
			_, val, ok = bytes.Cut(val, []byte{9, byte(len(tag)), 0})
		}
	}
	return ""
}

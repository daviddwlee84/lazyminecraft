package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/host"
	"github.com/daviddwlee84/lazyminecraft/internal/releases"
)

// Backup.Ref is scoped to a server and source. A displayed row number is never an identity.
type Backup struct {
	Source string    `json:"source"`
	Ref    string    `json:"ref"`
	Kind   string    `json:"kind"`
	Name   string    `json:"name,omitempty"`
	Time   time.Time `json:"time"`
	Size   int64     `json:"bytes,omitempty"`
	SHA256 string    `json:"sha256,omitempty"`
}

func backupDir(id string) (string, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(home, "Downloads", "lazyminecraft", id), nil
}
func archiveDate(s config.Server, name string) (time.Time, bool) {
	suffix := ".mcworld"
	if s.Edition == "java" {
		suffix = ".zip"
	}
	stamp, ok := strings.CutPrefix(name, s.World+".")
	if !ok {
		return time.Time{}, false
	}
	stamp, ok = strings.CutSuffix(stamp, suffix)
	if !ok {
		return time.Time{}, false
	}
	t, e := time.Parse("20060102-150405", stamp)
	return t, e == nil
}
func releaseRepo(s config.Server) string {
	if s.ReleaseRepo != "" {
		return s.ReleaseRepo
	}
	return os.Getenv("LAZYMINECRAFT_RELEASE_REPO")
}

var releaseTag = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,119}$`)

func (o Service) Catalog(ctx context.Context, id, source string) ([]Backup, error) {
	s, ok := o.Config.Servers[id]
	if !ok {
		return nil, fmt.Errorf("unknown server %q", id)
	}
	entries := []Backup{}
	add := func(ref, name string, size int64, digest string) {
		if date, ok := archiveDate(s, name); ok {
			entries = append(entries, Backup{source, ref, "archive", name, date, size, digest})
		}
	}
	switch source {
	case "server":
		raw, e := o.Host(ctx, o.Config, host.Request{ID: id, Action: "backup catalog"})
		if e != nil {
			return nil, e
		}
		var files []struct {
			Name string
			Size int64
		}
		if e = json.Unmarshal([]byte(raw), &files); e != nil {
			return nil, e
		}
		for _, f := range files {
			add(f.Name, f.Name, f.Size, "")
		}
	case "restic":
		raw, e := o.Host(ctx, o.Config, host.Request{ID: id, Action: "backup list"})
		if e != nil {
			return nil, e
		}
		var snaps []struct {
			ID          string
			Time        time.Time
			Tags, Paths []string
		}
		if e = json.Unmarshal([]byte(raw), &snaps); e != nil {
			return nil, e
		}
		for _, sn := range snaps {
			if !fullID.MatchString(sn.ID) || !slices.Contains(sn.Tags, id) {
				continue
			}
			b := Backup{Source: source, Ref: sn.ID, Time: sn.Time.UTC(), Kind: "full"}
			if slices.Contains(sn.Tags, "archive") {
				b.Kind = "archive"
				for _, path := range sn.Paths {
					if filepath.Base(filepath.Dir(path)) != "archives" {
						continue
					}
					name := filepath.Base(path)
					if _, ok := archiveDate(s, name); ok {
						b.Name = name
						break
					}
				}
				if b.Name == "" {
					continue
				}
			} else if !slices.Contains(sn.Tags, "full") {
				continue
			}
			entries = append(entries, b)
		}
	case "local":
		dir, e := backupDir(id)
		if e != nil {
			return nil, e
		}
		root, e := os.OpenRoot(dir)
		if os.IsNotExist(e) {
			return entries, nil
		}
		if e != nil {
			return nil, e
		}
		defer root.Close()
		e = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.IsDir() {
				if strings.Contains(path, "/") {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			if _, ok := archiveDate(s, d.Name()); !ok {
				return nil
			}
			info, e := d.Info()
			if e != nil {
				return e
			}
			add(path, d.Name(), info.Size(), "")
			return nil
		})
		if e != nil {
			return nil, e
		}
	case "github":
		repo := releaseRepo(s)
		if repo == "" {
			return nil, fmt.Errorf("set release_repo or LAZYMINECRAFT_RELEASE_REPO to a private owner/repo")
		}
		assets, e := releases.List(ctx, repo)
		if e != nil {
			return nil, e
		}
		for _, a := range assets {
			if releaseTag.MatchString(a.Tag) {
				add(a.Tag+"/"+a.Name, a.Name, a.Size, a.SHA256)
			}
		}
	default:
		return nil, fmt.Errorf("choose server, restic, local or github")
	}
	slices.SortFunc(entries, func(a, b Backup) int {
		if c := b.Time.Compare(a.Time); c != 0 {
			return c
		}
		return strings.Compare(a.Ref, b.Ref)
	})
	return entries, nil
}

func (o Service) selectBackup(ctx context.Context, id, source, ref string) (Backup, error) {
	list, e := o.Catalog(ctx, id, source)
	if e != nil {
		return Backup{}, e
	}
	for _, b := range list {
		if b.Ref == ref {
			return b, nil
		}
	}
	return Backup{}, fmt.Errorf("backup no longer available; refresh the %s catalog", source)
}

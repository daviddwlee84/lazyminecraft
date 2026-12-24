package ops

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/daviddwlee84/lazyminecraft/internal/host"
	"github.com/daviddwlee84/lazyminecraft/internal/releases"
	"github.com/daviddwlee84/lazyminecraft/internal/world"
)

type BackupRequest struct {
	Action, Source, Ref, To, Dir string
	Preview                      bool
}
type BackupResult struct {
	Entries []Backup  `json:"entries,omitempty"`
	File    *Download `json:"file,omitempty"`
	Message string    `json:"message,omitempty"`
}

func (o Service) BackupPlan(id string, q BackupRequest) (string, error) {
	s, ok := o.Config.Servers[id]
	if !ok {
		return "", fmt.Errorf("unknown server %q", id)
	}
	switch q.Source {
	case "server", "local", "restic", "github":
	default:
		return "", fmt.Errorf("invalid backup source")
	}
	if q.Action == "catalog" {
		return "Read " + q.Source + " backups for " + id, nil
	}
	if q.Action == "create" {
		return "Trigger a live world archive on " + id + "; no shutdown", nil
	}
	if q.Ref == "" || len(q.Ref) > 512 || strings.ContainsAny(q.Ref, "\r\n\x00") {
		return "", fmt.Errorf("provide the exact reference from backup catalog")
	}
	plan := fmt.Sprintf("%s %s · %s\n%s", q.Action, id, q.Source, q.Ref)
	switch q.Action {
	case "verify", "inspect":
		return plan, nil
	case "download":
		if q.Source == "local" {
			return "", fmt.Errorf("already a local backup")
		}
		dir := q.Dir
		if dir == "" {
			var err error
			dir, err = backupDir(id)
			if err != nil {
				return "", err
			}
		}
		return plan + "\nSave without replacing files in " + dir, nil
	case "upload":
		if q.Source != "local" {
			return "", fmt.Errorf("download to Local before uploading")
		}
		repo := releaseRepo(s)
		if repo == "" {
			return "", fmt.Errorf("set release_repo or LAZYMINECRAFT_RELEASE_REPO first")
		}
		if err := releases.Validate(repo); err != nil {
			return "", err
		}
		date, ok := archiveDate(s, filepath.Base(q.Ref))
		if !ok {
			return "", fmt.Errorf("not a matching world archive")
		}
		return plan + "\nPrivate GitHub release: " + repo + " @ " + s.World + "-" + date.Format("20060102-150405Z") + "\nUnencrypted world and player data; anyone with repository access can download.", nil
	case "restore":
		target, ok := o.Config.Servers[q.To]
		if !ok || id == q.To || s.Edition != target.Edition || !target.Accept {
			return "", fmt.Errorf("choose a different registered %s target with EULA accepted", s.Edition)
		}
		return plan + "\nRestore to " + q.To + " · " + o.Target(q.To) + "\nRequires an unused path. Private test boot only; no cutover.", nil
	default:
		return "", fmt.Errorf("unknown backup action")
	}
}

// Manage resolves identities again after review. No mutation selects a backup by position.
func (o Service) Manage(ctx context.Context, id string, q BackupRequest) (BackupResult, error) {
	var result BackupResult
	plan, e := o.BackupPlan(id, q)
	if e != nil {
		return result, e
	}
	if q.Preview {
		result.Message = plan
		return result, nil
	}
	switch q.Action {
	case "catalog":
		result.Entries, e = o.Catalog(ctx, id, q.Source)
		return result, e
	case "create":
		raw, err := o.Host(ctx, o.Config, host.Request{ID: id, Action: "backup fresh"})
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
		if _, ok := archiveDate(o.Config.Servers[id], meta.Name); !ok || meta.Size <= 0 || !fullID.MatchString(meta.SHA256) {
			return result, fmt.Errorf("missing valid archive receipt")
		}
		result.Message = fmt.Sprintf("Created on %s: %s\n%d bytes · SHA-256 %s\nOffsite publication is separate.", id, meta.Name, meta.Size, meta.SHA256)
		return result, nil
	}
	o.requireNew = q.Action == "restore"
	b, e := o.selectBackup(ctx, id, q.Source, q.Ref)
	if e != nil {
		return result, e
	}
	if b.Kind == "full" {
		switch q.Action {
		case "inspect", "verify":
			result.Message, e = o.Host(ctx, o.Config, host.Request{ID: id, Action: "backup " + q.Action + " full", Snapshot: b.Ref})
		case "restore":
			o.From, o.Snapshot = id, b.Ref
			result.Message, e = o.Run(ctx, q.To, "restore", false)
		default:
			e = fmt.Errorf("full snapshots are not world archives; use verify or restore")
		}
		return result, e
	}
	tmp, e := os.MkdirTemp("", "lmc-archive-*")
	if e != nil {
		return result, e
	}
	defer os.RemoveAll(tmp)
	if q.Action == "download" {
		tmp = q.Dir
		if tmp == "" {
			tmp, e = backupDir(id)
			if e != nil {
				return result, e
			}
		}
	}
	file, e := o.materialize(ctx, id, b, tmp)
	if e != nil {
		return result, e
	}
	switch q.Action {
	case "download":
		result.File = &file
		result.Message = fmt.Sprintf("%s\n%d bytes · SHA-256 %s", file.Path, file.Size, file.Digest)
	case "verify":
		result.Message = fmt.Sprintf("Verified ZIP CRC and world structure\n%s\n%d bytes\nSHA-256 %s", b.Name, file.Size, file.Digest)
	case "inspect":
		bundle, err := world.Prepare(ctx, file.Path)
		if err != nil {
			return result, err
		}
		defer bundle.Close()
		raw, err := json.MarshalIndent(bundle.Worlds, "", "  ")
		result.Message = string(raw)
		e = err
	case "restore":
		o.Source = file.Path
		result.Message, e = o.Run(ctx, q.To, "import", false)
	case "upload":
		s := o.Config.Servers[id]
		when, _ := archiveDate(s, b.Name)
		result.Message, e = releases.Publish(ctx, releaseRepo(s), s.World+"-"+when.Format("20060102-150405Z"), file.Path, file.Digest)
	}
	return result, e
}

// Work on a private copy for verification, upload and import. Never pass a mutable
// user-selected path directly to gh, and never publish a partial file.
func (o Service) materialize(ctx context.Context, id string, b Backup, dir string) (Download, error) {
	if b.Source == "server" {
		return o.serverDownload(ctx, id, dir, b.Name, false, false)
	}
	var out Download
	if err := os.MkdirAll(dir, 0700); err != nil {
		return out, err
	}
	tmp, err := os.MkdirTemp(dir, ".lmc-*")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, b.Name)
	s := o.Config.Servers[id]
	switch b.Source {
	case "github":
		path, err = releases.Fetch(ctx, releaseRepo(s), releases.Asset{Tag: strings.SplitN(b.Ref, "/", 2)[0], Name: b.Name, Size: b.Size, SHA256: b.SHA256}, tmp)
	case "local", "restic":
		dst, e := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if e != nil {
			return out, e
		}
		if b.Source == "local" {
			err = copyLocal(ctx, id, b, dst)
		} else {
			_, err = o.Host(ctx, o.Config, host.Request{ID: id, Action: "backup snapshot", Archive: b.Name, Snapshot: b.Ref, Stream: dst})
		}
		if e = dst.Close(); err == nil {
			err = e
		}
	default:
		return out, fmt.Errorf("unsupported source")
	}
	if err != nil {
		return out, err
	}
	if err = os.Chmod(path, 0600); err != nil {
		return out, err
	}
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, (32<<30)+1))
	if err != nil {
		return out, err
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if n > 32<<30 || b.Size > 0 && n != b.Size || b.SHA256 != "" && b.SHA256 != digest {
		return out, fmt.Errorf("size or digest mismatch")
	}
	if err = verifyWorld(ctx, f, n, s.Edition); err != nil {
		return out, err
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	dest := filepath.Join(dir, b.Name)
	if err = os.Link(path, dest); err != nil {
		return out, err
	}
	return Download{Path: dest, Digest: digest, Size: n}, nil
}

func copyLocal(ctx context.Context, id string, b Backup, dst *os.File) error {
	dir, e := backupDir(id)
	if e != nil {
		return e
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer root.Close()
	st, e := root.Lstat(b.Ref)
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() || st.Size() > 32<<30 {
		return fmt.Errorf("expected a regular local archive under 32 GiB")
	}
	f, e := root.Open(b.Ref)
	if e != nil {
		return e
	}
	defer f.Close()
	hash := sha256.New()
	if _, e = io.Copy(io.MultiWriter(dst, hash), io.LimitReader(f, st.Size()+1)); e != nil {
		return e
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	side, e := root.Open(filepath.Join(filepath.Dir(b.Ref), "SHA256SUMS"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	defer side.Close()
	scan := bufio.NewScanner(side)
	for scan.Scan() {
		parts := strings.Fields(scan.Text())
		if len(parts) == 2 && strings.TrimPrefix(parts[1], "*") == b.Name && parts[0] != hex.EncodeToString(hash.Sum(nil)) {
			return fmt.Errorf("SHA256SUMS mismatch")
		}
	}
	return scan.Err()
}

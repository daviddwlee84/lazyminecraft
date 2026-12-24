// Package host streams validated world files to a Linux Docker host.
package host

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/templates"
)

type Request struct {
	RequireNew                            bool
	Archive                               string
	Admin                                 string
	Player, Service                       string
	Lines                                 int
	Follow                                bool
	Stream                                io.Writer
	ID, Action, WorldPath, From, Snapshot string
}

func asset(name string) string {
	b, err := templates.Files.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return string(b)
}
func command(ctx context.Context, alias string, args ...string) *exec.Cmd {
	if alias == "" {
		return exec.CommandContext(ctx, args[0], args[1:]...)
	}
	var parts []string
	for _, arg := range args {
		parts = append(parts, "'"+strings.ReplaceAll(arg, "'", `'"'"'`)+"'")
	}
	return exec.CommandContext(ctx, "ssh", "-oBatchMode=yes", "-oConnectTimeout=10", "-oStrictHostKeyChecking=yes", "--", alias, strings.Join(parts, " "))
}
func Wait(ctx context.Context, alias string) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	for {
		if err := command(ctx, alias, "mountpoint", "-q", "/srv/lazyminecraft").Run(); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for SSH and data mount (check known_hosts): %w", ctx.Err())
		case <-time.After(4 * time.Second):
		}
	}
}
func Run(ctx context.Context, c config.Config, r Request) (string, error) {
	s := c.Servers[r.ID]
	h := c.Hosts[s.Host]
	src := c.Servers[r.From]
	vm, storage, srcStorage := "", "", ""
	if t := h.Azure; t != nil {
		vm = fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Compute/virtualMachines/%s", t.Subscription, t.Group, t.VM)
		storage = t.Storage
	}
	if t := c.Hosts[src.Host].Azure; t != nil {
		srcStorage = t.Storage
	}
	script := asset("backup/host.py")
	raw, err := json.Marshal(map[string]any{"requireNew": r.RequireNew, "archive": r.Archive, "admin": r.Admin, "player": r.Player, "service": r.Service, "lines": r.Lines, "follow": r.Follow, "server": s, "id": r.ID, "action": r.Action, "vm": vm, "ssh": h.SSH, "storage": storage, "sourceStorage": srcStorage, "sourceRepo": src.Repo, "from": r.From, "snapshot": r.Snapshot, "compose": asset("compose/compose.yaml"), "backup": asset("backup/config.yml"), "script": script})
	if err != nil {
		return "", err
	}
	cmd := command(ctx, h.SSH, "python3", "-I", "-c", script, base64.StdEncoding.EncodeToString(raw))
	var out, diag bytes.Buffer
	cmd.Stdout = &out
	if r.Stream != nil {
		cmd.Stdout = r.Stream
	}
	cmd.Stderr = &diag
	if r.WorldPath != "" {
		in, err := cmd.StdinPipe()
		if err != nil {
			return "", err
		}
		if err = cmd.Start(); err != nil {
			return "", err
		}
		sendErr := stream(in, r.WorldPath)
		in.Close()
		err = cmd.Wait()
		if err == nil && sendErr != nil {
			return "", sendErr
		}
		if err != nil {
			return "", fmt.Errorf("%s: %w: %s", r.Action, err, strings.TrimSpace(diag.String()))
		}
	} else if err = cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", r.Action, err, strings.TrimSpace(diag.String()))
	}
	return strings.TrimSpace(out.String()), nil
}
func stream(w io.Writer, root string) error {
	tw := tar.NewWriter(w)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("unexpected non-file %s", path)
		}
		name, err := filepath.Rel(root, path)
		if name == ".lmc-transfer-complete" {
			return fmt.Errorf("reserved transfer filename")
		}
		if err != nil {
			return err
		}
		if err = tw.WriteHeader(&tar.Header{Name: filepath.ToSlash(name), Mode: 0644, Size: fi.Size()}); err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	if err != nil {
		return err
	}
	// A tar stream truncated on a member boundary otherwise looks like a clean EOF.
	if err := tw.WriteHeader(&tar.Header{Name: ".lmc-transfer-complete", Mode: 0600}); err != nil {
		return err
	}
	return tw.Close()
}

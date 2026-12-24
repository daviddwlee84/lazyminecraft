// Package releases manages world archives in explicitly configured private GitHub repositories.
package releases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Asset struct {
	Tag, Name, SHA256 string
	Size              int64
	Created           time.Time
}

var (
	repoPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}$`)
	component     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]{0,254}$`)
	digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func Validate(repo string) error {
	if !repoPattern.MatchString(repo) || strings.Contains(repo, "..") || strings.HasSuffix(repo, ".") || strings.HasSuffix(repo, ".git") {
		return errors.New("set an explicit GitHub OWNER/REPO for world releases")
	}
	return nil
}
func safe(s string) bool {
	return component.MatchString(s) && !strings.Contains(s, "..") && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, ".lock")
}
func archive(name string) bool {
	return safe(name) && (strings.HasSuffix(name, ".mcworld") || strings.HasSuffix(name, ".zip"))
}

// Never include gh stderr in UI errors: it can contain private URLs or headers.
func gh(ctx context.Context, operation string, result any, args ...string) error {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_HOST=github.com")
	raw, err := cmd.Output()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("GitHub %s failed; check gh authentication and repository access: %w", operation, err)
	}
	if result != nil && json.Unmarshal(raw, result) != nil {
		return fmt.Errorf("unexpected GitHub %s response", operation)
	}
	return nil
}
func private(ctx context.Context, repo string) error {
	if err := Validate(repo); err != nil {
		return err
	}
	var info struct{ Visibility, NameWithOwner string }
	if err := gh(ctx, "visibility check", &info, "repo", "view", "github.com/"+repo, "--json", "visibility,nameWithOwner"); err != nil {
		return err
	}
	if info.Visibility != "PRIVATE" || !strings.EqualFold(info.NameWithOwner, repo) {
		return errors.New("refusing GitHub access: expected the configured repository with PRIVATE visibility")
	}
	return nil
}

type release struct {
	Tag    string `json:"tag_name"`
	Draft  bool
	Assets []struct {
		Name, Digest, State string
		Size                int64
		Created             time.Time `json:"created_at"`
	}
}

func pages(ctx context.Context, repo string) ([][]release, error) {
	var data [][]release
	if err := gh(ctx, "release list", &data, "api", "--hostname", "github.com", "--paginate", "--slurp", "repos/"+repo+"/releases?per_page=100"); err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("missing release list")
	}
	for _, page := range data {
		if page == nil {
			return nil, errors.New("invalid release page")
		}
		for _, r := range page {
			if r.Tag == "" {
				return nil, errors.New("missing release tag")
			}
		}
	}
	return data, nil
}
func (r release) digest(name string) string {
	for _, a := range r.Assets {
		if a.Name == name && a.State == "uploaded" {
			d, ok := strings.CutPrefix(a.Digest, "sha256:")
			if ok && digestPattern.MatchString(d) {
				return d
			}
		}
	}
	return ""
}
func List(ctx context.Context, repo string) ([]Asset, error) {
	if err := private(ctx, repo); err != nil {
		return nil, err
	}
	data, err := pages(ctx, repo)
	if err != nil {
		return nil, err
	}
	assets := []Asset{}
	for _, page := range data {
		for _, r := range page {
			if r.Draft || !safe(r.Tag) {
				continue
			}
			for _, a := range r.Assets {
				if archive(a.Name) && a.State == "uploaded" && a.Size > 0 {
					assets = append(assets, Asset{r.Tag, a.Name, r.digest(a.Name), a.Size, a.Created})
				}
			}
		}
	}
	return assets, nil
}
func byTag(ctx context.Context, repo, tag string) (release, error) {
	var r release
	if err := gh(ctx, "asset metadata", &r, "api", "--hostname", "github.com", "repos/"+repo+"/releases/tags/"+tag); err != nil {
		return r, err
	}
	if r.Tag != tag || r.Draft {
		return r, errors.New("release is not published under the expected tag")
	}
	return r, nil
}
func hash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Fetch requires an empty staging directory. A changed asset must be selected again.
func Fetch(ctx context.Context, repo string, asset Asset, dir string) (string, error) {
	if !safe(asset.Tag) || !archive(asset.Name) || !digestPattern.MatchString(asset.SHA256) {
		return "", errors.New("unsafe release reference or missing GitHub SHA-256")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	if len(entries) != 0 {
		return "", errors.New("download requires an empty directory")
	}
	if err = private(ctx, repo); err != nil {
		return "", err
	}
	r, err := byTag(ctx, repo, asset.Tag)
	if err != nil {
		return "", err
	}
	if r.digest(asset.Name) != asset.SHA256 {
		return "", errors.New("GitHub SHA-256 missing or changed; refresh the release list")
	}
	stage, err := os.MkdirTemp(dir, ".fetch-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	path := filepath.Join(stage, asset.Name)
	if err = gh(ctx, "download", nil, "release", "download", asset.Tag, "--repo", "github.com/"+repo, "--pattern", asset.Name, "--dir", stage); err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() != asset.Size {
		return "", errors.New("invalid release download or size mismatch")
	}
	sum, err := hash(path)
	if err != nil {
		return "", err
	}
	if sum != asset.SHA256 {
		return "", errors.New("GitHub asset SHA-256 mismatch")
	}
	dest := filepath.Join(dir, asset.Name)
	if err = os.Chmod(path, 0600); err != nil {
		return "", err
	}
	if err = os.Link(path, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// Publish only creates a new non-latest release. It never edits or deletes a release.
func Publish(ctx context.Context, repo, tag, file, digest string) (string, error) {
	name := filepath.Base(file)
	if !safe(tag) || !archive(name) || !digestPattern.MatchString(digest) {
		return "", errors.New("invalid release tag, archive name or SHA-256")
	}
	if err := private(ctx, repo); err != nil {
		return "", err
	}
	path, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() >= 2<<30 {
		return "", errors.New("use a regular world archive smaller than 2 GiB")
	}
	sum, err := hash(path)
	if err != nil {
		return "", err
	}
	if sum != digest {
		return "", errors.New("staged world SHA-256 mismatch")
	}
	tmp, err := os.MkdirTemp("", "lmc-sums-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	sums := filepath.Join(tmp, "SHA256SUMS")
	line := digest + "  " + name + "\n"
	if err = os.WriteFile(sums, []byte(line), 0600); err != nil {
		return "", err
	}
	data, err := pages(ctx, repo)
	if err != nil {
		return "", err
	}
	for _, page := range data {
		for _, r := range page {
			if r.Tag == tag {
				return "", errors.New("release already exists; choose a new tag")
			}
		}
	}
	var refs []struct{ Ref string }
	if err = gh(ctx, "tag check", &refs, "api", "--hostname", "github.com", "repos/"+repo+"/git/matching-refs/tags/"+tag); err != nil {
		return "", err
	}
	if refs == nil {
		return "", errors.New("missing GitHub tag list")
	}
	for _, ref := range refs {
		if ref.Ref == "" || ref.Ref == "refs/tags/"+tag {
			return "", errors.New("tag missing from response or already exists; choose a new tag")
		}
	}
	if err = private(ctx, repo); err != nil {
		return "", err
	}
	if err = gh(ctx, "release creation", nil, "release", "create", tag, "--repo", "github.com/"+repo, "--latest=false", "--title", tag, "--notes", "World archive only, not a full deployment. Verify against SHA256SUMS.", path, sums); err != nil {
		return "", fmt.Errorf("%w; inspect possible draft before retrying", err)
	}
	url := "https://github.com/" + repo + "/releases/tag/" + tag
	r, err := byTag(ctx, repo, tag)
	if err != nil {
		return "", fmt.Errorf("created %s but could not verify: %w", url, err)
	}
	if r.digest(name) != digest || r.digest("SHA256SUMS") != fmt.Sprintf("%x", sha256.Sum256([]byte(line))) {
		return "", fmt.Errorf("created %s but asset digests are missing or incorrect", url)
	}
	return url, nil
}

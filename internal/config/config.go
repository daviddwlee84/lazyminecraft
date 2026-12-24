// Package config stores explicit host registrations, never credentials.
package config

import (
	"bytes"
	"fmt"
	"github.com/daviddwlee84/lazyminecraft/internal/azure"
	"github.com/pelletier/go-toml/v2"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Host struct {
	SSH   string        `toml:"ssh,omitempty"`
	Azure *azure.Target `toml:"azure,omitempty"`
}
type Server struct {
	// Local presentation only: never send it to the managed host or change its identity.
	ReleaseRepo  string `toml:"release_repo,omitempty" json:"-"`
	ShareAddress string `toml:"share_address,omitempty" json:"-"`
	Host         string `toml:"host"`
	Dir          string `toml:"dir"`
	Edition      string `toml:"edition"`
	Version      string `toml:"version"`
	World        string `toml:"world"`
	Players      string `toml:"players"`
	Accept       bool   `toml:"accept_eula"`
	PublicIP     string `toml:"public_ip,omitempty"`
	Port         int    `toml:"port,omitempty"`
	Fabric       bool   `toml:"fabric,omitempty"`
	Repo         string `toml:"repository"`
	PasswordFile string `toml:"password_file"`
}
type Config struct {
	Hosts   map[string]Host   `toml:"hosts"`
	Servers map[string]Server `toml:"servers"`
}

func Root(kind string) string {
	root := os.Getenv("XDG_" + kind + "_HOME")
	if !filepath.IsAbs(root) {
		home, _ := os.UserHomeDir()
		sub := ".config"
		if kind == "STATE" {
			sub = ".local/state"
		}
		root = filepath.Join(home, sub)
	}
	return filepath.Join(root, "lazyminecraft")
}
func Path(path string) string {
	if path != "" {
		return path
	}
	if p := os.Getenv("LAZYMINECRAFT_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(Root("CONFIG"), "config.toml")
}
func Load(path string, allowNew bool) (Config, error) {
	c := Config{map[string]Host{}, map[string]Server{}}
	data, err := os.ReadFile(Path(path))
	if os.IsNotExist(err) && (allowNew || (path == "" && os.Getenv("LAZYMINECRAFT_CONFIG") == "")) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err = toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&c); err != nil {
		return c, err
	}
	return c, c.Validate()
}

var id = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)
var alias = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var version = regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,4}$`)
var names = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_ ]*(,[A-Za-z0-9_][A-Za-z0-9_ ]*)*$`)
var pathRE = regexp.MustCompile(`^/[A-Za-z0-9_/.-]+$`)

func clean(p string) bool { return pathRE.MatchString(p) && filepath.Clean(p) == p && p != "/" }
func (c Config) Validate() error {
	for name, h := range c.Hosts {
		if !id.MatchString(name) || (name == "local" && (h.SSH != "" || h.Azure != nil)) || (name != "local" && !alias.MatchString(h.SSH)) {
			return fmt.Errorf("invalid host %q: use local or an OpenSSH alias", name)
		}
	}
	for key, s := range c.Servers {
		h, ok := c.Hosts[s.Host]
		if s.PublicIP != "" {
			if ip, e := netip.ParseAddr(s.PublicIP); e != nil || !ip.Is4() {
				return fmt.Errorf("invalid public_ip")
			}
		}
		if s.Port != 0 && (h.Azure != nil || s.Port < 1024 || s.Port > 65535) {
			return fmt.Errorf("port override requires non-Azure host and 1024..65535")
		}
		if !ok && s.Host != "local" {
			return fmt.Errorf("%s: unknown host", key)
		}
		if !id.MatchString(key) || !alias.MatchString(s.World) || !version.MatchString(s.Version) || !names.MatchString(s.Players) || !clean(s.Dir) || !clean(s.PasswordFile) || strings.HasPrefix(s.PasswordFile+"/", s.Dir+"/") {
			return fmt.Errorf("%s: invalid ID, world name, version, players or absolute paths (password file must be external)", key)
		}
		if s.Edition != "java" && (s.Edition != "bedrock" || s.Fabric) {
			return fmt.Errorf("%s: choose java (optional fabric) or bedrock", key)
		}
		if h.Azure != nil {
			if !strings.HasPrefix(s.Dir, "/srv/lazyminecraft/") || s.Repo != "azure:backups:/"+key {
				return fmt.Errorf("%s requires /srv/lazyminecraft/<dir> and azure:backups:/%s", key, key)
			}
		} else if !clean(s.Repo) || strings.HasPrefix(s.Repo+"/", s.Dir+"/") {
			return fmt.Errorf("%s: use an external absolute restic repository path", key)
		}
		for other, t := range c.Servers {
			if other == key {
				continue
			}
			k := c.Hosts[t.Host]
			if h.Azure != nil && k.Azure != nil && strings.EqualFold(h.Azure.Subscription+"/"+h.Azure.Group+"/"+h.Azure.VM, k.Azure.Subscription+"/"+k.Azure.Group+"/"+k.Azure.VM) {
				return fmt.Errorf("Azure VM must be dedicated to one server")
			}
			if h.SSH == k.SSH && (strings.HasPrefix(s.Dir+"/", t.Dir+"/") || s.Repo == t.Repo) {
				return fmt.Errorf("%s and %s need separate directories and backup repositories", key, other)
			}
		}
	}
	return nil
}
func (c Config) Add(path, key string, s Server, preview bool) error {
	if _, exists := c.Servers[key]; exists {
		return fmt.Errorf("server already registered")
	}
	c.Servers[key] = s
	if err := c.Validate(); err != nil {
		return err
	}
	if preview {
		return nil
	}
	// Append a new table without discarding existing comments or preferences.
	b, err := toml.Marshal(map[string]Server{key: s})
	if err != nil {
		return err
	}
	path = Path(path)
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString("\n[servers." + string(b[1:]))
	return err
}

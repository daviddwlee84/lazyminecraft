package ops

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/daviddwlee84/lazyminecraft/internal/azure"
)

// Invitation is intentionally an allowlist, not a projection of status or logs.
type Invitation struct {
	Edition string `json:"edition"`
	Version string `json:"version"`
	Address string `json:"address"`
	Port    int    `json:"port"`
}

func (i Invitation) Endpoint() string { return fmt.Sprintf("%s:%d", i.Address, i.Port) }
func (i Invitation) String() string {
	if i.Edition == "java" {
		return fmt.Sprintf("Minecraft Java Edition %s\nServer Address: %s", i.Version, i.Endpoint())
	}
	return fmt.Sprintf("Minecraft Bedrock Edition %s\nAddress: %s\nPort: %d", i.Version, i.Address, i.Port)
}

var label = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func validAddress(address string) bool {
	if ip, err := netip.ParseAddr(address); err == nil {
		return ip.Is4() && !ip.IsUnspecified()
	}
	if len(address) > 253 || !strings.Contains(address, ".") {
		return false
	}
	for _, part := range strings.Split(address, ".") {
		if !label.MatchString(part) {
			return false
		}
	}
	return true
}
func (o Service) Invite(ctx context.Context, id string) (Invitation, error) {
	s, ok := o.Config.Servers[id]
	if !ok {
		return Invitation{}, fmt.Errorf("unknown server %q", id)
	}
	h := o.Config.Hosts[s.Host]
	addr := s.ShareAddress
	if addr == "" {
		switch {
		case h.Azure != nil:
			ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			var err error
			addr, err = azure.GameAddress(ctx, *h.Azure)
			if err != nil {
				return Invitation{}, err
			}
		case s.Host == "local":
			addr = "127.0.0.1"
		default:
			addr = s.PublicIP
		}
	}
	if !validAddress(addr) {
		return Invitation{}, fmt.Errorf("set share_address for %s to a DNS name or IPv4 without a port", id)
	}
	port := s.Port
	if port == 0 {
		port = 25565
		if s.Edition == "bedrock" {
			port = 19132
		}
	}
	return Invitation{s.Edition, s.Version, addr, port}, nil
}

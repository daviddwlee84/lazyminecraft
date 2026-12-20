package azure

import (
	"context"
	"errors"
	"net/netip"
)

// GameAddress reads the static IP resource provisioned by main.bicep, not the SSH alias.
func GameAddress(ctx context.Context, t Target) (string, error) {
	if err := validate(t); err != nil {
		return "", err
	}
	var info struct {
		IPAddress   string
		DNSSettings struct{ FQDN string }
	}
	if err := query(ctx, t, &info, "network", "public-ip", "show", "--resource-group", t.Group, "--name", t.VM+"-ip"); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("cannot read Azure public IP; check az login or set share_address")
	}
	if info.DNSSettings.FQDN != "" {
		return info.DNSSettings.FQDN, nil
	}
	ip, err := netip.ParseAddr(info.IPAddress)
	if err != nil || !ip.Is4() {
		return "", errors.New("Azure has no game address yet")
	}
	return ip.String(), nil
}

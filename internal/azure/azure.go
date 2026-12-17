package azure

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	azuretemplates "github.com/daviddwlee84/lazyminecraft/templates/azure"
)

func query(ctx context.Context, t Target, v any, args ...string) error {
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,99}$`).MatchString(t.Subscription) {
		return errors.New("explicit Azure subscription ID required")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	args = append(args, "--subscription", t.Subscription, "--only-show-errors", "--output", "json")
	out, err := exec.CommandContext(ctx, "az", args...).Output()
	if ctx.Err() != nil {
		return fmt.Errorf("Azure %s interrupted; check resource state: %w", args[0], ctx.Err())
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("az %s %s: %w: %.800s", args[0], args[1], err, exit.Stderr)
		}
		return err
	}
	if v == nil {
		return nil
	}
	return json.Unmarshal(out, v)
}
func validate(t Target) error {
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,89}$`).MatchString(t.Group) || !regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,57}[A-Za-z0-9]$`).MatchString(t.VM) {
		return errors.New("provide a valid Azure resource group and VM name")
	}
	return nil
}
func Power(ctx context.Context, t Target) (string, error) {
	if err := validate(t); err != nil {
		return "", err
	}
	var vm struct {
		Tags         map[string]string
		InstanceView struct{ Statuses []struct{ Code string } }
	}
	if err := query(ctx, t, &vm, "vm", "get-instance-view", "-g", t.Group, "-n", t.VM); err != nil {
		return "", err
	}
	if vm.Tags["lazyminecraft"] != "dedicated" {
		return "", errors.New("refusing VM without lazyminecraft=dedicated tag")
	}
	for _, s := range vm.InstanceView.Statuses {
		if strings.HasPrefix(s.Code, "PowerState/") {
			return s.Code, nil
		}
	}
	return "", errors.New("unknown VM power state; billing may continue")
}
func Start(ctx context.Context, t Target) error {
	return setPower(ctx, t, "start", "PowerState/running")
}
func Deallocate(ctx context.Context, t Target) error {
	return setPower(ctx, t, "deallocate", "PowerState/deallocated")
}
func setPower(ctx context.Context, t Target, verb, want string) error {
	state, err := Power(ctx, t)
	if err != nil || state == want {
		return err
	}
	switch state {
	case "PowerState/running", "PowerState/stopped", "PowerState/deallocated":
	default:
		return fmt.Errorf("cannot %s during %s", verb, state)
	}
	if err := query(ctx, t, nil, "vm", verb, "-g", t.Group, "-n", t.VM); err != nil {
		return fmt.Errorf("billing may continue: %w", err)
	}
	state, err = Power(ctx, t)
	if err != nil {
		return fmt.Errorf("billing may continue: %w", err)
	}
	if state != want {
		return fmt.Errorf("expected %s, received %s; billing may continue", want, state)
	}
	return nil
}

// Apply creates a dedicated resource group. Never repurpose an existing group
// or silently resize infrastructure if the approved parameters have changed.
func Apply(ctx context.Context, t Target, n Needs) (string, error) {
	return apply(ctx, t, n, retail)
}

func apply(ctx context.Context, t Target, n Needs, price func(context.Context, string, string) (float64, error)) (string, error) {
	if err := validate(t); err != nil {
		return "", err
	}
	r, err := sizing(t, n)
	if err != nil {
		return "", err
	}
	if !regexp.MustCompile(`^[a-z0-9]{3,24}$`).MatchString(t.Storage) {
		return "", errors.New("provide a globally unique lowercase storage account name")
	}
	for _, c := range []string{t.AdminCIDR, t.GameCIDR} {
		p, e := netip.ParsePrefix(c)
		if e != nil || !p.Addr().Is4() || p.Bits() == 0 || p != p.Masked() {
			return "", errors.New("provide explicit restricted IPv4 networks for admin_cidr and game_cidr")
		}
	}
	pub, err := os.ReadFile(t.SSHKeyFile)
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(pub))
	if strings.ContainsAny(key, "\r\n") || !(strings.HasPrefix(key, "ssh-rsa ") || strings.HasPrefix(key, "ssh-ed25519 ")) {
		return "", errors.New("expected a single OpenSSH public key")
	}
	params := []string{"vmName=" + t.VM, "location=" + t.Region, "sku=" + r.SKU, fmt.Sprintf("diskGiB=%d", r.DiskGiB), "publicKey=" + key, "adminCIDR=" + t.AdminCIDR, "gameCIDR=" + t.GameCIDR, "edition=" + n.Edition, fmt.Sprintf("netherNet=%t", n.NetherNet), "storageName=" + t.Storage, "adminUser=mcadmin"}
	fingerprint := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(params, "\n"))))
	var exists bool
	if err := query(ctx, t, &exists, "group", "exists", "-n", t.Group); err != nil {
		return "", err
	}
	if exists {
		var group struct{ Tags map[string]string }
		if err := query(ctx, t, &group, "group", "show", "-n", t.Group); err != nil {
			return "", err
		}
		if group.Tags["lazyminecraft"] != fingerprint {
			return "", errors.New("refusing existing resource group: owner or parameters differ")
		}
		var deployments []struct {
			Name       string
			Properties struct {
				ProvisioningState string
				Outputs           struct{ Address struct{ Value string } }
			}
		}
		if err := query(ctx, t, &deployments, "deployment", "group", "list", "-g", t.Group); err != nil {
			return "", err
		}
		for _, d := range deployments {
			if d.Name != "lazyminecraft" {
				continue
			}
			switch d.Properties.ProvisioningState {
			case "Failed", "Canceled":
				continue
			case "Succeeded":
				if d.Properties.Outputs.Address.Value == "" {
					return "", errors.New("existing deployment lacks address; inspect it before retrying")
				}
				state, err := Power(ctx, t)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Existing deployment %s: mcadmin@%s", state, d.Properties.Outputs.Address.Value), nil
			default:
				return "", fmt.Errorf("existing deployment is %s; inspect before retrying", d.Properties.ProvisioningState)
			}
		}
	} else {
		check, err := plan(ctx, t, n, price)
		if err != nil {
			return "", err
		}
		if check.Warning != "" {
			return "", errors.New(check.Warning)
		}
		if err := query(ctx, t, nil, "group", "create", "--location", t.Region, "-n", t.Group, "--tags", "lazyminecraft="+fingerprint); err != nil {
			return "", err
		}
	}
	path, err := os.MkdirTemp("", "lm-azure-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(path)
	if err := os.CopyFS(path, azuretemplates.Files); err != nil {
		return "", err
	}
	var deployment struct {
		Properties struct {
			Outputs struct{ Address struct{ Value string } }
		}
	}
	args := []string{"deployment", "group", "create", "-g", t.Group, "-n", "lazyminecraft", "--template-file", filepath.Join(path, "main.bicep"), "--parameters"}
	if err := query(ctx, t, &deployment, append(args, params...)...); err != nil {
		return "", fmt.Errorf("inspect resource group %s; partial deployment may incur charges: %w", t.Group, err)
	}
	address := deployment.Properties.Outputs.Address.Value
	if address == "" {
		return "", errors.New("deployment returned no address; inspect resources and billing")
	}
	return "VM provisioned: mcadmin@" + address + "; verify host key, cloud-init status and data mount before deploying Minecraft", nil
}

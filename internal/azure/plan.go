// Package azure plans and operates dedicated Azure VMs, always with an explicit subscription.
package azure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Target struct {
	Subscription string `toml:"subscription"`
	Group        string `toml:"group"`
	VM           string `toml:"vm"`
	Region       string `toml:"region"`
	Storage      string `toml:"storage"`
	SSHKeyFile   string `toml:"ssh_key_file"`
	AdminCIDR    string `toml:"admin_cidr"`
	GameCIDR     string `toml:"game_cidr"`
}
type Needs struct {
	NetherNet                      bool
	Edition                        string
	Players, View, WorldGiB, Hours int
	Budget                         float64
	Modded                         bool
}
type Report struct {
	Target                        Target
	Edition, SKU, Reason          string
	Cores, RAMGiB, DiskGiB, Hours int
	HourlyUSD, ComputeUSD         float64
	OtherCosts                    []string
	Warning                       string
}

func (r Report) String() string {
	return fmt.Sprintf("%s/%s/%s (%s, %s)\n%s: %d vCPU, %d GiB RAM, %d GiB data SSD. %s\nCompute: $%.4f/h × %d h = USD %.2f/month. Not a total.\n%s\n%s", r.Target.Subscription, r.Target.Group, r.Target.VM, r.Target.Region, r.Edition, r.SKU, r.Cores, r.RAMGiB, r.DiskGiB, r.Reason, r.HourlyUSD, r.Hours, r.ComputeUSD, strings.Join(r.OtherCosts, "; "), r.Warning)
}

func sizing(t Target, n Needs) (Report, error) {
	r := Report{Target: t, Edition: n.Edition, Hours: n.Hours, Cores: 2, Reason: "Small single-world baseline; check latency, tick time, RAM and disk under load.", OtherCosts: []string{"OS + data disks: unknown", "static IPv4: unknown", "Blob storage and operations: usage dependent", "egress: usage dependent"}}
	if !regexp.MustCompile(`^[a-z][a-z0-9]{1,39}$`).MatchString(t.Region) || (n.Edition != "java" && n.Edition != "bedrock") || n.Players < 1 || n.View < 1 || n.WorldGiB < 0 || n.WorldGiB > 1024 || n.Hours < 1 || n.Hours > 744 || n.Budget < 0 || math.IsNaN(n.Budget) || math.IsInf(n.Budget, 0) {
		return r, errors.New("expected Azure region, java or bedrock, positive players/view, 0–1024 GiB, 1–744 hours and nonnegative budget")
	}
	if n.Modded || n.Players > 5 || n.View > 12 || (n.Edition == "java" && n.View > 10) {
		r.Cores = 4
		r.Reason = "Extra CPU and memory headroom for mods, more players or higher view distance; benchmark before relying on this size."
	}
	r.RAMGiB = r.Cores * 4
	r.SKU = fmt.Sprintf("Standard_D%das_v5", r.Cores)
	// Live data, two archives, one in flight, staging and growth, plus runtime space.
	for r.DiskGiB = 32; r.DiskGiB < 16+6*n.WorldGiB; r.DiskGiB *= 2 {
	}
	return r, nil
}

func Plan(ctx context.Context, t Target, n Needs) (Report, error) {
	return plan(ctx, t, n, retail)
}
func plan(ctx context.Context, t Target, n Needs, price func(context.Context, string, string) (float64, error)) (Report, error) {
	r, err := sizing(t, n)
	if err != nil {
		return r, err
	}
	r.HourlyUSD, err = price(ctx, t.Region, r.SKU)
	if err != nil {
		return r, err
	}
	r.ComputeUSD = math.Round(r.HourlyUSD*float64(n.Hours)*100) / 100
	if n.Budget > 0 && r.ComputeUSD > n.Budget {
		r.Warning = "Compute alone exceeds budget; reduce hours or reconsider workload."
	}
	var skus []struct {
		Name, Family, ResourceType string
		Restrictions               []json.RawMessage
	}
	if err := query(ctx, t, &skus, "vm", "list-skus", "--location", t.Region, "--size", r.SKU, "--resource-type", "virtualMachines", "--all"); err != nil {
		return r, err
	}
	family := ""
	for _, s := range skus {
		if s.Name == r.SKU && strings.EqualFold(s.ResourceType, "virtualMachines") && len(s.Restrictions) == 0 {
			family = s.Family
			break
		}
	}
	if family == "" {
		return r, fmt.Errorf("%s unavailable or restricted in %s; check subscription and zone restrictions", r.SKU, t.Region)
	}
	var usage []struct {
		Name                struct{ Value string }
		CurrentValue, Limit int
	}
	if err := query(ctx, t, &usage, "vm", "list-usage", "--location", t.Region); err != nil {
		return r, err
	}
	for _, key := range []string{"cores", family} {
		enough := false
		for _, u := range usage {
			if strings.EqualFold(u.Name.Value, key) {
				enough = u.Limit-u.CurrentValue >= r.Cores
				break
			}
		}
		if !enough {
			return r, fmt.Errorf("insufficient or unknown %s quota for %d additional vCPUs in %s", key, r.Cores, t.Region)
		}
	}
	return r, nil
}

func retail(ctx context.Context, region, sku string) (float64, error) {
	filter := fmt.Sprintf("serviceName eq 'Virtual Machines' and armRegionName eq '%s' and armSkuName eq '%s' and priceType eq 'Consumption'", region, sku)
	endpoint := "https://prices.azure.com/api/retail/prices?" + url.Values{"$filter": {filter}}.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return 0, err
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("Azure retail prices: %s", resp.Status)
	}
	return parsePrice(io.LimitReader(resp.Body, 4<<20), region, sku)
}
func parsePrice(body io.Reader, region, sku string) (float64, error) {
	var page struct {
		Items []struct {
			ArmRegionName, ArmSkuName, ProductName, SkuName, MeterName, Type, UnitOfMeasure, CurrencyCode string
			RetailPrice                                                                                   float64
		}
	}
	if err := json.NewDecoder(body).Decode(&page); err != nil {
		return 0, err
	}
	meter := strings.ReplaceAll(strings.TrimPrefix(sku, "Standard_"), "_", " ")
	for _, i := range page.Items {
		if i.ArmRegionName == region && i.ArmSkuName == sku && i.ProductName == "Virtual Machines Dasv5 Series" && i.Type == "Consumption" && i.MeterName == meter && i.UnitOfMeasure == "1 Hour" && i.CurrencyCode == "USD" && i.RetailPrice > 0 && (i.SkuName == sku || i.SkuName == meter) {
			return i.RetailPrice, nil
		}
	}
	return 0, fmt.Errorf("Linux PAYG rate unknown for %s in %s", sku, region)
}

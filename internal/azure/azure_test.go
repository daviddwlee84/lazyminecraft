package azure

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var target = Target{Subscription: "trial", Group: "game", VM: "family", Region: "eastasia", Storage: "gameexample", AdminCIDR: "192.0.2.1/32", GameCIDR: "192.0.2.0/24"}
var needs = Needs{Edition: "bedrock", Players: 3, View: 8, WorldGiB: 4, Hours: 60}

func fakeCLI(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("PATH", d)
	t.Setenv("LOG", filepath.Join(d, "calls"))
	t.Setenv("STATE", "running")
	t.Setenv("TAG", "dedicated")
	err := os.WriteFile(filepath.Join(d, "az"), []byte(`#!/bin/sh
case "$*" in *'--subscription trial '*) ;; *) exit 45 ;; esac
printf '%s\n' "$*" >> "$LOG"
case "$1 $2" in
'vm list-skus') printf '[{"name":"Standard_D2as_v5","resourceType":"virtualMachines","family":"dasv5","restrictions":[%s]}]' "$RESTRICTED";;
'vm list-usage') printf '[{"name":{"value":"cores"},"limit":8},{"name":{"value":"dasv5"},"limit":%s,"currentValue":2}]' "${LIMIT:-4}";;
'vm get-instance-view') printf '{"tags":{"lazyminecraft":"%s"},"instanceView":{"statuses":[{"code":"PowerState/%s"}]}}' "$TAG" "$STATE";;
'vm deallocate'|'vm start') exit 0;;
'group exists') if [ -n "$NEW" ] && [ ! -f "$LOG.tag" ]; then printf false; else printf true; fi;;
'group create') for arg in "$@"; do case "$arg" in lazyminecraft=*) printf '%s\n' "${arg#*=}" > "$LOG.tag" ;; esac; done;;
'group show') if [ -f "$LOG.tag" ]; then read -r tag < "$LOG.tag"; fi; printf '{"tags":{"lazyminecraft":"%s"}}' "$tag";;
'deployment group')
 case "$3" in
 create) printf '{"properties":{"outputs":{"address":{"value":"192.0.2.1"}}}}';;
 list) printf '[{"name":"lazyminecraft","properties":{"provisioningState":"Succeeded","outputs":{"address":{"value":"192.0.2.1"}}}}]';;
 esac;;
*) exit 44;;
esac
`), 0700)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func TestPlan(t *testing.T) {
	fakeCLI(t)
	price := func(context.Context, string, string) (float64, error) { return 0.1, nil }
	r, err := plan(t.Context(), target, needs, price)
	if err != nil || r.ComputeUSD != 6 || r.DiskGiB != 64 {
		t.Fatal(r, err)
	}
	heavy := needs
	heavy.Modded = true
	if r, err := sizing(target, heavy); err != nil || r.Cores != 4 {
		t.Fatal(r, err)
	}
	t.Setenv("LIMIT", "3")
	if _, err := plan(t.Context(), target, needs, price); err == nil || !strings.Contains(err.Error(), "quota") {
		t.Fatal(err)
	}
	t.Setenv("RESTRICTED", "{}")
	if _, err := plan(t.Context(), target, needs, price); err == nil || !strings.Contains(err.Error(), "restricted") {
		t.Fatal(err)
	}
}
func TestPriceFilter(t *testing.T) {
	item := `{"armRegionName":"eastasia","armSkuName":"Standard_D2as_v5","productName":"Virtual Machines Dasv5 Series","skuName":"Standard_D2as_v5","meterName":"D2as v5","type":"Consumption","unitOfMeasure":"1 Hour","currencyCode":"USD","retailPrice":0.1}`
	for _, bad := range []string{strings.Replace(item, "Dasv5 Series", "Dasv5 Series Windows", 1), strings.Replace(item, "Virtual Machines Dasv5 Series", "Dasv5 Series Cloud Services", 1), strings.Replace(item, "D2as v5", "D2as v5 Spot", 1)} {
		if _, err := parsePrice(strings.NewReader(`{"Items":[`+bad+`]}`), target.Region, "Standard_D2as_v5"); err == nil {
			t.Fatal(bad)
		}
	}
	if v, err := parsePrice(strings.NewReader(`{"Items":[`+item+`]}`), target.Region, "Standard_D2as_v5"); err != nil || v != 0.1 {
		t.Fatal(v, err)
	}
}
func TestPower(t *testing.T) {
	fakeCLI(t)
	t.Setenv("STATE", "stopped")
	if err := Deallocate(t.Context(), target); err == nil || !strings.Contains(err.Error(), "billing") {
		t.Fatal(err)
	}
	t.Setenv("STATE", "deallocated")
	if err := Deallocate(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TAG", "")
	if err := Start(t.Context(), target); err == nil {
		t.Fatal("accepted untagged host")
	}
	calls, err := os.ReadFile(os.Getenv("LOG"))
	if err != nil || strings.Count(string(calls), "vm deallocate") != 1 || strings.Contains(string(calls), "vm start") {
		t.Fatal(string(calls), err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Power(ctx, target); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func TestRefuseUnmanagedGroup(t *testing.T) {
	d := fakeCLI(t)
	candidate := target
	candidate.SSHKeyFile = filepath.Join(d, "test.pub")
	if err := os.WriteFile(candidate.SSHKeyFile, []byte("ssh-ed25519 test"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(t.Context(), candidate, needs); err == nil || !strings.Contains(err.Error(), "refusing existing") {
		t.Fatal(err)
	}
}

func TestReapply(t *testing.T) {
	d := fakeCLI(t)
	candidate := target
	candidate.SSHKeyFile = filepath.Join(d, "test.pub")
	if err := os.WriteFile(candidate.SSHKeyFile, []byte("ssh-ed25519 test"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEW", "yes")
	for range 2 {
		result, err := apply(t.Context(), candidate, needs, func(context.Context, string, string) (float64, error) { return .1, nil })
		if err != nil || !strings.Contains(result, "192.0.2.1") {
			t.Fatal(result, err)
		}
	}
	calls, err := os.ReadFile(os.Getenv("LOG"))
	if err != nil || strings.Count(string(calls), "deployment group create") != 1 {
		t.Fatal(err, string(calls))
	}
}

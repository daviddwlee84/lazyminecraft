package ops

import (
	"context"
	"fmt"
	"github.com/daviddwlee84/lazyminecraft/internal/host"
)

func (o Service) route(id, op string) error {
	from, to := o.From, id
	if op == "migrate" {
		from, to = id, o.To
	} else if !fullID.MatchString(o.Snapshot) {
		return fmt.Errorf("provide a full snapshot ID")
	}
	a, ok := o.Config.Servers[from]
	b, found := o.Config.Servers[to]
	if !ok || !found || from == to || !b.Accept || a.Edition != b.Edition || a.World != b.World || a.Version != b.Version || a.Fabric != b.Fabric {
		return fmt.Errorf("use two distinct registered servers with identical edition, world, version and loader; destination must accept EULA")
	}
	return nil
}
func (o Service) stop(ctx context.Context, id string, powerOff bool) (string, error) {
	action := "stop"
	if !powerOff {
		action = "retire"
	}
	snap, err := o.Host(ctx, o.Config, host.Request{ID: id, Action: action})
	if err != nil {
		return "", fmt.Errorf("stop not confirmed; host may still be billed: %w", err)
	}
	if !fullID.MatchString(snap) {
		return "", fmt.Errorf("missing verified snapshot; NOT deallocating, VM may still be billed")
	}
	a := o.Config.Hosts[o.Config.Servers[id].Host].Azure
	if !powerOff || a == nil {
		return snap, nil
	}
	if err = o.Deallocate(ctx, *a); err != nil {
		return "", fmt.Errorf("snapshot %s; VM may still be billed: %w", snap, err)
	}
	state, err := o.Power(ctx, *a)
	if err != nil || state != "PowerState/deallocated" {
		return "", fmt.Errorf("snapshot %s; VM may still be billed (%s, %v)", snap, state, err)
	}
	return snap + "\n" + state + "; storage and IP charges may continue", nil
}
func (o Service) migrate(ctx context.Context, id string) (string, error) {
	req := host.Request{ID: o.To, Action: "preflight", From: id}
	if _, err := o.Host(ctx, o.Config, req); err != nil {
		return "", err
	}
	snap, err := o.stop(ctx, id, false)
	if err != nil {
		return "", err
	}
	req.Action = "restore"
	req.Snapshot = snap
	result, err := o.Host(ctx, o.Config, req)
	if err != nil {
		return "", fmt.Errorf("source retired; snapshot %s; rollback or retry on an empty destination: %w", snap, err)
	}
	return result + "\nSource retired but still allocated. Snapshot: " + snap + "\nConfirm cutover with: lazyminecraft start " + o.To + " --yes", nil
}

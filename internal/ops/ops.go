// Package ops is the common CLI and terminal operation boundary.
package ops

import (
	"context"
	"fmt"
	"github.com/daviddwlee84/lazyminecraft/internal/azure"
	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/host"
	"github.com/daviddwlee84/lazyminecraft/internal/world"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

type Service struct {
	requireNew                 bool
	Config                     config.Config
	Needs                      azure.Needs
	Source, From, To, Snapshot string
	Index                      int
	Host                       func(context.Context, config.Config, host.Request) (string, error)
	Power                      func(context.Context, azure.Target) (string, error)
	Deallocate                 func(context.Context, azure.Target) error
}

func New(c config.Config) Service {
	return Service{Config: c, Needs: azure.Needs{Players: 5, View: 10, Hours: 60, WorldGiB: 4}, Host: host.Run, Power: azure.Power, Deallocate: azure.Deallocate}
}
func (o Service) Target(id string) string {
	s := o.Config.Servers[id]
	h := o.Config.Hosts[s.Host]
	name := h.SSH
	if name == "" {
		name = "local"
	}
	if a := h.Azure; a != nil {
		name += fmt.Sprintf(" [%s/%s/%s]", a.Subscription, a.Group, a.VM)
	}
	return name + ":" + s.Dir
}
func record(id, op, state string) {
	dir := config.Root("STATE")
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, id+".log"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err == nil {
		defer f.Close()
		fmt.Fprintln(f, time.Now().UTC().Format(time.RFC3339), op, state)
	}
}
func (o Service) Run(ctx context.Context, id, op string, preview bool) (out string, err error) {
	s, ok := o.Config.Servers[id]
	if !ok {
		return "", fmt.Errorf("unknown server %q", id)
	}
	h := o.Config.Hosts[s.Host]
	a := h.Azure
	if (op == "azure plan" || op == "azure apply") && a == nil {
		return "", fmt.Errorf("no Azure target")
	}
	n := o.Needs
	n.Edition = s.Edition
	var major, minor, patch int
	fmt.Sscanf(s.Version, "%d.%d.%d", &major, &minor, &patch)
	n.NetherNet = s.Edition == "bedrock" && (major > 1 || (major == 1 && (minor > 26 || (minor == 26 && patch >= 50))))
	n.Modded = n.Modded || s.Fabric
	if op == "azure plan" {
		r, err := azure.Plan(ctx, *a, n)
		if err != nil {
			return "", err
		}
		return r.String(), nil
	}
	plan := fmt.Sprintf("%s %s (%s %s, %s) on %s; repository %s", op, id, s.Edition, s.Version, s.World, o.Target(id), s.Repo)
	switch op {
	case "deploy", "start", "import", "restore":
		if !s.Accept {
			return "", fmt.Errorf("review Minecraft EULA and set accept_eula = true first")
		}
	case "stop", "migrate":
		plan += "; require 0 players → stop → verify full snapshot"
		if a != nil && op == "stop" {
			plan += " → deallocate VM (storage and IP charges remain)"
		}
	case "azure apply":
		plan += fmt.Sprintf("; create BILLABLE resources in %s, storage %s, SSH %s, game %s", a.Region, a.Storage, a.AdminCIDR, a.GameCIDR)
	case "status", "backup list":
	default:
		return "", fmt.Errorf("unsupported action: %s", op)
	}
	if op == "import" {
		if o.Source == "" || o.Index < 0 {
			return "", fmt.Errorf("provide world source and nonnegative index")
		}
		plan += "; isolated boot from " + o.Source
	}
	if op == "restore" || op == "migrate" {
		if err := o.route(id, op); err != nil {
			return "", err
		}
		if op == "restore" {
			plan += "; snapshot " + o.Snapshot + " from " + o.From
		} else {
			plan += " → retire source and test on " + o.Target(o.To) + "; VM remains allocated"
		}
	}
	if preview {
		return plan, nil
	}
	if op != "status" && op != "backup list" {
		record(id, op, "started")
		defer func() {
			state := "completed"
			if err != nil {
				state = "failed-or-unknown"
			}
			record(id, op, state)
		}()
	}
	if op == "azure apply" {
		return azure.Apply(ctx, *a, n)
	}
	prefix := ""
	if a != nil && (op == "start" || op == "status") {
		p, e := o.Power(ctx, *a)
		if e != nil {
			return "", e
		}
		if op == "status" {
			if p != "PowerState/running" {
				if p != "PowerState/deallocated" {
					p += " (may still be billed)"
				}
				return p, nil
			}
			prefix = p + "\n"
		} else {
			if p != "PowerState/running" {
				if e = azure.Start(ctx, *a); e != nil {
					return "", e
				}
			}
			if e = host.Wait(ctx, h.SSH); e != nil {
				return "", e
			}
		}
	}
	req := host.Request{ID: id, Action: op, RequireNew: o.requireNew, From: o.From, Snapshot: o.Snapshot}
	switch op {
	case "stop":
		return o.stop(ctx, id, true)
	case "migrate":
		return o.migrate(ctx, id)
	case "import":
		b, e := world.Prepare(ctx, o.Source)
		if e != nil {
			return "", e
		}
		defer b.Close()
		w, e := b.Select(o.Index, s.Edition, s.Version)
		if e != nil {
			return "", e
		}
		req.WorldPath = w.Root
	}
	result, err := o.Host(ctx, o.Config, req)
	if err != nil {
		return "", err
	}
	if op == "start" || op == "deploy" {
		port := "25565/tcp"
		if s.Edition == "bedrock" {
			port = "19132/udp"
			if n.NetherNet {
				port = "19132/tcp+udp"
			}
		}
		if s.Port != 0 {
			port = fmt.Sprintf("%d%s", s.Port, port[5:])
		}
		address := h.SSH
		if address == "" {
			address = "127.0.0.1"
		}
		result += "\n" + address + ":" + port
	}
	return prefix + result, nil
}

var fullID = regexp.MustCompile(`^[a-f0-9]{64}$`)

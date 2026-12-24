package cli

import (
	"encoding/json"
	"fmt"
	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
	"github.com/daviddwlee84/lazyminecraft/internal/tui"
	"github.com/daviddwlee84/lazyminecraft/internal/world"
	"github.com/spf13/cobra"
	"golang.org/x/term"
	"os"
	"sort"
	"strings"
)

func Root() *cobra.Command {
	var path string
	var machine, preview, yes bool
	root := &cobra.Command{Use: "lazyminecraft", Short: "Manage registered Java and Bedrock worlds", Args: cobra.NoArgs, SilenceUsage: true, SilenceErrors: true}
	root.Version = buildVersion()
	root.AddCommand(upgradeCommand(&machine))
	flags := root.PersistentFlags()
	flags.StringVar(&path, "config", "", "XDG TOML registry override")
	flags.BoolVar(&machine, "json", false, "output JSON without prompts")
	flags.BoolVar(&preview, "dry-run", false, "preview mutations without applying")
	flags.BoolVar(&yes, "yes", false, "approve this write")
	emit := func(cmd *cobra.Command, value any) error {
		if machine {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(value)
		}
		fmt.Fprintln(cmd.OutOrStdout(), value)
		return nil
	}
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if machine || preview || yes {
			return fmt.Errorf("specify a command")
		}
		if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
			return cmd.Help()
		}
		c, err := config.Load(path, false)
		if err != nil {
			return err
		}
		o := ops.New(c)
		var rows []tui.Server
		for id, s := range c.Servers {
			rows = append(rows, tui.Server{ID: id, Edition: s.Edition, World: s.World, Target: o.Target(id), Backup: s.Repo})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
		return tui.Run(cmd.Context(), rows, o.Run, o.Panel, o.Invite, o)
	}
	group := func(name, short string) *cobra.Command {
		cmd := &cobra.Command{Use: name, Short: short}
		root.AddCommand(cmd)
		return cmd
	}
	servers := group("servers", "Manage the server registry")
	worlds := group("world", "Inspect or import a stopped world copy")
	cloud := group("azure", "Estimate or create dedicated infrastructure")
	addCosts(cloud, &path, &machine, &preview)
	addShare(root, &path, &machine, &preview)
	addAdmin(root, &path, &machine, &preview, &yes)
	addLive(root, &path, &machine, &preview, &yes)
	backup := group("backup", "Review snapshots or download a world archive")
	addManager(backup, &path, &machine, &preview, &yes)
	addDownload(backup, &path, &machine, &preview)
	servers.AddCommand(&cobra.Command{Use: "list", Short: "List registered servers without connecting", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		c, e := config.Load(path, false)
		if e != nil {
			return e
		}
		if machine {
			return emit(cmd, c.Servers)
		}
		var rows []string
		for id, s := range c.Servers {
			rows = append(rows, fmt.Sprintf("%s  %s %s  %s:%s", id, s.Edition, s.Version, s.Host, s.Dir))
		}
		sort.Strings(rows)
		return emit(cmd, strings.Join(rows, "\n"))
	}})
	var s config.Server
	add := &cobra.Command{Use: "add ID", Short: "Register a server on local or a configured host", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		c, e := config.Load(path, true)
		if e != nil {
			return e
		}
		id := args[0]
		if s.PasswordFile == "" {
			s.PasswordFile = s.Dir + ".password"
		}
		if s.Repo == "" {
			s.Repo = s.Dir + ".restic"
			if c.Hosts[s.Host].Azure != nil {
				s.Repo = "azure:backups:/" + id
			}
		}
		if e = c.Add(path, id, s, preview || !yes); e != nil {
			return e
		}
		if !preview && !yes {
			return fmt.Errorf("use --yes to register %s in %s", id, config.Path(path))
		}
		return emit(cmd, fmt.Sprintf("%s: %s:%s (preview=%t)", id, s.Host, s.Dir, preview))
	}}
	f := add.Flags()
	f.StringVar(&s.Host, "host", "local", "host ID")
	f.StringVar(&s.Dir, "dir", "", "absolute server directory")
	f.StringVar(&s.Version, "version", "", "exact game version")
	f.StringVar(&s.Edition, "edition", "", "java or bedrock")
	f.StringVar(&s.World, "world", "world", "world directory name")
	f.StringVar(&s.Players, "players", "", "comma-separated allowlist")
	f.StringVar(&s.PublicIP, "public-ip", "", "advertised Bedrock IPv4 on non-Azure SSH hosts")
	f.IntVar(&s.Port, "port", 0, "published game port (non-Azure only)")
	f.BoolVar(&s.Fabric, "fabric", false, "enable Fabric on Java")
	f.BoolVar(&s.Accept, "accept-eula", false, "accept https://www.minecraft.net/eula")
	f.StringVar(&s.PasswordFile, "password-file", "", "external restic password file on host (default DIR.password)")
	f.StringVar(&s.Repo, "repository", "", "absolute restic path on host (default DIR.restic or Azure Blob)")
	servers.AddCommand(add)
	worlds.AddCommand(&cobra.Command{Use: "inspect SOURCE", Short: "Inspect a directory, ZIP, mcworld or gh: release", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if preview {
			return emit(cmd, "inspect "+args[0])
		}
		b, e := world.Prepare(cmd.Context(), args[0])
		if e != nil {
			return e
		}
		defer b.Close()
		return json.NewEncoder(cmd.OutOrStdout()).Encode(b.Worlds)
	}})
	action := func(parent *cobra.Command, use, op, short string, mutate bool) *cobra.Command {
		o := ops.New(config.Config{})
		cmd := &cobra.Command{Use: use, Short: short, Args: cobra.ExactArgs(len(strings.Fields(use)) - 1), RunE: func(cmd *cobra.Command, args []string) error {
			c, err := config.Load(path, false)
			if err != nil {
				return err
			}
			o.Config = c
			if op == "import" {
				o.Source = args[1]
			}
			id := args[0]
			if mutate && !yes && !preview {
				plan, err := o.Run(cmd.Context(), id, op, true)
				if err != nil {
					return err
				}
				return fmt.Errorf("%s; review and pass --yes", plan)
			}
			result, err := o.Run(cmd.Context(), id, op, preview)
			if err != nil {
				return err
			}
			if machine {
				var data any = result
				if op == "backup list" && !preview {
					if err = json.Unmarshal([]byte(result), &data); err != nil {
						return err
					}
				}
				return emit(cmd, map[string]any{"server": id, "action": op, "result": data, "preview": preview})
			}
			return emit(cmd, result)
		}}
		switch op {
		case "import":
			cmd.Flags().IntVar(&o.Index, "index", 0, "1-based choice from world inspect")
		case "migrate":
			cmd.Flags().StringVar(&o.To, "to", "", "empty registered destination")
		case "restore":
			cmd.Flags().StringVar(&o.From, "from", "", "source server ID")
			cmd.Flags().StringVar(&o.Snapshot, "snapshot", "", "full snapshot ID")
		case "azure plan", "azure apply":
			f := cmd.Flags()
			f.IntVar(&o.Needs.Players, "concurrent", 5, "peak players")
			f.IntVar(&o.Needs.View, "view", 10, "expected view distance")
			f.IntVar(&o.Needs.WorldGiB, "world-gib", 4, "world size")
			f.IntVar(&o.Needs.Hours, "hours", 60, "monthly compute hours")
			f.Float64Var(&o.Needs.Budget, "budget", 0, "USD monthly compute budget")
			f.BoolVar(&o.Needs.Modded, "modded", false, "heavy mods")
		}
		parent.AddCommand(cmd)
		return cmd
	}
	action(root, "status ID", "status", "Read power, players and backup status", false)
	action(root, "deploy ID", "deploy", "Deploy a new world or reconcile a managed stack", true)
	action(root, "start ID", "start", "Start a managed server and its VM", true)
	action(root, "stop ID", "stop", "Stop, verify a snapshot, then deallocate Azure", true)
	action(root, "restore ID", "restore", "Restore a full backup to a new target", true)
	action(root, "migrate ID", "migrate", "Retire the source and test a new destination", true)
	action(worlds, "import ID SOURCE", "import", "Stage a world and test boot privately", true)
	action(cloud, "plan ID", "azure plan", "Query Azure availability and retail prices", false)
	action(cloud, "apply ID", "azure apply", "Provision billable Azure resources", true)
	action(backup, "list ID", "backup list", "List snapshots in restic", false)
	return root
}

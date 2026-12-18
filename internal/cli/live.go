package cli

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/host"
	"github.com/spf13/cobra"
)

func addLive(root *cobra.Command, path *string, machine, preview, yes *bool) {
	var lines int
	var follow bool
	var service string
	logs := &cobra.Command{Use: "logs ID", Short: "Read or follow game or backup logs", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if lines < 0 || lines > 5000 || (service != "game" && service != "backup") || follow && *machine {
			return fmt.Errorf("use 0..5000 lines, service game or backup; --follow requires plain output")
		}
		c, e := config.Load(*path, false)
		if e != nil {
			return e
		}
		if _, ok := c.Servers[args[0]]; !ok {
			return fmt.Errorf("unknown server %q", args[0])
		}
		if *preview {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"server": args[0], "service": service, "lines": lines, "follow": follow, "preview": true})
		}
		r := host.Request{ID: args[0], Action: "logs", Service: service, Lines: lines, Follow: follow}
		if !*machine {
			r.Stream = cmd.OutOrStdout()
		}
		out, e := host.Run(cmd.Context(), c, r)
		if e != nil {
			return e
		}
		if *machine {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]string{"logs": out})
		}
		return nil
	}}
	logs.Flags().IntVarP(&lines, "tail", "n", 80, "number of recent lines")
	logs.Flags().BoolVarP(&follow, "follow", "f", false, "stream until interrupted")
	logs.Flags().StringVar(&service, "service", "game", "game or backup")
	list := &cobra.Command{Use: "allowlist", Short: "Inspect or edit a managed Bedrock server's live allowlist"}
	for _, verb := range []string{"list", "add", "remove"} {
		use := verb + " ID"
		if verb != "list" {
			use += " GAMERTAG"
		}
		list.AddCommand(&cobra.Command{Use: use, Args: cobra.ExactArgs(len(strings.Fields(use)) - 1), RunE: func(cmd *cobra.Command, args []string) error {
			c, e := config.Load(*path, false)
			if e != nil {
				return e
			}
			s, ok := c.Servers[args[0]]
			if !ok || s.Edition != "bedrock" {
				return fmt.Errorf("select a registered Bedrock server")
			}
			r := host.Request{ID: args[0], Action: "allowlist " + verb}
			if verb != "list" {
				r.Player = args[1]
				if !regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_ ]{0,31}$`).MatchString(r.Player) || r.Player != strings.TrimSpace(r.Player) {
					return fmt.Errorf("invalid Gamertag")
				}
				if !*yes && !*preview {
					return fmt.Errorf("review %s %s on %s and retry with --yes", verb, r.Player, r.ID)
				}
			}
			if *preview {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"server": r.ID, "action": r.Action, "player": r.Player, "preview": true})
			}
			out, e := host.Run(cmd.Context(), c, r)
			if e != nil {
				return e
			}
			var names []string
			if e = json.Unmarshal([]byte(out), &names); e != nil {
				return e
			}
			if *machine {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(names)
			}
			fmt.Fprintln(cmd.OutOrStdout(), strings.Join(names, "\n"))
			return nil
		}})
	}
	root.AddCommand(logs, list)
}

package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
	"github.com/spf13/cobra"
)

func addAdmin(root *cobra.Command, path *string, machine, preview, yes *bool) {
	settings := &cobra.Command{Use: "config", Short: "Read and edit supported server.properties settings"}
	root.AddCommand(settings)
	add := func(parent *cobra.Command, use, action, help string) {
		cmd := &cobra.Command{Use: use, Short: help, Args: cobra.ExactArgs(len(strings.Fields(use)) - 1), RunE: func(cmd *cobra.Command, args []string) error {
			c, e := config.Load(*path, false)
			if e != nil {
				return e
			}
			arg := ""
			if len(args) > 1 {
				arg = args[1]
			}
			missing := action != "config show" && !*preview && !*yes
			out, e := ops.New(c).Admin(cmd.Context(), args[0], action, arg, *preview || missing)
			if e != nil {
				return e
			}
			if missing {
				return fmt.Errorf("%s\nReview and pass --yes to apply", out)
			}
			if *machine {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"server": args[0], "action": action, "preview": *preview, "result": out})
			}
			fmt.Fprintln(cmd.OutOrStdout(), out)
			return nil
		}}
		parent.AddCommand(cmd)
	}
	add(root, "op ID PLAYER", "op", "Grant operator to one player")
	add(root, "deop ID PLAYER", "deop", "Revoke operator from one player")
	add(root, "command ID LINE", "command", "Send a quoted game-console command, e.g. 'time set day'")
	add(settings, "show ID", "config show", "Read selected settings on disk (not runtime state)")
	add(settings, "set ID KEY=VALUE", "config set", "Back up and edit one property; restart separately")
}

package cli

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/daviddwlee84/lazyminecraft/internal/azure"
	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/spf13/cobra"
)

func addCosts(cloud *cobra.Command, path *string, machine, preview *bool) {
	var ceiling float64
	cmd := &cobra.Command{Use: "costs ID", Short: "Read this UTC month's subscription-wide actuals and forecast (not credit balance)", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		var limit *float64
		if cmd.Flags().Changed("limit") {
			if ceiling < 0 || math.IsInf(ceiling, 0) || math.IsNaN(ceiling) {
				return fmt.Errorf("--limit must be a finite nonnegative amount in the subscription's billing currency")
			}
			limit = &ceiling
		}
		c, err := config.Load(*path, false)
		if err != nil {
			return err
		}
		s, ok := c.Servers[args[0]]
		if !ok {
			return fmt.Errorf("unknown server %q", args[0])
		}
		t := c.Hosts[s.Host].Azure
		if t == nil || t.Subscription == "" {
			return fmt.Errorf("%s: missing Azure subscription", args[0])
		}
		var result any = "Read subscription-wide Azure costs and forecast for " + args[0] + " (no credit balance lookup)"
		if !*preview {
			r, err := azure.Costs(cmd.Context(), *t, limit)
			if err != nil {
				return err
			}
			result = r
		}
		if *machine {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"server": args[0], "action": "azure costs", "preview": *preview, "result": result})
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), result)
		return err
	}}
	cmd.Flags().Float64Var(&ceiling, "limit", 0, "optional monthly limit in billing currency; estimate only")
	cloud.AddCommand(cmd)
}

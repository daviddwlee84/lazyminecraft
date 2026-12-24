package cli

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
	"github.com/spf13/cobra"
)

func addManager(parent *cobra.Command, path *string, machine, preview, yes *bool) {
	actions := []struct{ name, description string }{
		{"catalog", "Browse server, restic, local or private github backups"},
		{"create", "Trigger an immediate world archive without stopping the game"},
		{"verify", "Verify a selected archive or full snapshot"},
		{"inspect", "Read world metadata or a full snapshot manifest"},
		{"upload", "Publish a local world archive to an explicitly configured private release repo"},
		{"restore", "Restore a selected backup to a different, unused server target"},
	}
	for _, a := range actions {
		q := ops.BackupRequest{Action: a.name, Source: "server"}
		cmd := &cobra.Command{Use: a.name + " ID", Short: a.description, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			c, e := config.Load(*path, false)
			if e != nil {
				return e
			}
			o := ops.New(c)
			need := (q.Action == "create" || q.Action == "restore" || q.Action == "upload") && !*preview && !*yes
			q.Preview = *preview || need
			r, e := o.Manage(cmd.Context(), args[0], q)
			if e != nil {
				return e
			}
			if need {
				return fmt.Errorf("%s\nReview and pass --yes to apply", r.Message)
			}
			out := cmd.OutOrStdout()
			if q.Action == "catalog" && !q.Preview {
				if *machine {
					return json.NewEncoder(out).Encode(r.Entries)
				}
				if len(r.Entries) == 0 {
					fmt.Fprintln(out, "No matching backups.")
					return nil
				}
				fmt.Fprintln(out, "UTC                   KIND     BYTES       REF")
				for _, b := range r.Entries {
					size := "-"
					if b.Size > 0 {
						size = fmt.Sprint(b.Size)
					}
					fmt.Fprintf(out, "%-21s %-8s %-11s %s\n", b.Time.UTC().Format(time.DateTime), b.Kind, size, b.Ref)
				}
				return nil
			}
			if *machine {
				return json.NewEncoder(out).Encode(r)
			}
			fmt.Fprintln(out, r.Message)
			return nil
		}}
		if a.name == "upload" {
			q.Source = "local"
		} else if a.name != "create" {
			cmd.Flags().StringVar(&q.Source, "source", "server", "server, restic, local, github")
		}
		if a.name != "catalog" && a.name != "create" {
			cmd.Flags().StringVar(&q.Ref, "ref", "", "exact REF from backup catalog")
		}
		if a.name == "restore" {
			cmd.Flags().StringVar(&q.To, "to", "", "unused registered destination ID")
		}
		parent.AddCommand(cmd)
	}
}

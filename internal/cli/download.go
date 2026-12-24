package cli

import (
	"encoding/json"
	"fmt"
	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
	"github.com/spf13/cobra"
)

func addDownload(parent *cobra.Command, path *string, machine, preview *bool) {
	var dir, source, ref string
	var fresh bool
	cmd := &cobra.Command{Use: "download ID", Short: "Download and verify a world from a reachable managed host", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		c, e := config.Load(*path, false)
		if e != nil {
			return e
		}
		var r ops.Download
		if ref == "" && source == "server" {
			r, e = ops.New(c).Download(cmd.Context(), args[0], dir, fresh, *preview)
		} else {
			if fresh {
				return fmt.Errorf("--fresh cannot be combined with a selected archive")
			}
			result, err := ops.New(c).Manage(cmd.Context(), args[0], ops.BackupRequest{Action: "download", Source: source, Ref: ref, Dir: dir, Preview: *preview})
			if err != nil {
				return err
			}
			if *preview {
				if *machine {
					return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
				}
				fmt.Fprintln(cmd.OutOrStdout(), result.Message)
				return nil
			}
			r = *result.File
		}
		if e != nil {
			return e
		}
		if *machine {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(r)
		}
		if r.Preview {
			fmt.Fprintf(cmd.OutOrStdout(), "Download %s to %s (trigger backup: %t; no overwrite)\n", args[0], r.Path, r.Fresh)
		} else {
			fmt.Fprintf(cmd.OutOrStdout(), "%s\n%d bytes · SHA-256 %s\n", r.Path, r.Size, r.Digest)
		}
		return nil
	}}
	cmd.Flags().StringVar(&source, "source", "server", "server, restic, github")
	cmd.Flags().StringVar(&ref, "ref", "", "exact REF from backup catalog (defaults to latest on server)")
	cmd.Flags().BoolVar(&fresh, "fresh", false, "trigger a new coordinated archive before download")
	cmd.Flags().StringVarP(&dir, "output-dir", "o", "", "destination directory (default ~/Downloads/lazyminecraft/ID)")
	parent.AddCommand(cmd)
}

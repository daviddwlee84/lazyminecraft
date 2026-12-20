package cli

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/daviddwlee84/lazyminecraft/internal/clipboard"
	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"github.com/daviddwlee84/lazyminecraft/internal/ops"
	"github.com/spf13/cobra"
	"golang.org/x/term"
	"os"
)

func addShare(root *cobra.Command, path *string, machine, preview *bool) {
	for _, name := range []string{"info", "yank"} {
		var endpoint bool
		short := "Print shareable Minecraft connection details"
		if name == "yank" {
			short = "Copy Minecraft connection details to the clipboard"
		}
		cmd := &cobra.Command{Use: name + " ID", Short: short, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			c, err := config.Load(*path, false)
			if err != nil {
				return err
			}
			i, err := ops.New(c).Invite(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			text := i.String()
			if endpoint {
				text = i.Endpoint()
			}
			if name == "yank" && !*preview {
				err = clipboard.Copy(cmd.Context(), text)
				if errors.Is(err, clipboard.NoDesktop) && term.IsTerminal(int(os.Stderr.Fd())) && cmd.ErrOrStderr() == os.Stderr {
					_, err = fmt.Fprintf(cmd.ErrOrStderr(), "\x1b]52;c;%s\a", base64.StdEncoding.EncodeToString([]byte(text)))
					if err == nil {
						fmt.Fprintln(cmd.ErrOrStderr(), "Sent OSC 52 clipboard request; requires terminal support.")
					}
				}
				if err != nil {
					return fmt.Errorf("clipboard unavailable: %w; use lazyminecraft info %s", err, args[0])
				}
			}
			if *machine {
				if endpoint {
					return json.NewEncoder(cmd.OutOrStdout()).Encode(i.Endpoint())
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(i)
			}
			fmt.Fprintln(cmd.OutOrStdout(), text)
			return nil
		}}
		cmd.Flags().BoolVarP(&endpoint, "endpoint", "e", false, "only host:port")
		root.AddCommand(cmd)
	}
}

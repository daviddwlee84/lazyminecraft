package cli

import (
	"encoding/json"
	"fmt"
	"github.com/spf13/cobra"
	"os/exec"
	"runtime/debug"
	"strings"
)

// Set only for release archives. go install embeds its own module version.
var version string

func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && strings.HasPrefix(info.Main.Version, "v") {
		return info.Main.Version
	}
	return "dev"
}
func upgradeCommand(machine *bool) *cobra.Command {
	var check bool
	cmd := &cobra.Command{Use: "upgrade", Short: "Show manual update instructions or check the latest release", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		latest := "not checked"
		if check {
			b, err := exec.CommandContext(c.Context(), "gh", "release", "view", "--repo", "daviddwlee84/lazyminecraft", "--json", "tagName", "--jq", ".tagName").Output()
			if err != nil {
				return fmt.Errorf("latest release unavailable (check gh): %w", err)
			}
			latest = strings.TrimSpace(string(b))
		}
		const hint = "Repeat your original install method: download the release for your platform or run go install github.com/daviddwlee84/lazyminecraft/cmd/lazyminecraft@latest. Verify the active executable with lazyminecraft --version."
		if *machine {
			return json.NewEncoder(c.OutOrStdout()).Encode(map[string]string{"installed": buildVersion(), "latest": latest, "instructions": hint})
		}
		fmt.Fprintf(c.OutOrStdout(), "Installed: %s • Latest: %s\n%s\n", buildVersion(), latest, hint)
		return nil
	}}
	cmd.Flags().BoolVar(&check, "check", false, "look up latest published tag with gh; never installs")
	return cmd
}

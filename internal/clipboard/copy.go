// Package clipboard delegates to the local desktop. The caller owns terminal fallback.
package clipboard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

var NoDesktop = errors.New("no desktop clipboard available")

func Copy(ctx context.Context, text string) error {
	var args []string
	switch {
	case os.Getenv("SSH_CONNECTION") != "":
		return NoDesktop
	case runtime.GOOS == "darwin":
		args = []string{"pbcopy"}
	case os.Getenv("WAYLAND_DISPLAY") != "":
		args = []string{"wl-copy"}
	case os.Getenv("DISPLAY") != "":
		args = []string{"xclip", "-selection", "clipboard"}
	default:
		return NoDesktop
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	if cmd.Err != nil {
		return NoDesktop
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

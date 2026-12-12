package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

type checkOutput []byte

func (b *checkOutput) Write(p []byte) (int, error) {
	const limit = 4096
	n := len(p)
	if n >= limit {
		*b = append((*b)[:0], p[n-limit:]...)
	} else {
		*b = append(*b, p...)
		if len(*b) > limit {
			*b = (*b)[len(*b)-limit:]
		}
	}
	return n, nil
}

// RunCheck accepts only user-entered arguments. Never interpret planner output
// as a command or interpolate it in a shell.
func RunCheck(ctx context.Context, dir, command string) (string, error) {
	args := strings.Fields(command)
	if len(args) == 0 {
		return "", errors.New("empty check command")
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	cmd.WaitDelay = 2 * time.Second
	var tail checkOutput
	cmd.Stdout, cmd.Stderr = &tail, &tail
	err := newAgentProcess(cmd).Run()
	return strings.TrimSpace(string(tail)), err
}

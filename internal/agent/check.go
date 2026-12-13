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

// splitCheckArgs splits user-entered arguments supporting single/double quotes
// and backslash escapes, without invoking a shell or interpreting pipes/redirections.
func splitCheckArgs(command string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inArg := false
	var quote rune
	escaped := false
	for _, r := range command {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
			inArg = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' {
				escaped = true
			} else {
				cur.WriteRune(r)
			}
		case r == '\\':
			escaped = true
			inArg = true
		case r == '\'' || r == '"':
			quote = r
			inArg = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	if escaped || quote != 0 {
		return nil, errors.New("unclosed quote in check command")
	}
	if inArg {
		args = append(args, cur.String())
	}
	if len(args) == 0 {
		return nil, errors.New("empty check command")
	}
	return args, nil
}

func newCheckCommand(ctx context.Context, dir, command string) (*exec.Cmd, error) {
	args, err := splitCheckArgs(command)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	// Inherit the user's environment so repositories using CGO or `go test -race` work as expected.
	cmd.Env = os.Environ()
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

// RunCheck accepts only user-entered arguments. Never interpret planner output
// as a command or interpolate it in a shell.
func RunCheck(ctx context.Context, dir, command string) (string, error) {
	cmd, err := newCheckCommand(ctx, dir, command)
	if err != nil {
		return "", err
	}
	var tail checkOutput
	cmd.Stdout, cmd.Stderr = &tail, &tail
	err = newAgentProcess(cmd).Run()
	return strings.TrimSpace(string(tail)), err
}

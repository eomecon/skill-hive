package hive

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// Runner executes external commands such as git and tar.
type Runner interface {
	Run(ctx context.Context, dir string, name string, args ...string) (string, error)
}

// ExecRunner invokes real OS commands via os/exec.
type ExecRunner struct {
	Stdin io.Reader
}

// Run executes name with args inside dir and returns trimmed combined stdout/stderr on error.
func (r ExecRunner) Run(ctx context.Context, dir string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if r.Stdin != nil {
		cmd.Stdin = r.Stdin
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(stdout.String())
		}
		if errMsg != "" {
			return stdout.String(), fmt.Errorf("%w: %s %s: %w (%s)", ErrCommandFailed, name, strings.Join(args, " "), err, errMsg)
		}
		return stdout.String(), fmt.Errorf("%w: %s %s: %w", ErrCommandFailed, name, strings.Join(args, " "), err)
	}
	return stdout.String(), nil
}

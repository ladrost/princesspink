// SPDX-License-Identifier: BSD-3-Clause

package releaseprep

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// CommandRunner executes external toolchain commands (such as go and git) inside
// a target directory without invoking a shell.
type CommandRunner interface {
	// Run executes program with args inside workDir and returns its standard output.
	Run(ctx context.Context, workDir string, extraEnv []string, program string, args ...string) ([]byte, error)
}

// ExecRunner implements [CommandRunner] using [os/exec.CommandContext] restricted
// to allow-listed toolchain binaries ("go" and "git").
type ExecRunner struct{}

// Run executes an allow-listed command ("go" or "git") directly with no shell.
func (ExecRunner) Run(ctx context.Context, workDir string, extraEnv []string, program string, args ...string) ([]byte, error) {
	var cmd *exec.Cmd
	switch program {
	case "go":
		// #nosec G204 -- program is allow-listed and args are constructed internally without a shell.
		cmd = exec.CommandContext(ctx, "go", args...)
	case "git":
		// #nosec G204 -- program is allow-listed and args are constructed internally without a shell.
		cmd = exec.CommandContext(ctx, "git", args...)
	default:
		return nil, fmt.Errorf("unsupported command %q (only go and git are permitted)", program)
	}

	if workDir != "" {
		cmd.Dir = workDir
	}
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errDetail := strings.TrimSpace(stderr.String())
		if errDetail == "" {
			errDetail = strings.TrimSpace(stdout.String())
		}
		if errDetail != "" {
			return stdout.Bytes(), fmt.Errorf("%s %s (in %s): %w: %s", program, strings.Join(args, " "), workDir, err, errDetail)
		}
		return stdout.Bytes(), fmt.Errorf("%s %s (in %s): %w", program, strings.Join(args, " "), workDir, err)
	}
	return stdout.Bytes(), nil
}

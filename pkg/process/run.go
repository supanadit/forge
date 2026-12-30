// Package process runs external commands in their own process group with
// bounded output capture and full-group cancellation.
package process

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
)

const defaultTailLines = 50

// Spec configures how a command is executed.
type Spec struct {
	Dir     string
	Env     []string
	Verbose bool
	Stdout  io.Writer
	Stderr  io.Writer
}

// Run executes cmd according to spec, capturing up to defaultTailLines lines
// of output and killing the entire process group if ctx is cancelled.
func Run(ctx context.Context, cmd *exec.Cmd, spec Spec) ([]byte, error) {
	if spec.Dir != "" {
		cmd.Dir = spec.Dir
	}
	if len(spec.Env) > 0 {
		cmd.Env = spec.Env
	}
	if spec.Verbose {
		return Stream(ctx, cmd, spec.Stdout, spec.Stderr)
	}
	return Quiet(ctx, cmd)
}

// Quiet runs cmd in its own process group, capturing the last lines of
// combined stdout/stderr without streaming to the terminal.
func Quiet(ctx context.Context, cmd *exec.Cmd) ([]byte, error) {
	setProcessGroup(cmd)
	tw := newTailWriter(defaultTailLines)
	if cmd.Stdout == nil {
		cmd.Stdout = tw
	}
	if cmd.Stderr == nil {
		cmd.Stderr = tw
	}
	return waitGroup(ctx, cmd, tw)
}

// Stream runs cmd in its own process group, streaming stdout/stderr to the
// supplied writers (defaulting to os.Stdout/os.Stderr) while retaining the
// last lines for error context.
func Stream(ctx context.Context, cmd *exec.Cmd, stdout, stderr io.Writer) ([]byte, error) {
	setProcessGroup(cmd)
	tw := newTailWriter(defaultTailLines)
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	cmd.Stdout = io.MultiWriter(stdout, tw)
	cmd.Stderr = io.MultiWriter(stderr, tw)
	return waitGroup(ctx, cmd, tw)
}

func waitGroup(ctx context.Context, cmd *exec.Cmd, tw *tailWriter) ([]byte, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return tw.Bytes(), err
	case <-ctx.Done():
		killGroup(cmd)
		<-done
		return tw.Bytes(), ctx.Err()
	}
}

func setProcessGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

type tailWriter struct {
	mu       sync.Mutex
	maxLines int
	lines    []string
	partial  bytes.Buffer
}

func newTailWriter(maxLines int) *tailWriter {
	return &tailWriter{maxLines: maxLines}
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.partial.Write(p)
	for {
		line, err := t.partial.ReadString('\n')
		if len(line) == 0 && err == io.EOF {
			break
		}
		if err == io.EOF {
			t.partial.WriteString(line)
			break
		}
		t.lines = append(t.lines, strings.TrimSuffix(line, "\n"))
		if len(t.lines) > t.maxLines {
			t.lines = t.lines[len(t.lines)-t.maxLines:]
		}
	}
	return len(p), nil
}

func (t *tailWriter) Bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.partial.Len() == 0 {
		return []byte(strings.Join(t.lines, "\n"))
	}
	return []byte(strings.Join(append(t.lines, t.partial.String()), "\n"))
}

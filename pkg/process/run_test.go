package process

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQuiet_CancelReturnsCtxErr(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.Command("sleep", "30")
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	_, err := Quiet(ctx, cmd)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestQuiet_KillsGrandchildProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.Command("sh", "-c", "sleep 300")
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	_, err := Quiet(ctx, cmd)
	assert.ErrorIs(t, err, context.Canceled)

	time.Sleep(200 * time.Millisecond)
	out, err := exec.Command("sh", "-c", `ps -eo cmd | grep -c "[s]leep 300" || true`).Output()
	require.NoError(t, err)
	assert.Equal(t, "0", strings.TrimSpace(string(out)), "expected no leaked sleep process")
}

func TestRun_StreamAndQuiet(t *testing.T) {
	var stdout bytes.Buffer
	out, err := Run(context.Background(), exec.Command("echo", "hi"), Spec{
		Verbose: true,
		Stdout:  &stdout,
		Stderr:  &stdout,
	})
	require.NoError(t, err)
	assert.Equal(t, "hi\n", stdout.String())
	assert.Equal(t, "hi", string(out))
}

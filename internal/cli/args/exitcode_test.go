package args

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/supanadit/forge/domain"
)

func TestExitCode(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{domain.ErrManifestNotFound, 2},
		{domain.ErrInvalidManifest, 3},
		{domain.ErrCircularDependency, 4},
		{domain.ErrUnknownDependency, 5},
		{domain.ErrDuplicateStep, 6},
		{domain.ErrStepFailed, 7},
		{context.DeadlineExceeded, 1},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, ExitCode(c.err), "ExitCode(%v)", c.err)
	}
}

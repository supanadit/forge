package disk

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
)

func TestDetectStrategy(t *testing.T) {
	cases := []struct {
		file string
		want domain.BuildStrategy
	}{
		{"CMakeLists.txt", domain.BuildStrategyCMake},
		{"meson.build", domain.BuildStrategyMeson},
		{"configure", domain.BuildStrategyConfigure},
		{"Makefile", domain.BuildStrategyMake},
	}
	for _, c := range cases {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, c.file), nil, 0o644))
		assert.Equal(t, c.want, detectStrategy(dir), c.file)
	}
}

func TestCompileRepository_BuildNone(t *testing.T) {
	dir := t.TempDir()
	res, err := NewCompileRepository().Build(context.Background(), domain.CompileRequest{
		Spec:      domain.BuildSpec{Strategy: domain.BuildStrategyNone},
		SourceDir: dir,
	})
	require.NoError(t, err)
	assert.Equal(t, dir, res.BuildDir)
	assert.Equal(t, domain.BuildStrategyNone, res.Strategy)
}

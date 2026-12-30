package topo

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSort_LinearChain(t *testing.T) {
	plan, err := Sort([]Node{
		{Name: "a"},
		{Name: "b", Deps: []string{"a"}},
		{Name: "c", Deps: []string{"b"}},
	})
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"a"}, {"b"}, {"c"}}, plan.Levels)
	assert.Equal(t, []string{"a", "b", "c"}, plan.Order)
}

func TestSort_IndependentAndDiamond(t *testing.T) {
	plan, err := Sort([]Node{
		{Name: "z"},
		{Name: "a"},
		{Name: "m"},
	})
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"a", "m", "z"}}, plan.Levels)

	diamond, err := Sort([]Node{
		{Name: "root"},
		{Name: "l", Deps: []string{"root"}},
		{Name: "r", Deps: []string{"root"}},
		{Name: "leaf", Deps: []string{"l", "r"}},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"root"}, diamond.Levels[0])
	assert.ElementsMatch(t, []string{"l", "r"}, diamond.Levels[1])
	assert.Equal(t, []string{"leaf"}, diamond.Levels[2])
}

func TestSort_Errors(t *testing.T) {
	_, err := Sort([]Node{{Name: "a", Deps: []string{"b"}}, {Name: "b", Deps: []string{"a"}}})
	assert.ErrorIs(t, err, ErrCycle)

	_, err = Sort([]Node{{Name: "a", Deps: []string{"a"}}})
	assert.ErrorIs(t, err, ErrCycle)

	_, err = Sort([]Node{{Name: "a", Deps: []string{"ghost"}}})
	assert.ErrorIs(t, err, ErrUnknownDep)

	_, err = Sort([]Node{{Name: "a"}, {Name: "a"}})
	assert.ErrorIs(t, err, ErrDuplicateNode)

	plan, err := Sort(nil)
	require.NoError(t, err)
	assert.Empty(t, plan.Levels)
	assert.Empty(t, plan.Order)
}

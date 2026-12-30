package version

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCompare(t *testing.T) {
	assert.True(t, Compare("13.5", "17") < 0)
	assert.True(t, Compare("17", "13.5") > 0)
	assert.Equal(t, 0, Compare("13.5", "13.5"))
	assert.True(t, Compare("v3.4.1", "3.4.0") > 0)
	assert.Equal(t, 0, Compare("13.5", "13.5.0"))
}

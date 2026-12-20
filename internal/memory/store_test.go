package memory

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEscapeLikePattern(t *testing.T) {
	assert.Equal(t, `100\%\_done\\ok`, escapeLikePattern(`100%_done\ok`))
	assert.Equal(t, `hello world`, escapeLikePattern(`hello world`))
	assert.Equal(t, `'' OR 1=1 --`, escapeLikePattern(`'' OR 1=1 --`))
}

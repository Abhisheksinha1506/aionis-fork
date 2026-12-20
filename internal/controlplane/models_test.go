package controlplane

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateAndHashAPIKey(t *testing.T) {
	raw1, prefix1, hash1, err := GenerateAPIKey()
	require.NoError(t, err)
	raw2, _, hash2, err := GenerateAPIKey()
	require.NoError(t, err)

	assert.True(t, strings.HasPrefix(raw1, "aionis_live_"))
	assert.True(t, HasSupportedAPIKeyPrefix(raw1))
	assert.True(t, HasSupportedAPIKeyPrefix("aionis_live_legacy123"))
	assert.False(t, HasSupportedAPIKeyPrefix("sk_other_123"))
	assert.Len(t, raw1, len(APIKeyPrefix)+48) // 24 random bytes hex-encoded
	assert.True(t, strings.HasPrefix(raw1, prefix1))
	assert.Len(t, hash1, 64) // SHA-256 hex
	assert.Equal(t, hash1, HashAPIKey(raw1))
	assert.NotEqual(t, raw1, raw2)
	assert.NotEqual(t, hash1, hash2)
}

func TestIsValidPlanTier(t *testing.T) {
	assert.True(t, IsValidPlanTier("free"))
	assert.True(t, IsValidPlanTier("PRO"))
	assert.True(t, IsValidPlanTier("enterprise"))
	assert.True(t, IsValidPlanTier("oss"))
	assert.False(t, IsValidPlanTier("platinum"))
}

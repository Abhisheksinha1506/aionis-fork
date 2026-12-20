package metering

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestQuotaForPlan(t *testing.T) {
	free := QuotaForPlan("free")
	assert.Equal(t, int64(10000), free.MaxMessages)
	assert.Equal(t, int64(2500), free.MaxMonthlyEpisodes)
	assert.Equal(t, 60, free.RequestsPerMinute)

	pro := QuotaForPlan("pro")
	assert.Equal(t, int64(250000), pro.MaxMessages)
	assert.Equal(t, int64(50000), pro.MaxMonthlyEpisodes)
	assert.Equal(t, 600, pro.RequestsPerMinute)

	oss := QuotaForPlan("oss")
	assert.Equal(t, int64(0), oss.MaxMessages)
	assert.Equal(t, 0, oss.RequestsPerMinute)
}

func TestRateLimiter(t *testing.T) {
	now := time.Now()
	rl := NewRateLimiter()
	rl.nowFn = func() time.Time { return now }

	assert.True(t, rl.Allow("proj-1", 2))
	assert.True(t, rl.Allow("proj-1", 2))
	assert.False(t, rl.Allow("proj-1", 2))

	// Different project has independent bucket
	assert.True(t, rl.Allow("proj-2", 2))

	// Advance past 1 minute window
	now = now.Add(61 * time.Second)
	assert.True(t, rl.Allow("proj-1", 2))

	// Unlimited (limit <= 0)
	assert.True(t, rl.Allow("proj-1", 0))
}

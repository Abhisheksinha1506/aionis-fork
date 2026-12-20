package metering

import (
	"context"
	"strings"
	"sync"
	"time"
)

// PlanQuota defines the resource limits for a plan tier.
// A limit <= 0 indicates unlimited.
type PlanQuota struct {
	PlanTier           string `json:"plan_tier"`
	MaxMessages        int64  `json:"max_messages"`
	MaxMonthlyEpisodes int64  `json:"max_monthly_episodes"`
	RequestsPerMinute  int    `json:"requests_per_minute"`
}

// UsageSummary holds current usage counters for a project.
type UsageSummary struct {
	ProjectID       string `json:"project_id"`
	TotalMessages   int64  `json:"total_messages"`
	MonthlyEpisodes int64  `json:"monthly_episodes"`
	MonthlySearches int64  `json:"monthly_searches"`
	DailyMessages   int64  `json:"daily_messages"`
	DailyEpisodes   int64  `json:"daily_episodes"`
	DailySearches   int64  `json:"daily_searches"`
}

// Store defines usage tracking and quota lookup operations.
type Store interface {
	GetProjectUsage(ctx context.Context, projectID string) (*UsageSummary, error)
	IncrementDailyUsage(ctx context.Context, projectID string, messagesDelta, episodesDelta, searchDelta int64) error
}

// QuotaForPlan returns the PlanQuota for a given plan tier.
func QuotaForPlan(planTier string) PlanQuota {
	switch strings.ToLower(strings.TrimSpace(planTier)) {
	case "free":
		return PlanQuota{
			PlanTier:           "free",
			MaxMessages:        10000,
			MaxMonthlyEpisodes: 2500,
			RequestsPerMinute:  60,
		}
	case "pro":
		return PlanQuota{
			PlanTier:           "pro",
			MaxMessages:        250000,
			MaxMonthlyEpisodes: 50000,
			RequestsPerMinute:  600,
		}
	case "enterprise":
		return PlanQuota{
			PlanTier:           "enterprise",
			MaxMessages:        0,
			MaxMonthlyEpisodes: 0,
			RequestsPerMinute:  0,
		}
	default:
		// OSS / self-hosted default: unrestricted
		return PlanQuota{
			PlanTier:           "oss",
			MaxMessages:        0,
			MaxMonthlyEpisodes: 0,
			RequestsPerMinute:  0,
		}
	}
}

type windowBucket struct {
	windowStart time.Time
	count       int
}

// RateLimiter enforces per-project requests-per-minute limits in memory.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*windowBucket
	nowFn   func() time.Time
}

// NewRateLimiter creates a new per-project RateLimiter.
func NewRateLimiter() *RateLimiter {
	return &RateLimiter{
		buckets: make(map[string]*windowBucket),
		nowFn:   time.Now,
	}
}

// Allow checks whether projectID is within its requests-per-minute limit.
// If limit <= 0, the request is always allowed.
func (rl *RateLimiter) Allow(projectID string, limit int) bool {
	if limit <= 0 {
		return true
	}

	now := rl.nowFn()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	b, exists := rl.buckets[projectID]
	if !exists || now.Sub(b.windowStart) >= time.Minute {
		rl.buckets[projectID] = &windowBucket{
			windowStart: now,
			count:       1,
		}
		return true
	}

	if b.count >= limit {
		return false
	}

	b.count++
	return true
}

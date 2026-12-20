package metering

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// PostgresStore implements Store using PostgreSQL.
type PostgresStore struct {
	db *bun.DB
}

// NewPostgresStore creates a new PostgreSQL metering store.
func NewPostgresStore(db *bun.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

// GetProjectUsage returns total stored messages and monthly/daily usage counters for projectID.
func (s *PostgresStore) GetProjectUsage(ctx context.Context, projectID string) (*UsageSummary, error) {
	projUUID, err := uuid.Parse(strings.TrimSpace(projectID))
	if err != nil {
		return nil, fmt.Errorf("invalid project_id: %w", err)
	}

	var totalMessages int64
	err = s.db.NewSelect().
		TableExpr("messages").
		ColumnExpr("COUNT(*)").
		Where("project_id = ? AND deleted_at IS NULL", projUUID).
		Scan(ctx, &totalMessages)
	if err != nil {
		return nil, fmt.Errorf("failed to count project messages: %w", err)
	}

	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	today := now.Format("2006-01-02")

	var monthly struct {
		Episodes int64 `bun:"episodes"`
		Searches int64 `bun:"searches"`
	}
	err = s.db.NewSelect().
		TableExpr("project_usage_daily").
		ColumnExpr("COALESCE(SUM(episodes_created), 0) AS episodes, COALESCE(SUM(search_queries), 0) AS searches").
		Where("project_id = ? AND usage_date >= ?", projUUID, monthStart).
		Scan(ctx, &monthly)
	if err != nil {
		return nil, fmt.Errorf("failed to query monthly usage: %w", err)
	}

	var daily struct {
		Messages int64 `bun:"messages"`
		Episodes int64 `bun:"episodes"`
		Searches int64 `bun:"searches"`
	}
	err = s.db.NewSelect().
		TableExpr("project_usage_daily").
		ColumnExpr("COALESCE(SUM(messages_created), 0) AS messages, COALESCE(SUM(episodes_created), 0) AS episodes, COALESCE(SUM(search_queries), 0) AS searches").
		Where("project_id = ? AND usage_date = ?", projUUID, today).
		Scan(ctx, &daily)
	if err != nil {
		return nil, fmt.Errorf("failed to query daily usage: %w", err)
	}

	return &UsageSummary{
		ProjectID:       projUUID.String(),
		TotalMessages:   totalMessages,
		MonthlyEpisodes: monthly.Episodes,
		MonthlySearches: monthly.Searches,
		DailyMessages:   daily.Messages,
		DailyEpisodes:   daily.Episodes,
		DailySearches:   daily.Searches,
	}, nil
}

// IncrementDailyUsage atomically increments today's usage counters for projectID.
func (s *PostgresStore) IncrementDailyUsage(ctx context.Context, projectID string, messagesDelta, episodesDelta, searchDelta int64) error {
	if messagesDelta == 0 && episodesDelta == 0 && searchDelta == 0 {
		return nil
	}
	projUUID, err := uuid.Parse(strings.TrimSpace(projectID))
	if err != nil {
		return fmt.Errorf("invalid project_id: %w", err)
	}

	today := time.Now().UTC().Format("2006-01-02")
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO project_usage_daily (project_id, usage_date, messages_created, episodes_created, search_queries)
		VALUES (?, ?::date, ?, ?, ?)
		ON CONFLICT (project_id, usage_date) DO UPDATE SET
			messages_created = project_usage_daily.messages_created + EXCLUDED.messages_created,
			episodes_created = project_usage_daily.episodes_created + EXCLUDED.episodes_created,
			search_queries = project_usage_daily.search_queries + EXCLUDED.search_queries
	`, projUUID, today, messagesDelta, episodesDelta, searchDelta)
	if err != nil {
		return fmt.Errorf("failed to increment daily usage: %w", err)
	}
	return nil
}

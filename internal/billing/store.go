package billing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Store defines billing persistence and idempotent webhook processing.
type Store interface {
	HandleSubscriptionEvent(ctx context.Context, event *SubscriptionEvent) (duplicate bool, err error)
	GetOrgBilling(ctx context.Context, orgID string) (*OrgBilling, error)
}

// PostgresStore implements Store using PostgreSQL via Bun.
type PostgresStore struct {
	db *bun.DB
}

// NewPostgresStore creates a new billing Postgres store.
func NewPostgresStore(db *bun.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

// HandleSubscriptionEvent idempotently records event_id and updates the organization's plan_tier and billing metadata.
func (s *PostgresStore) HandleSubscriptionEvent(ctx context.Context, event *SubscriptionEvent) (bool, error) {
	if event == nil || event.EventID == "" || event.OrgID == "" {
		return false, fmt.Errorf("event_id and org_id are required")
	}

	orgUUID, err := uuid.Parse(strings.TrimSpace(event.OrgID))
	if err != nil {
		return false, fmt.Errorf("invalid org_id: %w", err)
	}

	var isDuplicate bool
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO billing_webhook_events (event_id, provider, processed_at)
			VALUES (?, ?, ?)
			ON CONFLICT (event_id) DO NOTHING
		`, event.EventID, event.Provider, time.Now().UTC())
		if err != nil {
			return fmt.Errorf("failed to record webhook event: %w", err)
		}

		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to check webhook insert rows: %w", err)
		}
		if affected == 0 {
			isDuplicate = true
			return nil
		}

		if event.FromCheckout {
			// Stripe does not deliver events in order. Subscription events know the current state, so a late
			// checkout event must not bring back a subscription that has ended since.
			known, err := tx.NewSelect().
				Table("organizations").
				Where("id = ? AND billing_subscription_id = ?", orgUUID, event.SubscriptionID).
				Exists(ctx)
			if err != nil {
				return fmt.Errorf("failed to check known subscription: %w", err)
			}
			if known {
				return nil
			}
		}

		updateRes, err := tx.ExecContext(ctx, `
			UPDATE organizations
			SET plan_tier = ?,
			    billing_provider = ?,
			    billing_customer_id = ?,
			    billing_subscription_id = ?,
			    billing_status = ?,
			    current_period_end = ?,
			    updated_at = ?
			WHERE id = ?
		`, event.PlanTier, event.Provider, event.CustomerID, event.SubscriptionID, event.Status, event.CurrentPeriodEnd, time.Now().UTC(), orgUUID)
		if err != nil {
			return fmt.Errorf("failed to update organization billing: %w", err)
		}

		orgRows, err := updateRes.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to check organization update rows: %w", err)
		}
		if orgRows == 0 {
			return fmt.Errorf("organization %s not found", event.OrgID)
		}

		return nil
	})
	if err != nil {
		return false, err
	}

	return isDuplicate, nil
}

// GetOrgBilling retrieves billing metadata for orgID.
func (s *PostgresStore) GetOrgBilling(ctx context.Context, orgID string) (*OrgBilling, error) {
	orgUUID, err := uuid.Parse(strings.TrimSpace(orgID))
	if err != nil {
		return nil, fmt.Errorf("invalid org_id: %w", err)
	}

	var row struct {
		ID                    uuid.UUID  `bun:"id"`
		PlanTier              string     `bun:"plan_tier"`
		BillingProvider       *string    `bun:"billing_provider"`
		BillingCustomerID     *string    `bun:"billing_customer_id"`
		BillingSubscriptionID *string    `bun:"billing_subscription_id"`
		BillingStatus         *string    `bun:"billing_status"`
		CurrentPeriodEnd      *time.Time `bun:"current_period_end"`
	}

	err = s.db.NewSelect().
		TableExpr("organizations").
		Column("id", "plan_tier", "billing_provider", "billing_customer_id", "billing_subscription_id", "billing_status", "current_period_end").
		Where("id = ?", orgUUID).
		Scan(ctx, &row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("organization %s not found", orgID)
		}
		return nil, fmt.Errorf("failed to load organization billing: %w", err)
	}

	out := &OrgBilling{
		OrgID:            row.ID.String(),
		PlanTier:         row.PlanTier,
		CurrentPeriodEnd: row.CurrentPeriodEnd,
	}
	if row.BillingProvider != nil {
		out.BillingProvider = *row.BillingProvider
	}
	if row.BillingCustomerID != nil {
		out.BillingCustomerID = *row.BillingCustomerID
	}
	if row.BillingSubscriptionID != nil {
		out.BillingSubscriptionID = *row.BillingSubscriptionID
	}
	if row.BillingStatus != nil {
		out.BillingStatus = *row.BillingStatus
	}
	return out, nil
}

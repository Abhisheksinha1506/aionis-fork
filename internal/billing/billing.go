package billing

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const DefaultStripeTolerance = 5 * time.Minute

// ErrIgnoredEvent marks a valid webhook event that does not decide an organization's plan.
var ErrIgnoredEvent = errors.New("event does not change a subscription")

// SubscriptionEvent represents a normalized subscription lifecycle event from Stripe or Razorpay.
type SubscriptionEvent struct {
	EventID          string
	Provider         string
	OrgID            string
	CustomerID       string
	SubscriptionID   string
	PlanTier         string
	Status           string
	CurrentPeriodEnd *time.Time
	FromCheckout     bool // the event starts a subscription and does not carry its current state
}

// OrgBilling represents an organization's current billing state.
type OrgBilling struct {
	OrgID                 string     `json:"org_id"`
	PlanTier              string     `json:"plan_tier"`
	BillingProvider       string     `json:"billing_provider,omitempty"`
	BillingCustomerID     string     `json:"billing_customer_id,omitempty"`
	BillingSubscriptionID string     `json:"billing_subscription_id,omitempty"`
	BillingStatus         string     `json:"billing_status,omitempty"`
	CurrentPeriodEnd      *time.Time `json:"current_period_end,omitempty"`
}

// VerifyStripeSignature verifies a Stripe-Signature header (`t=<ts>,v1=<hex>,...`) using HMAC-SHA256
// and constant-time comparison within the given timestamp tolerance.
func VerifyStripeSignature(payload []byte, sigHeader, secret string, now time.Time, tolerance time.Duration) error {
	if secret == "" {
		return fmt.Errorf("stripe webhook secret not configured")
	}
	if sigHeader == "" {
		return fmt.Errorf("missing Stripe-Signature header")
	}
	if tolerance <= 0 {
		tolerance = DefaultStripeTolerance
	}

	var timestampStr string
	var signatures []string
	for _, part := range strings.Split(sigHeader, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			timestampStr = kv[1]
		case "v1":
			signatures = append(signatures, kv[1])
		}
	}

	if timestampStr == "" || len(signatures) == 0 {
		return fmt.Errorf("malformed Stripe-Signature header")
	}

	ts, err := strconv.ParseInt(timestampStr, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid Stripe-Signature timestamp: %w", err)
	}

	eventTime := time.Unix(ts, 0)
	if now.Sub(eventTime) > tolerance || eventTime.Sub(now) > tolerance {
		return fmt.Errorf("Stripe-Signature timestamp outside tolerance")
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestampStr))
	mac.Write([]byte("."))
	mac.Write(payload)
	expectedHex := hex.EncodeToString(mac.Sum(nil))

	for _, sig := range signatures {
		if len(sig) == len(expectedHex) && subtle.ConstantTimeCompare([]byte(sig), []byte(expectedHex)) == 1 {
			return nil
		}
	}
	return fmt.Errorf("invalid Stripe-Signature")
}

// VerifyRazorpaySignature verifies an X-Razorpay-Signature header using HMAC-SHA256 and constant-time comparison.
func VerifyRazorpaySignature(payload []byte, sigHeader, secret string) error {
	if secret == "" {
		return fmt.Errorf("razorpay webhook secret not configured")
	}
	sig := strings.TrimSpace(sigHeader)
	if sig == "" {
		return fmt.Errorf("missing X-Razorpay-Signature header")
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	expectedHex := hex.EncodeToString(mac.Sum(nil))

	if len(sig) != len(expectedHex) || subtle.ConstantTimeCompare([]byte(sig), []byte(expectedHex)) != 1 {
		return fmt.Errorf("invalid X-Razorpay-Signature")
	}
	return nil
}

func resolvePlanFromStatus(status, targetPlan string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "active", "trialing", "activated", "charged", "authenticated":
		p := strings.ToLower(strings.TrimSpace(targetPlan))
		if p == "enterprise" {
			return "enterprise"
		}
		return "pro"
	case "canceled", "cancelled", "unpaid", "past_due", "halted", "expired", "incomplete_expired":
		return "free"
	default:
		return "free"
	}
}

// ParseStripeWebhook parses a Stripe webhook JSON payload into a SubscriptionEvent. Only subscription events
// and paid subscription checkouts decide the plan; every other event returns ErrIgnoredEvent.
func ParseStripeWebhook(payload []byte) (*SubscriptionEvent, error) {
	var raw struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Object json.RawMessage `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return nil, fmt.Errorf("invalid Stripe payload: %w", err)
	}
	if raw.ID == "" {
		return nil, fmt.Errorf("missing Stripe event id")
	}

	switch raw.Type {
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted", "checkout.session.completed":
	default:
		return nil, ErrIgnoredEvent
	}

	var obj struct {
		ID               string            `json:"id"`
		Customer         string            `json:"customer"`
		Subscription     string            `json:"subscription"`
		Status           string            `json:"status"`
		PaymentStatus    string            `json:"payment_status"`
		CurrentPeriodEnd int64             `json:"current_period_end"`
		Metadata         map[string]string `json:"metadata"`
	}
	if err := json.Unmarshal(raw.Data.Object, &obj); err != nil {
		return nil, fmt.Errorf("invalid Stripe event object: %w", err)
	}

	subscriptionID, status := obj.ID, obj.Status
	switch raw.Type {
	case "customer.subscription.deleted":
		status = "canceled"
	case "checkout.session.completed":
		// The session's own status is "complete", which says nothing about the payment. A checkout that is
		// paid later is followed by a subscription event.
		paid := obj.PaymentStatus == "paid" || obj.PaymentStatus == "no_payment_required"
		if !paid || obj.Subscription == "" {
			return nil, ErrIgnoredEvent
		}
		subscriptionID, status = obj.Subscription, "active"
	}

	orgID := obj.Metadata["org_id"]
	if orgID == "" {
		return nil, fmt.Errorf("missing metadata.org_id in Stripe event")
	}

	var periodEnd *time.Time
	if obj.CurrentPeriodEnd > 0 {
		t := time.Unix(obj.CurrentPeriodEnd, 0).UTC()
		periodEnd = &t
	}

	return &SubscriptionEvent{
		EventID:          raw.ID,
		Provider:         "stripe",
		OrgID:            orgID,
		CustomerID:       obj.Customer,
		SubscriptionID:   subscriptionID,
		PlanTier:         resolvePlanFromStatus(status, obj.Metadata["plan_tier"]),
		Status:           status,
		CurrentPeriodEnd: periodEnd,
		FromCheckout:     raw.Type == "checkout.session.completed",
	}, nil
}

// ParseRazorpayWebhook parses a Razorpay webhook JSON payload into a SubscriptionEvent.
func ParseRazorpayWebhook(payload []byte, headerEventID string) (*SubscriptionEvent, error) {
	var raw struct {
		Event   string `json:"event"`
		Payload struct {
			Subscription struct {
				Entity struct {
					ID         string            `json:"id"`
					CustomerID string            `json:"customer_id"`
					Status     string            `json:"status"`
					CurrentEnd int64             `json:"current_end"`
					Notes      map[string]string `json:"notes"`
				} `json:"entity"`
			} `json:"subscription"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return nil, fmt.Errorf("invalid Razorpay payload: %w", err)
	}

	sub := raw.Payload.Subscription.Entity
	eventID := strings.TrimSpace(headerEventID)
	if eventID == "" {
		eventID = fmt.Sprintf("rzp_%s_%s_%s", raw.Event, sub.ID, sub.Status)
	}
	orgID := sub.Notes["org_id"]
	if orgID == "" {
		return nil, fmt.Errorf("missing notes.org_id in Razorpay event")
	}

	status := sub.Status
	if status == "" {
		switch raw.Event {
		case "subscription.activated", "subscription.charged":
			status = "active"
		case "subscription.cancelled", "subscription.halted", "subscription.expired":
			status = "cancelled"
		}
	}

	var periodEnd *time.Time
	if sub.CurrentEnd > 0 {
		t := time.Unix(sub.CurrentEnd, 0).UTC()
		periodEnd = &t
	}

	return &SubscriptionEvent{
		EventID:          eventID,
		Provider:         "razorpay",
		OrgID:            orgID,
		CustomerID:       sub.CustomerID,
		SubscriptionID:   sub.ID,
		PlanTier:         resolvePlanFromStatus(status, sub.Notes["plan_tier"]),
		Status:           status,
		CurrentPeriodEnd: periodEnd,
	}, nil
}

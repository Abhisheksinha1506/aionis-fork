package billing

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func signStripe(payload []byte, ts int64, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fmt.Sprintf("%d.", ts)))
	mac.Write(payload)
	return fmt.Sprintf("t=%d,v1=%s", ts, hex.EncodeToString(mac.Sum(nil)))
}

func signRazorpay(payload []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyStripeSignature(t *testing.T) {
	secret := "whsec_test_secret"
	payload := []byte(`{"id":"evt_1","type":"customer.subscription.updated","data":{"object":{"id":"sub_1","customer":"cus_1","status":"active","metadata":{"org_id":"11111111-1111-1111-1111-111111111111","plan_tier":"pro"}}}}`)
	now := time.Unix(1700000000, 0)

	validSig := signStripe(payload, now.Unix(), secret)
	require.NoError(t, VerifyStripeSignature(payload, validSig, secret, now, 5*time.Minute))

	// Tampered payload
	tampered := []byte(`{"id":"evt_1","type":"tampered"}`)
	require.Error(t, VerifyStripeSignature(tampered, validSig, secret, now, 5*time.Minute))

	// Expired timestamp
	expiredSig := signStripe(payload, now.Add(-10*time.Minute).Unix(), secret)
	require.Error(t, VerifyStripeSignature(payload, expiredSig, secret, now, 5*time.Minute))

	// Parse event
	ev, err := ParseStripeWebhook(payload)
	require.NoError(t, err)
	assert.Equal(t, "evt_1", ev.EventID)
	assert.Equal(t, "pro", ev.PlanTier)
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", ev.OrgID)
}

func TestVerifyRazorpaySignature(t *testing.T) {
	secret := "rzp_test_secret"
	payload := []byte(`{"event":"subscription.activated","payload":{"subscription":{"entity":{"id":"sub_rzp_1","customer_id":"cust_rzp_1","status":"active","notes":{"org_id":"11111111-1111-1111-1111-111111111111","plan_tier":"pro"}}}}}`)

	validSig := signRazorpay(payload, secret)
	require.NoError(t, VerifyRazorpaySignature(payload, validSig, secret))

	// Tampered payload
	require.Error(t, VerifyRazorpaySignature([]byte(`{"event":"tampered"}`), validSig, secret))

	ev, err := ParseRazorpayWebhook(payload, "rzp_evt_1")
	require.NoError(t, err)
	assert.Equal(t, "rzp_evt_1", ev.EventID)
	assert.Equal(t, "pro", ev.PlanTier)
	assert.Equal(t, "razorpay", ev.Provider)
}

const testOrgID = "11111111-1111-1111-1111-111111111111"

func stripeEvent(eventType, object string) []byte {
	return []byte(fmt.Sprintf(`{"id":"evt_1","type":%q,"data":{"object":%s}}`, eventType, object))
}

func TestParseStripeWebhook_PaidCheckoutUpgradesPlan(t *testing.T) {
	for _, paymentStatus := range []string{"paid", "no_payment_required"} {
		ev, err := ParseStripeWebhook(stripeEvent("checkout.session.completed", fmt.Sprintf(
			`{"id":"cs_1","customer":"cus_1","subscription":"sub_1","status":"complete","payment_status":%q,"metadata":{"org_id":%q,"plan_tier":"enterprise"}}`,
			paymentStatus, testOrgID)))
		require.NoError(t, err)
		assert.Equal(t, "enterprise", ev.PlanTier)
		assert.Equal(t, "active", ev.Status)
		assert.Equal(t, "sub_1", ev.SubscriptionID, "the checkout session ID is not a subscription")
	}
}

func TestParseStripeWebhook_SubscriptionEvents(t *testing.T) {
	for _, tc := range []struct{ eventType, status, plan string }{
		{"customer.subscription.created", "trialing", "pro"},
		{"customer.subscription.updated", "active", "pro"},
		{"customer.subscription.updated", "past_due", "free"},
		{"customer.subscription.deleted", "active", "free"},
	} {
		ev, err := ParseStripeWebhook(stripeEvent(tc.eventType, fmt.Sprintf(
			`{"id":"sub_1","customer":"cus_1","status":%q,"metadata":{"org_id":%q}}`, tc.status, testOrgID)))
		require.NoError(t, err)
		assert.Equal(t, tc.plan, ev.PlanTier, "%s %s", tc.eventType, tc.status)
		assert.Equal(t, "sub_1", ev.SubscriptionID)
	}
}

func TestParseStripeWebhook_IgnoresEventsThatDoNotSetAPlan(t *testing.T) {
	metadata := fmt.Sprintf(`"metadata":{"org_id":%q}`, testOrgID)
	for _, payload := range [][]byte{
		stripeEvent("customer.updated", `{"id":"cus_1",`+metadata+`}`),
		stripeEvent("invoice.paid", `{"id":"in_1","customer":{"id":"cus_1"}}`),
		stripeEvent("checkout.session.completed", `{"id":"cs_1","subscription":"sub_1","status":"complete","payment_status":"unpaid",`+metadata+`}`),
		stripeEvent("checkout.session.completed", `{"id":"cs_1","subscription":null,"status":"complete","payment_status":"paid",`+metadata+`}`),
	} {
		_, err := ParseStripeWebhook(payload)
		require.ErrorIs(t, err, ErrIgnoredEvent, string(payload))
	}

	_, err := ParseStripeWebhook(stripeEvent("customer.subscription.updated", `{"id":"sub_1","status":"active"}`))
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrIgnoredEvent, "a subscription event without org_id is an error")
}

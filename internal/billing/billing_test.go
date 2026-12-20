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

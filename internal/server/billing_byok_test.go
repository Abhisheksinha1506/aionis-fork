package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/billing"
	"github.com/aionis-ai/aionis/internal/config"
	"github.com/aionis-ai/aionis/internal/metering"
	"github.com/aionis-ai/aionis/internal/tenant"
)

type mockBillingStore struct {
	mu     sync.Mutex
	events map[string]bool
	orgs   map[string]*billing.OrgBilling
	cp     *mockControlPlaneStore
}

func (m *mockBillingStore) HandleSubscriptionEvent(ctx context.Context, event *billing.SubscriptionEvent) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.events[event.EventID] {
		return true, nil
	}
	m.events[event.EventID] = true
	m.orgs[event.OrgID] = &billing.OrgBilling{
		OrgID:                 event.OrgID,
		PlanTier:              event.PlanTier,
		BillingProvider:       event.Provider,
		BillingCustomerID:     event.CustomerID,
		BillingSubscriptionID: event.SubscriptionID,
		BillingStatus:         event.Status,
		CurrentPeriodEnd:      event.CurrentPeriodEnd,
	}

	// Reflect plan_tier upgrade/downgrade in mockControlPlaneStore keys
	if m.cp != nil {
		m.cp.mu.Lock()
		for _, rk := range m.cp.keys {
			if rk.OrgID == event.OrgID {
				rk.PlanTier = event.PlanTier
			}
		}
		m.cp.mu.Unlock()
	}
	return false, nil
}

func (m *mockBillingStore) GetOrgBilling(ctx context.Context, orgID string) (*billing.OrgBilling, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ob, ok := m.orgs[orgID]; ok {
		return ob, nil
	}
	return &billing.OrgBilling{OrgID: orgID, PlanTier: "free"}, nil
}

// signStripePayload returns a Stripe-Signature header for payload, signed now.
func signStripePayload(payload []byte, secret string) string {
	ts := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fmt.Sprintf("%d.", ts)))
	mac.Write(payload)
	return fmt.Sprintf("t=%d,v1=%s", ts, hex.EncodeToString(mac.Sum(nil)))
}

func TestBillingWebhookUpgradeIdempotencyAndBYOKSettings(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("AIONIS_STRIPE_WEBHOOK_SECRET", "whsec_test_123")
	t.Setenv("AIONIS_RAZORPAY_WEBHOOK_SECRET", "rzp_test_123")
	t.Setenv("AIONIS_ENCRYPTION_KEY", "test-aes-256-encryption-secret")
	t.Setenv("AIONIS_BILLING_CHECKOUT_URL", "https://checkout.aionis.dev")
	t.Setenv("AIONIS_BILLING_PORTAL_URL", "https://portal.aionis.dev")
	config.Load()
	defer os.Unsetenv("AIONIS_STRIPE_WEBHOOK_SECRET")

	cp := newMockControlPlaneStore()
	ms := &mockMeteringStore{usage: make(map[string]*metering.UsageSummary)}
	bs := &mockBillingStore{
		events: make(map[string]bool),
		orgs:   make(map[string]*billing.OrgBilling),
		cp:     cp,
	}

	as := &AppState{
		Logger:             zap.NewNop(),
		Config:             config.Get(),
		ControlPlane:       cp,
		Billing:            bs,
		Metering:           ms,
		RateLimiter:        metering.NewRateLimiter(),
		AgentService:       &stubAgentMgr{},
		SessionService:     &stubSessionMgr{},
		SessionTypeService: &stubSessionTypeMgr{},
		AgentGroupService:  &stubAgentGroupMgr{},
	}

	router := gin.New()
	router.Use(AccessControlMiddleware(as))
	router.Use(QuotaEnforcementMiddleware(as))

	router.POST("/billing/v1/webhooks/stripe", stripeWebhookHandler(as))
	router.POST("/billing/v1/webhooks/razorpay", razorpayWebhookHandler(as))
	router.GET("/control/v1/billing", getBillingHandler(as))
	router.GET("/control/v1/project/settings", getProjectSettingsHandler(as))
	router.PUT("/control/v1/project/settings", putProjectSettingsHandler(as))
	router.POST("/sessions/v1/:sessionId/memories/", func(c *gin.Context) {
		c.JSON(http.StatusCreated, gin.H{"openai_key_present": tenant.OpenAIKeyFromContext(c.Request.Context()) != ""})
	})

	// Create free org + project
	signup, err := cp.CreateOrganizationWithDefaultProject(context.Background(), "Billing Co", "ceo@billing.co", "free")
	require.NoError(t, err)
	orgID := signup.Organization.ID.String()
	projID := signup.Project.ID.String()
	apiKey := signup.APIKey.RawKey

	// Exceed free tier limit (10,000 messages) -> 402
	ms.usage[projID] = &metering.UsageSummary{ProjectID: projID, TotalMessages: 10000}
	req := httptest.NewRequest(http.MethodPost, "/sessions/v1/s1/memories/?agent_id=a1&user_id=user-1", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusPaymentRequired, w.Code)

	// Send valid Stripe upgrade webhook -> upgrades org to pro
	stripePayload := []byte(fmt.Sprintf(`{"id":"evt_stripe_1","type":"customer.subscription.updated","data":{"object":{"id":"sub_1","customer":"cus_1","status":"active","current_period_end":1800000000,"metadata":{"org_id":%q,"plan_tier":"pro"}}}}`, orgID))
	sig := signStripePayload(stripePayload, "whsec_test_123")

	req = httptest.NewRequest(http.MethodPost, "/billing/v1/webhooks/stripe", bytes.NewReader(stripePayload))
	req.Header.Set("Stripe-Signature", sig)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"duplicate":false`)

	// Duplicate delivery of same event_id is idempotent
	req = httptest.NewRequest(http.MethodPost, "/billing/v1/webhooks/stripe", bytes.NewReader(stripePayload))
	req.Header.Set("Stripe-Signature", sig)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"duplicate":true`)

	// QuotaEnforcementMiddleware now allows 10,000 messages under pro plan
	req = httptest.NewRequest(http.MethodPost, "/sessions/v1/s1/memories/?agent_id=a1&user_id=user-1", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)

	// GET /control/v1/billing reflects pro tier & configured URLs
	req = httptest.NewRequest(http.MethodGet, "/control/v1/billing", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"plan_tier":"pro"`)
	assert.Contains(t, w.Body.String(), `"checkout_url":"https://checkout.aionis.dev"`)

	// Razorpay cancellation webhook downgrades back to free
	rzpPayload := []byte(fmt.Sprintf(`{"event":"subscription.cancelled","payload":{"subscription":{"entity":{"id":"sub_rzp_1","customer_id":"cust_1","status":"cancelled","notes":{"org_id":%q}}}}}`, orgID))
	rzpMac := hmac.New(sha256.New, []byte("rzp_test_123"))
	rzpMac.Write(rzpPayload)
	rzpSig := hex.EncodeToString(rzpMac.Sum(nil))

	req = httptest.NewRequest(http.MethodPost, "/billing/v1/webhooks/razorpay", bytes.NewReader(rzpPayload))
	req.Header.Set("X-Razorpay-Signature", rzpSig)
	req.Header.Set("X-Razorpay-Event-Id", "rzp_evt_"+uuid.NewString())
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"plan_tier":"free"`)

	// BYOK PUT + masked GET /control/v1/project/settings
	byokBody, _ := json.Marshal(map[string]string{
		"openai_api_key":  "sk-proj-secret-byok",
		"embedding_model": "text-embedding-3-small",
	})
	req = httptest.NewRequest(http.MethodPut, "/control/v1/project/settings", bytes.NewReader(byokBody))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "sk-proj-secret-byok")
	assert.Contains(t, w.Body.String(), `"has_openai_key":true`)

	req = httptest.NewRequest(http.MethodGet, "/control/v1/project/settings", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "sk-proj-secret-byok")
	assert.Contains(t, w.Body.String(), `"has_openai_key":true`)
}

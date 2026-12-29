package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/billing"
	"github.com/aionis-ai/aionis/internal/config"
	"github.com/aionis-ai/aionis/internal/metering"
	"github.com/aionis-ai/aionis/internal/tenant"
)

type usageDelta struct{ messages, episodes, searches int64 }

// recordingMeteringStore returns a fixed usage and reports every counter increment on a channel.
type recordingMeteringStore struct {
	usage  metering.UsageSummary
	deltas chan usageDelta
}

func (m *recordingMeteringStore) GetProjectUsage(ctx context.Context, projectID string) (*metering.UsageSummary, error) {
	return &m.usage, nil
}

func (m *recordingMeteringStore) IncrementDailyUsage(ctx context.Context, projectID string, messages, episodes, searches int64) error {
	m.deltas <- usageDelta{messages, episodes, searches}
	return nil
}

func newMeteredRouter(store *recordingMeteringStore) *gin.Engine {
	gin.SetMode(gin.TestMode)
	as := &AppState{MemoryService: &mockMemoryService{}, Metering: store, Logger: zap.NewNop()}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(tenant.WithProjectID(c.Request.Context(), "22222222-2222-2222-2222-222222222222"))
		c.Set(ginContextPlanTierKey, "free")
	})
	router.Use(QuotaEnforcementMiddleware(as), InteractionLoggingMiddleware(as))
	router.POST("/sessions/v1/:sessionId/memories/", createMemory(as))
	router.POST("/sessions/v1/:sessionId/knowledge/", createKnowledge(as))
	router.PUT("/sessions/v1/:sessionId/knowledge/", updateKnowledge(as))
	router.DELETE("/sessions/v1/:sessionId/memories/", deleteMemory(as))
	return router
}

func serveMetered(router *gin.Engine, method, path string) *httptest.ResponseRecorder {
	body := ""
	if method != http.MethodDelete {
		body = `{"messages":[{"role":"user","content":"a"},{"role":"user","content":"b"},{"role":"user","content":"c"}]}`
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(method, "/sessions/v1/s1/"+path+"/"+deleteTestQuery, strings.NewReader(body)))
	return w
}

var meteredWrites = []struct{ method, path string }{
	{http.MethodPost, "memories"}, {http.MethodPost, "knowledge"}, {http.MethodPut, "knowledge"},
}

func TestQuota_CapsApplyToEveryWrite(t *testing.T) {
	quota := metering.QuotaForPlan("free")
	for metric, usage := range map[string]metering.UsageSummary{
		"total_messages":   {TotalMessages: quota.MaxMessages},
		"monthly_episodes": {MonthlyEpisodes: quota.MaxMonthlyEpisodes},
	} {
		router := newMeteredRouter(&recordingMeteringStore{usage: usage, deltas: make(chan usageDelta, 8)})
		for _, write := range meteredWrites {
			w := serveMetered(router, write.method, write.path)
			assert.Equal(t, http.StatusPaymentRequired, w.Code, "%s %s", write.method, write.path)
			assert.Contains(t, w.Body.String(), metric)
		}
		assert.Equal(t, http.StatusOK, serveMetered(router, http.MethodDelete, "memories").Code, "a full project can still delete")
	}
}

func TestMetering_CountsStoredMessagesAndEpisodes(t *testing.T) {
	store := &recordingMeteringStore{deltas: make(chan usageDelta, 8)}
	router := newMeteredRouter(store)
	for _, write := range meteredWrites {
		require.Less(t, serveMetered(router, write.method, write.path).Code, 300)
		select {
		case got := <-store.deltas:
			assert.Equal(t, usageDelta{messages: 3, episodes: 1}, got, "%s %s", write.method, write.path)
		case <-time.After(2 * time.Second):
			t.Fatalf("%s %s was not metered", write.method, write.path)
		}
	}
}

func TestClassifySessionOperation_IgnoresTheSessionID(t *testing.T) {
	for _, tc := range []struct{ method, path, want string }{
		{http.MethodPut, "/sessions/v1/memories/knowledge/", "update_knowledge"},
		{http.MethodPost, "/sessions/v1/memories-1/knowledge/", "create_knowledge"},
		{http.MethodPost, "/sessions/v1/knowledge/memories/", "create_memory"},
		{http.MethodGet, "/sessions/v1/s1/memories/search", "search_memory"},
		{http.MethodGet, "/sessions/v1/s1/memories/", "get_memory"},
	} {
		assert.Equal(t, tc.want, ClassifySessionOperation(tc.path, tc.method, false), "%s %s", tc.method, tc.path)
	}
}

func TestStripeWebhook_AcknowledgesIgnoredEvents(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("AIONIS_STRIPE_WEBHOOK_SECRET", "whsec_test_ignored")
	config.Load()
	store := &mockBillingStore{events: map[string]bool{}, orgs: map[string]*billing.OrgBilling{}}
	router := gin.New()
	router.POST("/stripe", stripeWebhookHandler(&AppState{Billing: store, Logger: zap.NewNop()}))

	payload := `{"id":"evt_9","type":"invoice.paid","data":{"object":{"id":"in_1"}}}`
	req := httptest.NewRequest(http.MethodPost, "/stripe", strings.NewReader(payload))
	req.Header.Set("Stripe-Signature", signStripePayload([]byte(payload), "whsec_test_ignored"))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"ignored":true`)
	assert.Empty(t, store.events)
}

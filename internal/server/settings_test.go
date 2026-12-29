package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/controlplane"
	"github.com/aionis-ai/aionis/internal/tenant"
)

func TestRedactSearchText(t *testing.T) {
	u, err := url.Parse("/sessions/v1/s1/memories/search?agent_id=a1&q=private+one&q=private+two&query=private%203&limit=5&bad=%zz")
	require.NoError(t, err)
	got := redactSearchText(u)
	assert.Equal(t, "agent_id=a1&limit=5&q=REDACTED&query=REDACTED", got)

	line := accessLogFormatter(gin.LogFormatterParams{Request: &http.Request{URL: u}, Path: u.RequestURI(), StatusCode: 200, Method: "GET"})
	assert.Contains(t, line, "agent_id=a1")
	assert.NotContains(t, line, "private")
}

func TestEmbeddingSettings_ApplyToSessionRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cp := newMockControlPlaneStore()
	_, err := cp.SetProjectSettings(context.Background(), tenant.DefaultProjectID, "stored-key", "text-embedding-3-large", "")
	require.NoError(t, err)
	as := &AppState{ControlPlane: cp, Logger: zap.NewNop()}

	settings := func(path, headerKey string) (key, model string) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		c.Request.Header.Set("X-OpenAI-API-Key", headerKey)
		setTenantContext(c, as, tenant.DefaultOrgID, tenant.DefaultProjectID, controlplane.PlanOSS, nil)
		ctx := c.Request.Context()
		return tenant.OpenAIKeyFromContext(ctx), tenant.EmbeddingModelFromContext(ctx)
	}

	key, model := settings("/sessions/v1/s1/memories/", "")
	assert.Equal(t, "stored-key", key, "the default project uses its stored key too")
	assert.Equal(t, "text-embedding-3-large", model)

	key, model = settings("/sessions/v1/s1/memories/", "header-key")
	assert.Equal(t, "header-key", key)
	assert.Equal(t, "text-embedding-3-large", model)

	key, _ = settings("/control/v1/usage", "")
	assert.Empty(t, key, "only session endpoints create embeddings")
}

func TestPutProjectSettings_RejectsUnsupportedModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.PUT("/settings", putProjectSettingsHandler(&AppState{ControlPlane: newMockControlPlaneStore(), Logger: zap.NewNop()}))
	for model, want := range map[string]int{"text-embedding-3-large": http.StatusOK, "": http.StatusOK, "text-embedding-ada-002": http.StatusBadRequest} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/settings", strings.NewReader(`{"embedding_model":"`+model+`"}`)))
		assert.Equal(t, want, w.Code, model)
	}
}

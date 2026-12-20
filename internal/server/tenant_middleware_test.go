package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/config"
	"github.com/aionis-ai/aionis/internal/tenant"
)

func TestAccessControlMiddleware_PropagatesProjectID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	config.LoadDefault()

	as := &AppState{
		Logger: zap.NewNop(),
		Config: config.Get(),
	}

	var capturedCtxProjectID string
	var capturedGinProjectID string

	router := gin.New()
	router.Use(AccessControlMiddleware(as))
	router.GET("/health", func(c *gin.Context) {
		capturedCtxProjectID = tenant.ProjectIDFromContext(c.Request.Context())
		if val, exists := c.Get(tenant.GinContextProjectKey); exists {
			capturedGinProjectID, _ = val.(string)
		}
		c.Status(http.StatusOK)
	})
	router.GET("/cluster/v1/agents/", func(c *gin.Context) {
		capturedCtxProjectID = tenant.ProjectIDFromContext(c.Request.Context())
		if val, exists := c.Get(tenant.GinContextProjectKey); exists {
			capturedGinProjectID, _ = val.(string)
		}
		c.Status(http.StatusOK)
	})

	t.Run("defaults to OSS DefaultProjectID when header omitted", func(t *testing.T) {
		capturedCtxProjectID = ""
		capturedGinProjectID = ""

		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, tenant.DefaultProjectID, capturedCtxProjectID)
		assert.Equal(t, tenant.DefaultProjectID, capturedGinProjectID)
	})

	t.Run("propagates explicit X-Project-ID header when authenticated with ClusterAPIKey", func(t *testing.T) {
		capturedCtxProjectID = ""
		capturedGinProjectID = ""
		customProj := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

		req := httptest.NewRequest(http.MethodGet, "/cluster/v1/agents/", nil)
		req.Header.Set("Authorization", "Bearer "+config.DefaultClusterAPIKey)
		req.Header.Set("X-Project-ID", customProj)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, customProj, capturedCtxProjectID)
		assert.Equal(t, customProj, capturedGinProjectID)
	})
}

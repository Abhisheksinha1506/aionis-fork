package server

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/aionis-ai/aionis/internal/config"
	"github.com/aionis-ai/aionis/internal/controlplane"
	"github.com/aionis-ai/aionis/internal/metering"
	"github.com/aionis-ai/aionis/internal/numa"
	"github.com/aionis-ai/aionis/internal/tenant"
)

type signupRequest struct {
	Name       string `json:"name" binding:"required"`
	OwnerEmail string `json:"owner_email"`
	PlanTier   string `json:"plan_tier"`
}

type createAPIKeyRequest struct {
	Name    string   `json:"name" binding:"required"`
	Scopes  []string `json:"scopes"`
	AgentID string   `json:"agent_id"`
}

func signupHandler(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCfg := config.Auth()
		if authCfg.SignupSecret != "" {
			provided := c.GetHeader("X-Signup-Secret")
			if subtle.ConstantTimeCompare([]byte(provided), []byte(authCfg.SignupSecret)) != 1 {
				c.JSON(http.StatusForbidden, gin.H{"error": "Invalid or missing signup secret"})
				return
			}
		} else if !authCfg.OpenSignup {
			c.JSON(http.StatusForbidden, gin.H{"error": "Self-serve signup is disabled"})
			return
		}

		if as.ControlPlane == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Control plane store unavailable"})
			return
		}

		var req signupRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		// Paid plans are only granted by verified billing webhooks.
		if plan := strings.ToLower(strings.TrimSpace(req.PlanTier)); plan != "" && plan != controlplane.PlanFree {
			c.JSON(http.StatusBadRequest, gin.H{"error": "New organizations start on the free plan; upgrade through billing"})
			return
		}

		res, err := as.ControlPlane.CreateOrganizationWithDefaultProject(
			c.Request.Context(),
			req.Name,
			req.OwnerEmail,
			controlplane.PlanFree,
		)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusCreated, gin.H{
			"organization": res.Organization,
			"project":      res.Project,
			"api_key":      res.APIKey.RawKey,
			"key_id":       res.APIKey.Key.ID,
			"key_prefix":   res.APIKey.Key.KeyPrefix,
		})
	}
}

func getUsageHandler(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		if as.Metering == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Metering store unavailable"})
			return
		}

		projectID := tenant.ProjectIDFromContext(c.Request.Context())
		planTierVal, _ := c.Get(ginContextPlanTierKey)
		planTier, _ := planTierVal.(string)
		quota := metering.QuotaForPlan(planTier)

		usage, err := as.Metering.GetProjectUsage(c.Request.Context(), projectID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve usage"})
			return
		}

		var remainingMessages int64 = -1
		if quota.MaxMessages > 0 {
			remainingMessages = quota.MaxMessages - usage.TotalMessages
			if remainingMessages < 0 {
				remainingMessages = 0
			}
		}

		var remainingEpisodes int64 = -1
		if quota.MaxMonthlyEpisodes > 0 {
			remainingEpisodes = quota.MaxMonthlyEpisodes - usage.MonthlyEpisodes
			if remainingEpisodes < 0 {
				remainingEpisodes = 0
			}
		}

		c.JSON(http.StatusOK, gin.H{
			"project_id": projectID,
			"plan_tier":  quota.PlanTier,
			"usage":      usage,
			"limits":     quota,
			"remaining": gin.H{
				"messages":         remainingMessages,
				"monthly_episodes": remainingEpisodes,
			},
		})
	}
}

func createAPIKeyHandler(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		if as.ControlPlane == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Control plane store unavailable"})
			return
		}

		var req createAPIKeyRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		if err := controlplane.ValidateScopes(req.Scopes); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		agentID := strings.TrimSpace(req.AgentID)
		if err := controlplane.ValidateAgentBinding(agentID, req.Scopes); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		projectID := tenant.ProjectIDFromContext(c.Request.Context())
		created, err := as.ControlPlane.CreateProjectAPIKey(c.Request.Context(), projectID, req.Name, req.Scopes, agentID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		response := gin.H{
			"key_id":     created.Key.ID,
			"key_prefix": created.Key.KeyPrefix,
			"name":       created.Key.Name,
			"scopes":     created.Key.Scopes,
			"api_key":    created.RawKey,
		}
		if created.Key.AgentID != "" {
			response["agent_id"] = created.Key.AgentID
		}
		c.JSON(http.StatusCreated, response)
	}
}

func revokeAPIKeyHandler(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		if as.ControlPlane == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Control plane store unavailable"})
			return
		}

		keyID := c.Param("keyId")
		projectID := tenant.ProjectIDFromContext(c.Request.Context())
		if err := as.ControlPlane.RevokeProjectAPIKey(c.Request.Context(), projectID, keyID); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusOK, gin.H{"message": "API key revoked", "key_id": keyID})
	}
}

type updateProjectSettingsRequest struct {
	OpenAIAPIKey   string `json:"openai_api_key"`
	EmbeddingModel string `json:"embedding_model"`
}

func getProjectSettingsHandler(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		if as.ControlPlane == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Control plane store unavailable"})
			return
		}
		projectID := tenant.ProjectIDFromContext(c.Request.Context())
		settings, err := as.ControlPlane.GetProjectSettings(c.Request.Context(), projectID, "")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"project_id":      settings.ProjectID,
			"has_openai_key":  settings.HasOpenAIKey,
			"embedding_model": settings.EmbeddingModel,
			"updated_at":      settings.UpdatedAt,
		})
	}
}

func putProjectSettingsHandler(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		if as.ControlPlane == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Control plane store unavailable"})
			return
		}
		var req updateProjectSettingsRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		model := strings.TrimSpace(req.EmbeddingModel)
		if model != "" && !numa.IsSupportedOpenAIModel(model) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "embedding_model must be one of: " + strings.Join(numa.SupportedOpenAIModels, ", ")})
			return
		}
		projectID := tenant.ProjectIDFromContext(c.Request.Context())
		settings, err := as.ControlPlane.SetProjectSettings(
			c.Request.Context(),
			projectID,
			req.OpenAIAPIKey,
			model,
			config.Auth().EncryptionKey,
		)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"project_id":      settings.ProjectID,
			"has_openai_key":  settings.HasOpenAIKey,
			"embedding_model": settings.EmbeddingModel,
			"updated_at":      settings.UpdatedAt,
		})
	}
}

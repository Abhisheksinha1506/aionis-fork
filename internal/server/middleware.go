package server

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/config"
	"github.com/aionis-ai/aionis/internal/controlplane"
	"github.com/aionis-ai/aionis/internal/metering"
	"github.com/aionis-ai/aionis/internal/orchestrator/agents"
	"github.com/aionis-ai/aionis/internal/orchestrator/logging"
	"github.com/aionis-ai/aionis/internal/tenant"
)

const (
	ginContextOrgIDKey    = "aionis_org_id"
	ginContextPlanTierKey = "aionis_plan_tier"
	ginContextScopesKey   = "aionis_scopes"
	// ginContextMessageCountKey holds the number of messages that the handler stored, for metering.
	ginContextMessageCountKey = "aionis_message_count"
)

func extractAuthToken(authHeader string) string {
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	}
	if strings.HasPrefix(authHeader, "Api-Key ") {
		return strings.TrimSpace(strings.TrimPrefix(authHeader, "Api-Key "))
	}
	return ""
}

// withEmbeddingSettings stores the project's OpenAI key and embedding model in ctx. headerKey, the key sent with
// the request, takes the place of the stored key. Without either key the local model is used.
func withEmbeddingSettings(ctx context.Context, as *AppState, projectID, headerKey string) context.Context {
	ctx = tenant.WithOpenAIKey(ctx, headerKey)
	if as == nil || as.ControlPlane == nil {
		return ctx
	}
	settings, err := as.ControlPlane.GetProjectSettings(ctx, projectID, config.Auth().EncryptionKey)
	if err != nil {
		as.Logger.Warn("Failed to load project embedding settings", zap.String("project_id", projectID), zap.Error(err))
		return ctx
	}
	ctx = tenant.WithEmbeddingModel(ctx, settings.EmbeddingModel)
	if tenant.OpenAIKeyFromContext(ctx) == "" {
		ctx = tenant.WithOpenAIKey(ctx, settings.DecryptedOpenAIKey)
	}
	return ctx
}

func setTenantContext(c *gin.Context, as *AppState, orgID, projectID, planTier string, scopes []string) {
	c.Set(ginContextOrgIDKey, orgID)
	c.Set(tenant.GinContextProjectKey, projectID)
	c.Set(ginContextPlanTierKey, planTier)
	c.Set(ginContextScopesKey, scopes)

	ctx := tenant.WithProjectID(c.Request.Context(), projectID)
	// Only session endpoints create embeddings.
	if IsAgentOnlyEndpoint(c.Request.URL.Path, c.Request.Method) {
		ctx = withEmbeddingSettings(ctx, as, projectID, c.GetHeader("X-OpenAI-API-Key"))
	}
	c.Request = c.Request.WithContext(ctx)
}

// AccessControlMiddleware enforces per-project aionis_live_... keys, ClusterAPIKey fallback,
// and developer vs. agent scoping, attaching resolved project_id to the request context.
func AccessControlMiddleware(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		method := c.Request.Method

		if strings.HasPrefix(path, "/health") ||
			strings.HasPrefix(path, "/billing/v1/webhooks/") ||
			(path == "/control/v1/signup" && method == http.MethodPost) {
			setTenantContext(c, as, tenant.DefaultOrgID, tenant.DefaultProjectID, controlplane.PlanOSS, nil)
			c.Next()
			return
		}

		authHeader := c.GetHeader("Authorization")
		token := extractAuthToken(authHeader)
		spoofedHeaderProjectID := strings.TrimSpace(c.GetHeader("X-Project-ID"))

		// 1. Per-project hashed API key authentication (aionis_live_... or legacy aionis_live_...)
		if controlplane.HasSupportedAPIKeyPrefix(token) {
			if as.ControlPlane == nil {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "Control plane unavailable for API key authentication"})
				c.Abort()
				return
			}

			resolved, err := as.ControlPlane.ResolveAPIKey(c.Request.Context(), token)
			if err != nil {
				c.JSON(http.StatusUnauthorized, gin.H{
					"error": "Invalid or revoked API key",
				})
				c.Abort()
				return
			}

			// Reject any spoofed X-Project-ID header that does not match the resolved key's project
			if spoofedHeaderProjectID != "" && spoofedHeaderProjectID != resolved.ProjectID {
				c.JSON(http.StatusForbidden, gin.H{
					"error": "X-Project-ID header does not match authenticated API key project",
				})
				c.Abort()
				return
			}

			if required := requiredScopes(path, method); !hasAnyScope(resolved.Scopes, required) {
				c.JSON(http.StatusForbidden, gin.H{
					"error":           "API key does not have the required scope",
					"required_scopes": required,
				})
				c.Abort()
				return
			}

			setTenantContext(c, as, resolved.OrgID, resolved.ProjectID, resolved.PlanTier, resolved.Scopes)

			if IsAgentOnlyEndpoint(path, method) {
				if agentID := c.Query("agent_id"); resolved.AgentID != "" && agentID != "" && agentID != resolved.AgentID {
					c.JSON(http.StatusForbidden, gin.H{"error": "API key is bound to a different agent"})
					c.Abort()
					return
				}
				if err := validateAgentSessionRequest(c, as, path, method); err != nil {
					return
				}
			}

			c.Next()
			return
		}

		// 2. Super-admin / single-tenant OSS ClusterAPIKey fallback
		if IsValidDeveloperAuth(authHeader) {
			projectID := spoofedHeaderProjectID
			if projectID == "" {
				projectID = tenant.DefaultProjectID
			}
			setTenantContext(c, as, tenant.DefaultOrgID, projectID, controlplane.PlanOSS, []string{controlplane.ScopeClusterAdmin})

			if IsAgentOnlyEndpoint(path, method) {
				c.JSON(http.StatusForbidden, gin.H{
					"error": "Developers cannot access session-level endpoints",
					"scope": "session_only",
					"hint":  "Use agent authentication for knowledge operations",
				})
				c.Abort()
				return
			}

			c.Next()
			return
		}

		// 3. Reject unauthenticated or invalidly authenticated developer/control-plane requests
		if IsDeveloperOnlyEndpoint(path, method) || strings.HasPrefix(path, "/control/v1") {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "Authentication required",
				"hint":  "Provide a valid Bearer aionis_live_... API key or cluster API key",
			})
			c.Abort()
			return
		}

		// 4. Reject invalid bearer tokens on session endpoints. Calls without a key use DefaultProjectID, and only
		// where the operator opted in to default auth for local development.
		if authHeader != "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid Authorization token"})
			c.Abort()
			return
		}

		if IsAgentOnlyEndpoint(path, method) && !config.Auth().AllowDefaultAuth {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "Authentication required",
				"hint":  "Provide a Bearer aionis_live_... API key with the session:rw scope",
			})
			c.Abort()
			return
		}

		setTenantContext(c, as, tenant.DefaultOrgID, tenant.DefaultProjectID, controlplane.PlanOSS, nil)

		if IsAgentOnlyEndpoint(path, method) {
			if err := validateAgentSessionRequest(c, as, path, method); err != nil {
				return
			}
		}

		c.Next()
	}
}

// requiredScopes returns the scopes that allow a project API key to call the endpoint. Any one of them is
// enough; an empty result means the endpoint needs no scope.
func requiredScopes(path, method string) []string {
	switch {
	case IsAgentOnlyEndpoint(path, method):
		return []string{controlplane.ScopeSessionRW}
	case path == "/control/v1/usage" && method == http.MethodGet:
		return []string{controlplane.ScopeSessionRW, controlplane.ScopeClusterAdmin}
	case IsDeveloperOnlyEndpoint(path, method), strings.HasPrefix(path, "/control/v1"):
		return []string{controlplane.ScopeClusterAdmin}
	default:
		return nil
	}
}

// hasAnyScope reports whether granted contains at least one of the required scopes, or none are required.
func hasAnyScope(granted, required []string) bool {
	for _, scope := range required {
		if slices.Contains(granted, scope) {
			return true
		}
	}
	return len(required) == 0
}

// RequestSizeMiddleware rejects bodies larger than maxBytes. Bodies without a declared length fail while
// being read. A limit of zero or less disables the check.
func RequestSizeMiddleware(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if maxBytes > 0 {
			if c.Request.ContentLength > maxBytes {
				c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
					"error":     "Request body too large",
					"max_bytes": maxBytes,
				})
				return
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		}
		c.Next()
	}
}

func validateAgentSessionRequest(c *gin.Context, as *AppState, path, method string) error {
	agentID := c.Query("agent_id")
	userID := c.Query("user_id")

	if agentID == "" || userID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "agent_id and user_id are required for session-scoped operations",
			"scope": "session_only",
			"hint":  "Add ?agent_id=YOUR_AGENT&user_id=YOUR_USER to the URL",
		})
		c.Abort()
		return fmt.Errorf("missing agent_id or user_id")
	}

	var sessionID string
	if strings.Contains(path, "/sessions/v1/") {
		pathParts := strings.Split(path, "/")
		if len(pathParts) >= 4 && pathParts[1] == "sessions" && pathParts[2] == "v1" {
			sessionID = pathParts[3]
		}
	}

	if err := as.ValidateAgentAccess(c.Request.Context(), agentID, userID, sessionID, method); err != nil {
		c.JSON(http.StatusForbidden, gin.H{
			"error": fmt.Sprintf("Agent access denied: %v", err),
			"scope": "session_only",
			"hint":  "Ensure agent is registered via developer API first",
		})
		c.Abort()
		return err
	}

	c.Request = c.Request.WithContext(tenant.WithSessionUser(c.Request.Context(), userID))
	return nil
}

// QuotaEnforcementMiddleware enforces per-project rate limits (429) and plan quotas (402).
func QuotaEnforcementMiddleware(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		method := c.Request.Method

		if strings.HasPrefix(path, "/health") ||
			strings.HasPrefix(path, "/billing/v1/webhooks/") ||
			(path == "/control/v1/signup" && method == http.MethodPost) {
			c.Next()
			return
		}

		projectID := tenant.ProjectIDFromContext(c.Request.Context())
		planTier, _ := c.Get(ginContextPlanTierKey)
		tierStr, _ := planTier.(string)
		quota := metering.QuotaForPlan(tierStr)

		// 1. Per-project rate limit
		if as.RateLimiter != nil && quota.RequestsPerMinute > 0 {
			if !as.RateLimiter.Allow(projectID, quota.RequestsPerMinute) {
				c.JSON(http.StatusTooManyRequests, gin.H{
					"error":               "Rate limit exceeded",
					"plan_tier":           quota.PlanTier,
					"requests_per_minute": quota.RequestsPerMinute,
				})
				c.Abort()
				return
			}
		}

		// 2. Plan quota checks on write/episode operations
		isWriteSessionOp := IsAgentOnlyEndpoint(path, method) &&
			(method == http.MethodPost || method == http.MethodPut)

		if isWriteSessionOp && as.Metering != nil && (quota.MaxMessages > 0 || quota.MaxMonthlyEpisodes > 0) {
			usage, err := as.Metering.GetProjectUsage(c.Request.Context(), projectID)
			if err != nil {
				as.Logger.Error("Failed to check project usage", zap.String("project_id", projectID), zap.Error(err))
				c.Next()
				return
			}

			if quota.MaxMessages > 0 && usage.TotalMessages >= quota.MaxMessages {
				c.JSON(http.StatusPaymentRequired, gin.H{
					"error":     "Monthly or total stored message quota exceeded; upgrade your plan to continue",
					"plan_tier": quota.PlanTier,
					"metric":    "total_messages",
					"current":   usage.TotalMessages,
					"limit":     quota.MaxMessages,
				})
				c.Abort()
				return
			}

			if quota.MaxMonthlyEpisodes > 0 && usage.MonthlyEpisodes >= quota.MaxMonthlyEpisodes {
				c.JSON(http.StatusPaymentRequired, gin.H{
					"error":     "Monthly knowledge episode quota exceeded; upgrade your plan to continue",
					"plan_tier": quota.PlanTier,
					"metric":    "monthly_episodes",
					"current":   usage.MonthlyEpisodes,
					"limit":     quota.MaxMonthlyEpisodes,
				})
				c.Abort()
				return
			}
		}

		c.Next()
	}
}

// IsDeveloperOnlyEndpoint checks if the endpoint requires developer privileges.
func IsDeveloperOnlyEndpoint(path, method string) bool {
	developerEndpoints := []string{
		"/cluster/v1/users",
		"/cluster/v1/sessions",
		"/cluster/v1/agents",
		"/cluster/v1/agent-groups",
		"/cluster/v1/session-types",
		"/cluster/v1/monitoring",
		"/console/api/",
	}

	for _, endpoint := range developerEndpoints {
		if strings.HasPrefix(path, endpoint) {
			return true
		}
	}
	return false
}

// IsAgentOnlyEndpoint checks if the endpoint requires agent session context.
func IsAgentOnlyEndpoint(path, method string) bool {
	return strings.HasPrefix(path, "/sessions/v1")
}

// IsValidDeveloperAuth validates developer authentication using constant-time comparison.
func IsValidDeveloperAuth(authHeader string) bool {
	expectedKey := config.Auth().ClusterAPIKey
	if expectedKey == "" || authHeader == "" {
		return false
	}

	token := extractAuthToken(authHeader)
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(expectedKey)) == 1
}

// HasPermissionForOperation checks if the agent's permission string allows the HTTP method.
func HasPermissionForOperation(permission, method string) bool {
	var requiredPerm string
	switch method {
	case http.MethodPost:
		requiredPerm = "c"
	case http.MethodGet:
		requiredPerm = "r"
	case http.MethodPut, http.MethodPatch:
		requiredPerm = "u"
	case http.MethodDelete:
		requiredPerm = "d"
	default:
		return false
	}

	return strings.Contains(permission, requiredPerm)
}

// ValidateAgentAccess validates if an agent has access to the specified user's session.
func (as *AppState) ValidateAgentAccess(ctx context.Context, agentID, userID, sessionID, method string) error {
	if agentID == "" || userID == "" {
		return fmt.Errorf("agentID and userID cannot be empty")
	}

	agent, err := as.AgentService.GetAgent(ctx, agentID)
	if err != nil {
		return fmt.Errorf("agent %s not found or inactive", agentID)
	}

	if agent.Status != agents.AgentStatusActive {
		return fmt.Errorf("agent %s is not active (status: %s)", agentID, string(agent.Status))
	}

	if !HasPermissionForOperation(agent.Permission, method) {
		return fmt.Errorf("agent %s does not have permission for %s operations (has: %s)", agentID, method, agent.Permission)
	}

	if sessionID != "" {
		if as.SessionService == nil {
			return fmt.Errorf("session service unavailable")
		}
		session, err := as.SessionService.GetSession(ctx, sessionID)
		if err != nil || session == nil {
			return fmt.Errorf("session %s not found", sessionID)
		}

		if session.UserID != userID {
			return fmt.Errorf("user %s does not own session %s", userID, sessionID)
		}

		if as.SessionTypeService == nil {
			return fmt.Errorf("session type service unavailable")
		}
		sessionType, err := as.SessionTypeService.GetSessionType(ctx, session.SessionTypeID)
		if err != nil || sessionType == nil {
			return fmt.Errorf("session type %s not found for session %s", session.SessionTypeID, sessionID)
		}

		agentAuthorized := false
		for _, allowedGroup := range sessionType.AgentGroups {
			if as.AgentGroupService == nil {
				return fmt.Errorf("agent group service unavailable")
			}
			isInGroup, err := as.AgentGroupService.IsAgentInGroup(ctx, agentID, allowedGroup)
			if err != nil {
				return fmt.Errorf("failed to verify agent %s membership in group %s: %w", agentID, allowedGroup, err)
			}
			if isInGroup {
				agentAuthorized = true
				break
			}
		}

		if len(sessionType.AgentGroups) == 0 {
			agentAuthorized = true
		}

		if !agentAuthorized {
			return fmt.Errorf("agent %s is not authorized for session type %s (allowed groups: %v)",
				agentID, sessionType.TypeID, sessionType.AgentGroups)
		}
	}

	return nil
}

// redactSearchText returns the URL's query string without the text of a search, which is user content.
func redactSearchText(u *url.URL) string {
	values := u.Query()
	for _, name := range []string{"query", "q"} {
		if values.Has(name) {
			values.Set(name, "REDACTED")
		}
	}
	return values.Encode()
}

// accessLogFormatter writes the same line as gin's default logger, without colors and search text.
func accessLogFormatter(param gin.LogFormatterParams) string {
	path := param.Request.URL.Path
	if query := redactSearchText(param.Request.URL); query != "" {
		path += "?" + query
	}
	return fmt.Sprintf("[GIN] %v | %3d | %13v | %15s | %-7s %#v\n%s",
		param.TimeStamp.Format("2006/01/02 - 15:04:05"),
		param.StatusCode, param.Latency, param.ClientIP, param.Method, path, param.ErrorMessage)
}

// InteractionLoggingMiddleware logs all agent interactions and increments project_usage_daily counters.
func InteractionLoggingMiddleware(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		startTime := time.Now()
		path := c.Request.URL.Path
		method := c.Request.Method

		if strings.HasPrefix(path, "/health") || !IsAgentOnlyEndpoint(path, method) {
			c.Next()
			return
		}

		c.Next()

		agentID := c.Query("agent_id")
		userID := c.Query("user_id")
		if agentID == "" || userID == "" {
			return
		}

		sessionID := c.Param("sessionId")
		if sessionID == "" {
			pathParts := strings.Split(strings.TrimPrefix(path, "/"), "/")
			if len(pathParts) >= 3 && pathParts[0] == "sessions" && pathParts[1] == "v1" {
				sessionID = pathParts[2]
			}
		}

		operation := ClassifySessionOperation(path, method, c.Query("query") != "" || c.Query("q") != "")
		statusCode := c.Writer.Status()
		messageCount := int64(c.GetInt(ginContextMessageCountKey))
		projectID := tenant.ProjectIDFromContext(c.Request.Context())

		interactionLog := &logging.AgentInteractionLog{
			LogID:     uuid.New().String(),
			ProjectID: projectID,
			AgentID:   agentID,
			UserID:    userID,
			Operation: operation,
			Endpoint:  path,
			Method:    method,
			SessionID: sessionID,
			Success:   statusCode < 400,
			Timestamp: startTime,
			RequestData: map[string]interface{}{
				"status_code":      statusCode,
				"response_time_ms": time.Since(startTime).Milliseconds(),
				"query_params":     redactSearchText(c.Request.URL),
			},
		}

		if statusCode >= 400 {
			interactionLog.ErrorMsg = fmt.Sprintf("HTTP %d", statusCode)
		}

		go func() {
			ctx, cancel := context.WithTimeout(tenant.WithProjectID(context.Background(), projectID), 5*time.Second)
			defer cancel()

			if as.Orchestrator != nil {
				if err := as.Orchestrator.LogAgentInteraction(ctx, interactionLog); err != nil {
					as.Logger.Error("Failed to log agent interaction",
						zap.String("agent_id", agentID),
						zap.String("operation", operation),
						zap.Error(err))
				}
			}

			if statusCode < 400 && as.Metering != nil {
				var msgDelta, epDelta, searchDelta int64
				switch operation {
				case "create_memory", "create_knowledge", "update_knowledge":
					msgDelta = messageCount
					epDelta = 1
				case "search_memory", "search_knowledge":
					searchDelta = 1
				}
				if msgDelta > 0 || epDelta > 0 || searchDelta > 0 {
					if err := as.Metering.IncrementDailyUsage(ctx, projectID, msgDelta, epDelta, searchDelta); err != nil {
						as.Logger.Error("Failed to increment daily usage",
							zap.String("project_id", projectID),
							zap.String("operation", operation),
							zap.Error(err))
					}
				}
			}
		}()
	}
}

// ClassifySessionOperation maps a session API path and HTTP method to an operation name.
func ClassifySessionOperation(path, method string, hasSearchQuery bool) string {
	// /sessions/v1/:sessionId/<resource>/<action>. Compare whole segments, because the session ID is chosen
	// by the client and may itself be "memories" or "search".
	var resource, action string
	segments := strings.Split(strings.Trim(path, "/"), "/")
	if len(segments) > 3 {
		resource = segments[3]
	}
	if len(segments) > 4 {
		action = segments[4]
	}
	isSearchPath := action == "search"

	switch resource {
	case "memories":
		switch method {
		case http.MethodGet:
			if isSearchPath {
				return "search_memory"
			}
			return "get_memory"
		case http.MethodPost:
			return "create_memory"
		case http.MethodDelete:
			return "delete_memory"
		}
	case "knowledge":
		switch method {
		case http.MethodGet:
			if isSearchPath || hasSearchQuery {
				return "search_knowledge"
			}
			return "get_knowledge"
		case http.MethodPost:
			return "create_knowledge"
		case http.MethodPut, http.MethodPatch:
			return "update_knowledge"
		case http.MethodDelete:
			return "delete_knowledge"
		}
	}

	return "unknown"
}

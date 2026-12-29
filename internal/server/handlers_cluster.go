package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/orchestrator/agentgroups"
	"github.com/aionis-ai/aionis/internal/orchestrator/agents"
	"github.com/aionis-ai/aionis/internal/orchestrator/logging"
	"github.com/aionis-ai/aionis/internal/orchestrator/sessions"
	"github.com/aionis-ai/aionis/internal/orchestrator/sessiontypes"
	"github.com/aionis-ai/aionis/internal/orchestrator/users"
	"github.com/aionis-ai/aionis/internal/tenant"
	"github.com/aionis-ai/aionis/internal/zerrors"
)

func createSession(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req sessions.CreateSessionRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}

		if req.SessionID == "" || req.UserID == "" || req.SessionTypeID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "session_id, user_id, and session_type_id are required"})
			return
		}

		if !tenant.IsCanonicalScopeID(c.Request.Context(), req.SessionID) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "session_id cannot start or end with spaces, or start with the project ID"})
			return
		}

		var session *sessions.Session
		err := as.MemoryService.StartSession(c.Request.Context(), req.SessionID, func(ctx context.Context) error {
			var err error
			session, err = as.SessionService.CreateSession(ctx, &req)
			return err
		})
		if err != nil {
			as.Logger.Error("Failed to create session", zap.Error(err))
			if errors.Is(err, zerrors.ErrConflict) || strings.Contains(err.Error(), "already exists") {
				c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create session"})
			}
			return
		}

		c.JSON(http.StatusCreated, session)
	}
}

// deleteSessionWithContent deletes a session's graph data and messages, and then the session itself, so a
// failure leaves the session in place for a retry.
func (as *AppState) deleteSessionWithContent(ctx context.Context, sessionID string) error {
	return as.MemoryService.DeleteSessionData(ctx, sessionID, func(ctx context.Context) error {
		return as.SessionService.DeleteSession(ctx, &sessions.DeleteSessionRequest{SessionID: sessionID})
	})
}

func deleteSession(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID := c.Param("sessionId")
		if sessionID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "sessionId is required"})
			return
		}

		if err := as.deleteSessionWithContent(c.Request.Context(), sessionID); err != nil {
			as.Logger.Error("Failed to delete session", zap.String("session_id", sessionID), zap.Error(err))
			if strings.Contains(err.Error(), "not found") {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete session"})
			}
			return
		}

		c.JSON(http.StatusOK, gin.H{"message": "Session deleted successfully"})
	}
}

func createUser(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := uuid.New().String()
		as.Logger.Info("DEBUG: createUser called",
			zap.String("request_id", requestID),
			zap.String("method", c.Request.Method),
			zap.String("url", c.Request.URL.String()),
			zap.String("user_agent", c.Request.UserAgent()),
			zap.String("remote_addr", c.Request.RemoteAddr))

		var req users.CreateUserRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}

		user, err := as.UserService.CreateUser(c.Request.Context(), &req)
		if err != nil {
			as.Logger.Error("Failed to create user", zap.Error(err))
			if errors.Is(err, zerrors.ErrConflict) || strings.Contains(err.Error(), "user already exists") {
				c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
			return
		}

		c.JSON(http.StatusCreated, user)
	}
}

// deleteUser deletes the user's sessions with their content, and then the user. If a step fails, the user
// stays in place and the call can be retried.
func deleteUser(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.Param("userId")
		if userID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "userId parameter is required"})
			return
		}

		ctx := c.Request.Context()
		sessionIDs, err := as.SessionService.ListUserSessionIDs(ctx, userID)
		if err != nil {
			as.Logger.Error("Failed to list user sessions", zap.String("user_id", userID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete user"})
			return
		}
		for _, sessionID := range sessionIDs {
			if err := as.deleteSessionWithContent(ctx, sessionID); err != nil {
				as.Logger.Error("Failed to delete user session", zap.String("user_id", userID), zap.String("session_id", sessionID), zap.Error(err))
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete user"})
				return
			}
		}

		if err := as.UserService.DeleteUser(ctx, userID); err != nil {
			as.Logger.Error("Failed to delete user", zap.String("user_id", userID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete user"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"message": "User deleted successfully"})
	}
}

func registerAgent(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req agents.RegisterAgentRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}

		if err := req.Validate(); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		agent, err := as.AgentService.RegisterAgent(c.Request.Context(), &req)
		if err != nil {
			as.Logger.Error("Failed to register agent", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to register agent"})
			return
		}

		c.JSON(http.StatusCreated, gin.H{
			"agent_id":    agent.ID,
			"name":        agent.Name,
			"permission":  agent.Permission,
			"description": agent.Description,
			"status":      string(agent.Status),
			"guest":       agent.Guest,
			"created_at":  agent.CreatedAt.Format(time.RFC3339),
		})
	}
}

func getAgent(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		agentID := c.Param("agentId")
		if agentID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "agentId parameter is required"})
			return
		}

		agent, err := as.AgentService.GetAgent(c.Request.Context(), agentID)
		if err != nil {
			as.Logger.Error("Failed to get agent", zap.String("agent_id", agentID), zap.Error(err))
			c.JSON(http.StatusNotFound, gin.H{"error": "Agent not found"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"agent_id":    agent.ID,
			"name":        agent.Name,
			"permission":  agent.Permission,
			"description": agent.Description,
			"status":      string(agent.Status),
			"guest":       agent.Guest,
			"created_at":  agent.CreatedAt.Format(time.RFC3339),
			"updated_at":  agent.UpdatedAt.Format(time.RFC3339),
		})
	}
}

func updateAgent(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		agentID := c.Param("agentId")
		if agentID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "agentId parameter is required"})
			return
		}

		var reqBody struct {
			Variable string      `json:"variable"`
			Value    interface{} `json:"value"`
		}
		if err := c.ShouldBindJSON(&reqBody); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}
		if reqBody.Variable == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "variable is required"})
			return
		}

		agent, err := as.AgentService.UpdateAgent(c.Request.Context(), agentID, reqBody.Variable, reqBody.Value)
		if err != nil {
			as.Logger.Error("Failed to update agent", zap.String("agent_id", agentID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update agent"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"agent_id":    agent.ID,
			"name":        agent.Name,
			"permission":  agent.Permission,
			"description": agent.Description,
			"status":      string(agent.Status),
			"guest":       agent.Guest,
			"updated_at":  agent.UpdatedAt.Format(time.RFC3339),
			"message":     "Agent updated successfully",
		})
	}
}

func deleteAgent(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		agentID := c.Param("agentId")
		if agentID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "agentId parameter is required"})
			return
		}

		req := &agents.DeleteAgentRequest{AgentID: agentID}
		if err := req.Validate(); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		if err := as.AgentService.DeleteAgent(c.Request.Context(), req); err != nil {
			as.Logger.Error("Failed to delete agent", zap.String("agent_id", agentID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete agent"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"message":    "Agent deleted successfully",
			"agent_id":   agentID,
			"deleted_at": time.Now().Format(time.RFC3339),
		})
	}
}

func listAgents(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := &agents.ListAgentsRequest{}
		if permissionStr := c.Query("permission"); permissionStr != "" {
			req.Permission = &permissionStr
		}
		if guestStr := c.Query("guest"); guestStr != "" {
			if guest, err := strconv.ParseBool(guestStr); err == nil {
				req.Guest = &guest
			}
		}

		agentList, err := as.AgentService.ListAgents(c.Request.Context(), req)
		if err != nil {
			as.Logger.Error("Failed to list agents", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list agents"})
			return
		}

		agentResponses := make([]gin.H, len(agentList))
		for i, agent := range agentList {
			agentResponses[i] = gin.H{
				"agent_id":    agent.ID,
				"name":        agent.Name,
				"permission":  agent.Permission,
				"description": agent.Description,
				"status":      string(agent.Status),
				"guest":       agent.Guest,
				"created_at":  agent.CreatedAt.Format(time.RFC3339),
				"updated_at":  agent.UpdatedAt.Format(time.RFC3339),
			}
		}

		c.JSON(http.StatusOK, gin.H{
			"agents": agentResponses,
			"count":  len(agentResponses),
			"filters": gin.H{
				"permission": req.Permission,
				"guest":      req.Guest,
			},
		})
	}
}

func registerAgentGroup(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req agentgroups.RegisterAgentGroupRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}
		if err := req.Validate(); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		group, err := as.AgentGroupService.RegisterAgentGroup(c.Request.Context(), &req)
		if err != nil {
			as.Logger.Error("Failed to register agent group", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to register agent group"})
			return
		}

		c.JSON(http.StatusCreated, gin.H{
			"agent_group_id": group.ID,
			"name":           group.Name,
			"description":    group.Description,
			"created_at":     group.CreatedAt.Format(time.RFC3339),
		})
	}
}

func listAgentGroups(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		groups, err := as.AgentGroupService.ListAgentGroups(c.Request.Context(), &agentgroups.ListAgentGroupRequest{})
		if err != nil {
			as.Logger.Error("Failed to list agent groups", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list agent groups"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"agent_groups": groups})
	}
}

func getAgentGroup(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		groupID := c.Param("groupId")
		if groupID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "groupId parameter is required"})
			return
		}

		group, err := as.AgentGroupService.GetAgentGroup(c.Request.Context(), groupID)
		if err != nil {
			as.Logger.Error("Failed to get agent group", zap.String("group_id", groupID), zap.Error(err))
			c.JSON(http.StatusNotFound, gin.H{"error": "Agent group not found"})
			return
		}

		c.JSON(http.StatusOK, group)
	}
}

func updateAgentGroup(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		groupID := c.Param("groupId")
		if groupID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "groupId parameter is required"})
			return
		}

		var reqBody struct {
			Variable string      `json:"variable"`
			Value    interface{} `json:"value"`
		}
		if err := c.ShouldBindJSON(&reqBody); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}
		if reqBody.Variable == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "variable is required"})
			return
		}

		group, err := as.AgentGroupService.UpdateAgentGroup(c.Request.Context(), groupID, reqBody.Variable, reqBody.Value)
		if err != nil {
			as.Logger.Error("Failed to update agent group", zap.String("group_id", groupID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update agent group"})
			return
		}

		c.JSON(http.StatusOK, group)
	}
}

func deleteAgentGroup(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		groupID := c.Param("groupId")
		if groupID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "groupId parameter is required"})
			return
		}

		req := &agentgroups.DeleteAgentGroupRequest{AgentGroupID: groupID}
		if err := req.Validate(); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		if err := as.AgentGroupService.DeleteAgentGroup(c.Request.Context(), req); err != nil {
			as.Logger.Error("Failed to delete agent group", zap.String("group_id", groupID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete agent group"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"message": "Agent group deleted successfully"})
	}
}

func registerSessionType(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req sessiontypes.RegisterSessionTypeRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}

		sessionType, err := as.SessionTypeService.RegisterSessionType(c.Request.Context(), &req)
		if err != nil {
			as.Logger.Error("Failed to register session type", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to register session type"})
			return
		}

		c.JSON(http.StatusCreated, sessionType)
	}
}

func listSessionTypes(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		agentGroupID := c.Query("agent_group_id")
		var agentGroupPtr *string
		if agentGroupID != "" {
			agentGroupPtr = &agentGroupID
		}

		sessionTypes, err := as.SessionTypeService.ListSessionTypes(c.Request.Context(), agentGroupPtr)
		if err != nil {
			as.Logger.Error("Failed to list session types", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list session types"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"session_types": sessionTypes})
	}
}

func getSessionType(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionTypeID := c.Param("sessionTypeId")
		sessionType, err := as.SessionTypeService.GetSessionType(c.Request.Context(), sessionTypeID)
		if err != nil {
			as.Logger.Error("Failed to get session type", zap.String("session_type_id", sessionTypeID), zap.Error(err))
			c.JSON(http.StatusNotFound, gin.H{"error": "Session type not found"})
			return
		}

		c.JSON(http.StatusOK, sessionType)
	}
}

func updateSessionType(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionTypeID := c.Param("sessionTypeId")

		var reqBody struct {
			Variable string      `json:"variable"`
			Value    interface{} `json:"value"`
		}
		if err := c.ShouldBindJSON(&reqBody); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}
		if reqBody.Variable == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "variable is required"})
			return
		}

		sessionType, err := as.SessionTypeService.UpdateSessionType(c.Request.Context(), sessionTypeID, reqBody.Variable, reqBody.Value)
		if err != nil {
			as.Logger.Error("Failed to update session type", zap.String("session_type_id", sessionTypeID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update session type"})
			return
		}

		c.JSON(http.StatusOK, sessionType)
	}
}

func deleteSessionType(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionTypeID := c.Param("sessionTypeId")
		if err := as.SessionTypeService.DeleteSessionType(c.Request.Context(), sessionTypeID); err != nil {
			as.Logger.Error("Failed to delete session type", zap.String("session_type_id", sessionTypeID), zap.Error(err))
			switch {
			case errors.Is(err, zerrors.ErrConflict):
				c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			case errors.Is(err, zerrors.ErrNotFound):
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete session type"})
			}
			return
		}

		c.JSON(http.StatusOK, gin.H{"message": "Session type deleted successfully"})
	}
}

func monitorAgent(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		agentID := c.Param("agentId")
		if agentID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "agent_id is required"})
			return
		}

		timeRange := logging.TimeRange{
			StartTime: time.Now().Add(-24 * time.Hour),
			EndTime:   time.Now(),
		}
		if startStr := c.Query("start_time"); startStr != "" {
			if start, err := time.Parse(time.RFC3339, startStr); err == nil {
				timeRange.StartTime = start
			}
		}
		if endStr := c.Query("end_time"); endStr != "" {
			if end, err := time.Parse(time.RFC3339, endStr); err == nil {
				timeRange.EndTime = end
			}
		}

		analytics, err := as.Orchestrator.MonitorAgent(c.Request.Context(), agentID, timeRange)
		if err != nil {
			as.Logger.Error("Failed to get agent analytics", zap.String("agent_id", agentID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve agent analytics"})
			return
		}

		c.JSON(http.StatusOK, analytics)
	}
}

func monitorSession(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID := c.Param("sessionId")
		if sessionID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "session_id is required"})
			return
		}

		analytics, err := as.Orchestrator.MonitorSession(c.Request.Context(), sessionID)
		if err != nil {
			as.Logger.Error("Failed to get session analytics", zap.String("session_id", sessionID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve session analytics"})
			return
		}

		c.JSON(http.StatusOK, analytics)
	}
}

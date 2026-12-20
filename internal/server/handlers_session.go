package server

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/memory"
)

func getMemory(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID := c.Param("sessionId")
		agentID := c.Query("agent_id")
		userID := c.Query("user_id")

		if sessionID == "" || agentID == "" || userID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "sessionId, agent_id, and user_id are required"})
			return
		}

		lastN := 10
		if lastNStr := c.Query("last_n"); lastNStr != "" {
			if parsed, err := strconv.Atoi(lastNStr); err == nil && parsed > 0 {
				lastN = parsed
			}
		}

		ctx := c.Request.Context()
		opts := make([]memory.FilterOption, 0)
		mem, err := as.MemoryService.GetMemory(ctx, sessionID, agentID, lastN, opts...)
		if err != nil {
			as.Logger.Error("Failed to get memory", zap.String("session_id", sessionID), zap.Error(err))
			c.JSON(http.StatusNotFound, gin.H{"error": "memory not found"})
			return
		}

		c.JSON(http.StatusOK, mem)
	}
}

func createMemory(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID := c.Param("sessionId")

		var req memory.AddMemoryRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		memoryData := &memory.Memory{
			Messages:  req.Messages,
			Metadata:  req.Metadata,
			SessionID: sessionID,
		}

		userID := c.Query("user_id")
		agentID := c.Query("agent_id")

		if len(req.Messages) > 0 {
			if agentID == "" && req.Messages[0].AgentID != "" {
				agentID = req.Messages[0].AgentID
			}
			if userID == "" {
				if userIDFromMsg, ok := req.Messages[0].Metadata["user_id"].(string); ok {
					userID = userIDFromMsg
				}
			}
		}

		if agentID == "" || userID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "agent_id and user_id are required (provide in query params or message data)"})
			return
		}

		memoryData.AgentID = agentID

		if memoryData.Metadata == nil {
			memoryData.Metadata = make(map[string]any)
		}
		memoryData.Metadata["user_id"] = userID

		ctx := c.Request.Context()
		if err := as.MemoryService.PutMemory(ctx, sessionID, agentID, memoryData, false); err != nil {
			as.Logger.Error("Failed to create memory", zap.String("session_id", sessionID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create memory"})
			return
		}

		c.JSON(http.StatusCreated, gin.H{"message": "Memory created"})
	}
}

func deleteMemory(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID := c.Param("sessionId")
		agentID := c.Query("agent_id")
		userID := c.Query("user_id")

		if agentID == "" || userID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "agent_id and user_id are required"})
			return
		}

		ctx := c.Request.Context()
		messages, err := as.MemoryService.GetMessages(ctx, sessionID, agentID, -1, uuid.Nil)
		if err != nil {
			as.Logger.Error("Failed to get messages for deletion", zap.String("session_id", sessionID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete memory"})
			return
		}

		var messageUUIDs []uuid.UUID
		for _, msg := range messages {
			messageUUIDs = append(messageUUIDs, msg.UUID)
		}

		if len(messageUUIDs) > 0 {
			if err := as.MemoryService.DeleteMessages(ctx, sessionID, agentID, messageUUIDs); err != nil {
				as.Logger.Error("Failed to delete messages", zap.String("session_id", sessionID), zap.Error(err))
				c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete memory"})
				return
			}
		}

		c.JSON(http.StatusOK, gin.H{"message": "Memory deleted"})
	}
}

func searchMemory(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID := c.Param("sessionId")

		var params struct {
			Query   string `form:"query"`
			Q       string `form:"q"`
			AgentID string `form:"agent_id" binding:"required"`
			UserID  string `form:"user_id" binding:"required"`
			Limit   int    `form:"limit"`
		}

		if err := c.ShouldBindQuery(&params); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		searchText := params.Query
		if searchText == "" {
			searchText = params.Q
		}
		if searchText == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "query or q parameter is required"})
			return
		}

		if params.Limit <= 0 {
			params.Limit = 10
		}

		query := memory.MemorySearchQuery{
			Text:    searchText,
			AgentID: params.AgentID,
			Limit:   params.Limit,
			Metadata: map[string]any{
				"session_id": sessionID,
			},
		}

		ctx := c.Request.Context()
		results, err := as.MemoryService.SearchMemory(ctx, &query)
		if err != nil {
			as.Logger.Error("Failed to search memory", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "search failed"})
			return
		}

		c.JSON(http.StatusOK, results)
	}
}

func extractMessageUUIDs(messages []memory.Message) []uuid.UUID {
	uuids := make([]uuid.UUID, len(messages))
	for i, msg := range messages {
		uuids[i] = msg.UUID
	}
	return uuids
}

func searchKnowledge(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID := c.Param("sessionId")

		var queryParams struct {
			Query   string `form:"query" binding:"required"`
			AgentID string `form:"agent_id" binding:"required"`
			UserID  string `form:"user_id" binding:"required"`
			Limit   int    `form:"limit"`
		}

		if err := c.ShouldBindQuery(&queryParams); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		if queryParams.Limit <= 0 {
			queryParams.Limit = 10
		}

		searchQuery := &memory.MemorySearchQuery{
			Text:     queryParams.Query,
			AgentID:  queryParams.AgentID,
			Limit:    queryParams.Limit,
			MinScore: 0.7,
			Metadata: map[string]any{
				"session_id": sessionID,
			},
		}

		ctx := c.Request.Context()
		results, err := as.MemoryService.SearchMemory(ctx, searchQuery)
		if err != nil {
			as.Logger.Error("Failed to search knowledge",
				zap.Error(err),
				zap.String("session_id", sessionID),
				zap.String("agent_id", queryParams.AgentID))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "search failed"})
			return
		}

		as.Logger.Debug("Knowledge search completed",
			zap.String("session_id", sessionID),
			zap.String("agent_id", queryParams.AgentID),
			zap.String("query", queryParams.Query),
			zap.Int("results_count", results.TotalCount))

		c.JSON(http.StatusOK, results)
	}
}

func createKnowledge(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID := c.Param("sessionId")

		var req memory.AddMemoryRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		agentID := c.Query("agent_id")
		userID := c.Query("user_id")

		if agentID == "" || userID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "agent_id and user_id are required"})
			return
		}

		for i := range req.Messages {
			if req.Messages[i].AgentID == "" {
				req.Messages[i].AgentID = agentID
			}
			if req.Messages[i].SessionID == "" {
				req.Messages[i].SessionID = sessionID
			}
		}

		ctx := c.Request.Context()
		mem := &memory.Memory{
			Messages:  req.Messages,
			AgentID:   agentID,
			SessionID: sessionID,
			Metadata: map[string]any{
				"user_id": userID,
			},
		}

		if err := as.MemoryService.PutMemory(ctx, sessionID, agentID, mem, false); err != nil {
			as.Logger.Error("Failed to create knowledge", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusCreated, gin.H{
			"message":        "Knowledge created successfully",
			"session_id":     sessionID,
			"messages_count": len(req.Messages),
		})
	}
}

func updateKnowledge(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID := c.Param("sessionId")

		var req struct {
			Messages []memory.Message `json:"messages"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		agentID := c.Query("agent_id")
		userID := c.Query("user_id")

		if agentID == "" || userID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "agent_id and user_id are required"})
			return
		}

		if len(req.Messages) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "messages are required and cannot be empty"})
			return
		}
		for i := range req.Messages {
			if req.Messages[i].Content == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "message content cannot be empty"})
				return
			}
			if req.Messages[i].AgentID == "" {
				req.Messages[i].AgentID = agentID
			}
			if req.Messages[i].SessionID == "" {
				req.Messages[i].SessionID = sessionID
			}
		}

		ctx := c.Request.Context()
		opts := make([]memory.FilterOption, 0)
		currentMemory, err := as.MemoryService.GetMemory(ctx, sessionID, agentID, -1, opts...)
		if err != nil {
			as.Logger.Error("Failed to get current knowledge", zap.Error(err))
			c.JSON(http.StatusNotFound, gin.H{"error": "knowledge not found"})
			return
		}

		messageUUIDs := extractMessageUUIDs(currentMemory.Messages)
		if len(messageUUIDs) > 0 {
			if err := as.MemoryService.DeleteMessages(ctx, sessionID, agentID, messageUUIDs); err != nil {
				as.Logger.Error("Failed to delete old knowledge", zap.Error(err))
				c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update knowledge"})
				return
			}
		}

		mem := &memory.Memory{
			Messages:  req.Messages,
			AgentID:   agentID,
			SessionID: sessionID,
			Metadata: map[string]any{
				"user_id": userID,
			},
		}
		if err := as.MemoryService.PutMemory(ctx, sessionID, agentID, mem, false); err != nil {
			as.Logger.Error("Failed to store updated knowledge", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update knowledge"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"message":        "Knowledge updated",
			"session_id":     sessionID,
			"messages_count": len(req.Messages),
		})
	}
}

func deleteKnowledge(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID := c.Param("sessionId")
		agentID := c.Query("agent_id")
		userID := c.Query("user_id")

		if sessionID == "" || agentID == "" || userID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "sessionId, agent_id, and user_id are required"})
			return
		}

		ctx := c.Request.Context()
		opts := make([]memory.FilterOption, 0)
		existingMemory, err := as.MemoryService.GetMemory(ctx, sessionID, agentID, -1, opts...)
		if err != nil {
			as.Logger.Warn("No existing knowledge found to delete", zap.Error(err))
			c.JSON(http.StatusOK, gin.H{
				"message": "Knowledge deleted successfully (nothing to delete)",
			})
			return
		}

		if len(existingMemory.Messages) > 0 {
			existingUUIDs := extractMessageUUIDs(existingMemory.Messages)
			if err := as.MemoryService.DeleteMessages(ctx, sessionID, agentID, existingUUIDs); err != nil {
				as.Logger.Error("Failed to delete knowledge", zap.Error(err))
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete knowledge"})
				return
			}
		}

		c.JSON(http.StatusOK, gin.H{
			"message":       "Knowledge deleted successfully",
			"deleted_count": len(existingMemory.Messages),
		})
	}
}

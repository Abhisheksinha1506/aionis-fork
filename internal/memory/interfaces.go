package memory

import (
	"context"

	"github.com/google/uuid"
)

// VectorStore defines the interface for vector similarity operations
type VectorStore interface {
	// Store a vector with associated metadata
	StoreVector(ctx context.Context, id string, vector []float32, metadata map[string]any) error
	// Store multiple vectors
	StoreVectors(ctx context.Context, vectors []VectorData) error
	// Search for similar vectors
	SearchSimilar(ctx context.Context, query []float32, limit int, threshold float64, filters map[string]any) ([]VectorSearchResult, error)
	// Delete vectors by ID
	DeleteVectors(ctx context.Context, ids []string) error
	// Update vector metadata
	UpdateVectorMetadata(ctx context.Context, id string, metadata map[string]any) error
}

// VectorData represents a vector with its metadata
type VectorData struct {
	ID       string         `json:"id"`
	Vector   []float32      `json:"vector"`
	Metadata map[string]any `json:"metadata"`
}

// VectorSearchResult represents a vector search result
type VectorSearchResult struct {
	ID       string         `json:"id"`
	Score    float64        `json:"score"`
	Metadata map[string]any `json:"metadata"`
}

// SearchService defines the search service interface
type SearchService interface {
	// Search for messages
	SearchMessages(ctx context.Context, query string, agentID string, limit int, threshold float64) ([]Message, error)
	// Search for facts
	SearchFacts(ctx context.Context, query string, agentID string, limit int, threshold float64) ([]Fact, error)
}

// TokenCounter defines the interface for counting tokens in text
type TokenCounter interface {
	// Count tokens in text
	CountTokens(text string) int
	// Count tokens in multiple texts
	CountTokensBatch(texts []string) []int
}

// MemoryService defines the memory service interface
type MemoryService interface {
	// Service lifecycle
	Initialize(ctx context.Context) error
	StartupHealthCheck(ctx context.Context) error
	Close(ctx context.Context) error
	HealthCheck(ctx context.Context) error

	// Memory operations
	GetMemory(ctx context.Context, sessionID, agentID string, lastNMessages int, opts ...FilterOption) (*Memory, error)
	PutMemory(ctx context.Context, sessionID, agentID string, memory *Memory, skipProcessing bool) error
	// ReplaceMemory stores memory and then removes the agent's older messages in the session, as one step
	ReplaceMemory(ctx context.Context, sessionID, agentID string, memory *Memory) error
	// DeleteSessionData removes the messages and knowledge graph data of every agent in the session, then
	// runs finish before any other write to the session can start
	DeleteSessionData(ctx context.Context, sessionID string, finish func(ctx context.Context) error) error
	// StartSession runs create for a session ID that has no active session, after clearing leftover graph data.
	// It returns an ErrConflict error if messages of an earlier session are still stored under the ID
	StartSession(ctx context.Context, sessionID string, create func(ctx context.Context) error) error
	SearchMemory(ctx context.Context, query *MemorySearchQuery) (*MemorySearchResult, error)

	// Message operations
	GetMessages(ctx context.Context, sessionID, agentID string, lastNMessages int, beforeUUID uuid.UUID) ([]Message, error)
	GetMessagesByUUID(ctx context.Context, sessionID, agentID string, uuids []uuid.UUID) ([]Message, error)
	DeleteMessages(ctx context.Context, sessionID, agentID string, messageUUIDs []uuid.UUID) error
}

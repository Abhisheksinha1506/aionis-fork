package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
)

const defaultWorkerURL = "http://127.0.0.1:8091"

// KnowledgeClient calls the persistent Python knowledge worker over HTTP.
type KnowledgeClient struct {
	workerURL    string
	workerSecret string
	httpClient   *http.Client
	logger       *zap.Logger
	mu           sync.Mutex
	initialized  bool
}

// KnowledgeEpisodeResult represents the result from adding an episode.
type KnowledgeEpisodeResult struct {
	EpisodeUUID  string   `json:"episode_uuid"`
	EpisodeName  string   `json:"episode_name"`
	NodesCreated int      `json:"nodes_created"`
	EdgesCreated int      `json:"edges_created"`
	NodeUUIDs    []string `json:"node_uuids"`
	EdgeUUIDs    []string `json:"edge_uuids"`
}

// KnowledgeDeleteRequest selects the graph data to remove for one agent within one tenant-scoped group.
type KnowledgeDeleteRequest struct {
	GroupID      string   `json:"group_id"`
	AgentID      string   `json:"agent_id"`
	MessageUUIDs []string `json:"message_uuids"`
	// SourceDescription identifies the agent's episodes stored without message UUIDs; all of them are removed.
	SourceDescription string `json:"source_description"`
}

// KnowledgeDeleteResult reports what DeleteMessages removed and what is left for the agent.
type KnowledgeDeleteResult struct {
	Episodes            [][]string `json:"episodes"`              // message UUIDs held by each removed episode
	IndexedMessageUUIDs []string   `json:"indexed_message_uuids"` // message UUIDs the graph still holds
}

// KnowledgeSearchResult represents search results.
type KnowledgeSearchResult struct {
	Results []KnowledgeEdge `json:"results"`
	Count   int             `json:"count"`
}

// KnowledgeEdge represents an edge in the knowledge graph.
type KnowledgeEdge struct {
	UUID           string   `json:"uuid"`
	Name           string   `json:"name"`
	Fact           string   `json:"fact"`
	SourceNodeUUID string   `json:"source_node_uuid"`
	TargetNodeUUID string   `json:"target_node_uuid"`
	CreatedAt      string   `json:"created_at"`
	ValidAt        *string  `json:"valid_at"`
	Episodes       []string `json:"episodes"`
}

// KnowledgeEpisodesResult represents episodes.
type KnowledgeEpisodesResult struct {
	Episodes []KnowledgeEpisode `json:"episodes"`
	Count    int                `json:"count"`
}

// KnowledgeEpisode represents an episode.
type KnowledgeEpisode struct {
	UUID              string   `json:"uuid"`
	Name              string   `json:"name"`
	Content           string   `json:"content"`
	Source            string   `json:"source"`
	SourceDescription string   `json:"source_description"`
	CreatedAt         string   `json:"created_at"`
	ValidAt           string   `json:"valid_at"`
	GroupID           string   `json:"group_id"`
	EntityEdges       []string `json:"entity_edges"`
}

func newPooledHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

// NewHTTPKnowledgeClient creates a KnowledgeClient backed by the persistent worker HTTP service.
// workerSecret authenticates requests to the worker; it may be empty only when the worker allows it.
func NewHTTPKnowledgeClient(workerURL, workerSecret string, timeout time.Duration, logger *zap.Logger) *KnowledgeClient {
	if workerURL == "" {
		workerURL = os.Getenv("AIONIS_WORKER_URL")
	}
	if workerURL == "" {
		workerURL = os.Getenv("AIONIS_WORKER_URL")
	}
	if workerURL == "" {
		workerURL = defaultWorkerURL
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	return &KnowledgeClient{
		workerURL:    strings.TrimRight(workerURL, "/"),
		workerSecret: workerSecret,
		httpClient:   newPooledHTTPClient(timeout),
		logger:       logger,
	}
}

// NewKnowledgeClient creates a new knowledge graph client using the configured worker URL.
func NewKnowledgeClient(pythonPath, servicePath, neo4jURI, neo4jUser, neo4jPassword, openaiAPIKey string, logger *zap.Logger) *KnowledgeClient {
	return NewHTTPKnowledgeClient("", os.Getenv("AIONIS_WORKER_SECRET"), 30*time.Second, logger)
}

// Initialize verifies that the persistent Python worker is reachable and healthy.
func (g *KnowledgeClient) Initialize(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.initialized {
		return nil
	}

	g.logger.Info("Checking persistent knowledge worker health", zap.String("worker_url", g.workerURL))
	if err := g.checkHealth(ctx); err != nil {
		return fmt.Errorf("knowledge worker unreachable or unhealthy at %s: %w", g.workerURL, err)
	}

	g.initialized = true
	g.logger.Info("Knowledge worker initialized successfully", zap.String("worker_url", g.workerURL))
	return nil
}

// IsInitialized reports whether the client has been initialized.
func (g *KnowledgeClient) IsInitialized() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.initialized
}

// AddEpisode adds an episode to the knowledge graph via the worker HTTP API.
// agentID and messageUUIDs link the episode to its source messages so DeleteMessages can find it.
func (g *KnowledgeClient) AddEpisode(ctx context.Context, name, content, sourceDescription, groupID, episodeType, agentID string, messageUUIDs []string) (*KnowledgeEpisodeResult, error) {
	if !g.IsInitialized() {
		return nil, fmt.Errorf("knowledge extraction client not initialized")
	}

	if episodeType == "" {
		episodeType = "text"
	}

	reqBody := struct {
		Name              string   `json:"name"`
		Content           string   `json:"content"`
		SourceDescription string   `json:"source_description"`
		GroupID           string   `json:"group_id"`
		EpisodeType       string   `json:"episode_type"`
		AgentID           string   `json:"agent_id"`
		MessageUUIDs      []string `json:"message_uuids"`
	}{
		Name:              name,
		Content:           content,
		SourceDescription: sourceDescription,
		GroupID:           groupID,
		EpisodeType:       episodeType,
		AgentID:           agentID,
		MessageUUIDs:      messageUUIDs,
	}

	var result KnowledgeEpisodeResult
	if err := g.postJSON(ctx, "/knowledge/add-episode", reqBody, &result); err != nil {
		return nil, fmt.Errorf("failed to add episode: %w", err)
	}

	g.logger.Debug("Episode added successfully",
		zap.String("episodeUUID", result.EpisodeUUID),
		zap.Int("nodesCreated", result.NodesCreated),
		zap.Int("edgesCreated", result.EdgesCreated))

	return &result, nil
}

// DeleteMessages removes every episode, entity, and relationship derived from the given messages.
// The result lists the removed episodes, which may also have held messages that were not deleted.
func (g *KnowledgeClient) DeleteMessages(ctx context.Context, req KnowledgeDeleteRequest) (*KnowledgeDeleteResult, error) {
	if !g.IsInitialized() {
		return nil, fmt.Errorf("knowledge client not initialized")
	}

	var result KnowledgeDeleteResult
	if err := g.postJSON(ctx, "/knowledge/delete-messages", req, &result); err != nil {
		return nil, fmt.Errorf("failed to delete messages from knowledge graph: %w", err)
	}
	return &result, nil
}

// DeleteGroup removes every episode, entity, and relationship of one group.
func (g *KnowledgeClient) DeleteGroup(ctx context.Context, groupID string) error {
	if !g.IsInitialized() {
		return fmt.Errorf("knowledge client not initialized")
	}

	reqBody := struct {
		GroupID string `json:"group_id"`
	}{GroupID: groupID}
	var result struct{}
	if err := g.postJSON(ctx, "/knowledge/delete-group", reqBody, &result); err != nil {
		return fmt.Errorf("failed to delete group from knowledge graph: %w", err)
	}
	return nil
}

// Search searches the knowledge graph via the worker HTTP API.
func (g *KnowledgeClient) Search(ctx context.Context, query string, groupIDs []string, numResults int) (*KnowledgeSearchResult, error) {
	if !g.IsInitialized() {
		return nil, fmt.Errorf("knowledge extraction client not initialized")
	}

	if numResults <= 0 {
		numResults = 10
	}

	reqBody := struct {
		Query      string   `json:"query"`
		GroupIDs   []string `json:"group_ids,omitempty"`
		NumResults int      `json:"num_results"`
	}{
		Query:      query,
		GroupIDs:   groupIDs,
		NumResults: numResults,
	}

	var result KnowledgeSearchResult
	if err := g.postJSON(ctx, "/knowledge/search", reqBody, &result); err != nil {
		return nil, fmt.Errorf("failed to search knowledge graph: %w", err)
	}

	return &result, nil
}

// GetEpisodes retrieves episodes from the knowledge graph via the worker HTTP API.
func (g *KnowledgeClient) GetEpisodes(ctx context.Context, groupIDs []string, lastN int) (*KnowledgeEpisodesResult, error) {
	if !g.IsInitialized() {
		return nil, fmt.Errorf("knowledge client not initialized")
	}

	if lastN <= 0 {
		lastN = 10
	}

	reqBody := struct {
		GroupIDs []string `json:"group_ids,omitempty"`
		LastN    int      `json:"last_n"`
	}{
		GroupIDs: groupIDs,
		LastN:    lastN,
	}

	var result KnowledgeEpisodesResult
	if err := g.postJSON(ctx, "/knowledge/episodes", reqBody, &result); err != nil {
		return nil, fmt.Errorf("failed to get episodes: %w", err)
	}

	return &result, nil
}

// HealthCheck checks if the persistent worker service is healthy.
func (g *KnowledgeClient) HealthCheck(ctx context.Context) error {
	if !g.IsInitialized() {
		return g.Initialize(ctx)
	}
	return g.checkHealth(ctx)
}

func (g *KnowledgeClient) checkHealth(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.workerURL+"/health", nil)
	if err != nil {
		return fmt.Errorf("failed to create health request: %w", err)
	}

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("health check request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read health response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("worker unhealthy (status %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("failed to parse health check response: %w", err)
	}

	status, ok := result["status"].(string)
	if !ok || status != "healthy" {
		errorMsg, _ := result["error"].(string)
		return fmt.Errorf("service unhealthy: %s", errorMsg)
	}

	return nil
}

func (g *KnowledgeClient) postJSON(ctx context.Context, path string, payload interface{}, out interface{}) error {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.workerURL+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if g.workerSecret != "" {
		req.Header.Set("Authorization", "Bearer "+g.workerSecret)
	}

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request to %s failed: %w", path, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response from %s: %w", path, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("worker returned status %d from %s: %s", resp.StatusCode, path, strings.TrimSpace(string(respBytes)))
	}

	if err := json.Unmarshal(respBytes, out); err != nil {
		return fmt.Errorf("failed to parse response from %s: %w", path, err)
	}

	return nil
}

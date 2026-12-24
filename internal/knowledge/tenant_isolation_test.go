package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/memory"
	"github.com/aionis-ai/aionis/internal/tenant"
)

func TestKnowledgeMemoryService_TenantIsolationAcrossProjects(t *testing.T) {
	var mu sync.Mutex
	episodesByGroup := make(map[string][]string)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
		case "/knowledge/add-episode":
			var req struct {
				Name    string `json:"name"`
				Content string `json:"content"`
				GroupID string `json:"group_id"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			mu.Lock()
			episodesByGroup[req.GroupID] = append(episodesByGroup[req.GroupID], req.Content)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(KnowledgeEpisodeResult{
				EpisodeUUID:  "ep-" + req.GroupID,
				EpisodeName:  req.Name,
				NodesCreated: 1,
				EdgesCreated: 1,
			})
		case "/knowledge/search":
			var req struct {
				Query      string   `json:"query"`
				GroupIDs   []string `json:"group_ids"`
				NumResults int      `json:"num_results"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			mu.Lock()
			var edges []KnowledgeEdge
			for _, gid := range req.GroupIDs {
				for _, content := range episodesByGroup[gid] {
					edges = append(edges, KnowledgeEdge{
						UUID: "edge-" + gid,
						Name: gid,
						Fact: content,
					})
				}
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(KnowledgeSearchResult{
				Results: edges,
				Count:   len(edges),
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewHTTPKnowledgeClient(srv.URL, "", 5*time.Second, zap.NewNop())
	svc := &KnowledgeMemoryService{
		knowledgeClient: client,
		logger:          zap.NewNop(),
	}

	projA := "11111111-1111-1111-1111-111111111111"
	projB := "22222222-2222-2222-2222-222222222222"
	ctxA := tenant.WithProjectID(context.Background(), projA)
	ctxB := tenant.WithProjectID(context.Background(), projB)

	// Same session_id, user_id, and agent_id across two different projects
	sharedSessionID := "sess-shared"
	sharedAgentID := "agent-shared"

	memA := &memory.Memory{
		Messages: []memory.Message{{Role: "user", Content: "Secret A"}},
	}
	memB := &memory.Memory{
		Messages: []memory.Message{{Role: "user", Content: "Secret B"}},
	}

	require.NoError(t, svc.processIntoKnowledgeGraph(ctxA, memA, sharedSessionID, sharedAgentID))
	require.NoError(t, svc.processIntoKnowledgeGraph(ctxB, memB, sharedSessionID, sharedAgentID))

	resA, err := svc.SearchMemory(ctxA, &memory.MemorySearchQuery{
		Text:     "Secret",
		AgentID:  sharedAgentID,
		Metadata: map[string]any{"session_id": sharedSessionID},
		Limit:    10,
	})
	require.NoError(t, err)
	require.Len(t, resA.Facts, 1)
	assert.Contains(t, resA.Facts[0].Content, "Secret A")
	assert.NotContains(t, resA.Facts[0].Content, "Secret B")

	resB, err := svc.SearchMemory(ctxB, &memory.MemorySearchQuery{
		Text:     "Secret",
		AgentID:  sharedAgentID,
		Metadata: map[string]any{"session_id": sharedSessionID},
		Limit:    10,
	})
	require.NoError(t, err)
	require.Len(t, resB.Facts, 1)
	assert.Contains(t, resB.Facts[0].Content, "Secret B")
	assert.NotContains(t, resB.Facts[0].Content, "Secret A")
}

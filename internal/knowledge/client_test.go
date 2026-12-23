package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestKnowledgeClient_ConcurrentInitializeAndRetry(t *testing.T) {
	var healthy atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" && r.Method == http.MethodGet {
			if !healthy.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"status":"unhealthy","error":"neo4j starting"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"healthy","neo4j_connected":true}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	client := NewHTTPKnowledgeClient(srv.URL, "", 2*time.Second, zap.NewNop())
	ctx := context.Background()

	require.Error(t, client.Initialize(ctx))
	assert.False(t, client.IsInitialized(), "failed Initialize must allow retry")

	healthy.Store(true)

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- client.Initialize(ctx)
		}()
	}
	wg.Wait()
	close(errs)

	for e := range errs {
		assert.NoError(t, e)
	}
	assert.True(t, client.IsInitialized())
	require.NoError(t, client.HealthCheck(ctx))
}

func TestKnowledgeClient_AddEpisodeSearchAndEpisodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
		case "/knowledge/add-episode":
			var req struct {
				Name              string `json:"name"`
				Content           string `json:"content"`
				SourceDescription string `json:"source_description"`
				GroupID           string `json:"group_id"`
				EpisodeType       string `json:"episode_type"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.True(t, strings.HasPrefix(req.Content, "--help "))
			assert.Greater(t, len(req.Content), 200*1024)
			_ = json.NewEncoder(w).Encode(KnowledgeEpisodeResult{
				EpisodeUUID:  "ep-123",
				EpisodeName:  req.Name,
				NodesCreated: 2,
				EdgesCreated: 1,
				NodeUUIDs:    []string{"n1", "n2"},
				EdgeUUIDs:    []string{"e1"},
			})
		case "/knowledge/search":
			var req struct {
				Query      string   `json:"query"`
				GroupIDs   []string `json:"group_ids"`
				NumResults int      `json:"num_results"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "acme", req.Query)
			assert.Equal(t, []string{"sess-1"}, req.GroupIDs)
			assert.Equal(t, 5, req.NumResults)
			_ = json.NewEncoder(w).Encode(KnowledgeSearchResult{
				Results: []KnowledgeEdge{{UUID: "edge-1", Name: "ACME", Fact: "ACME Corp"}},
				Count:   1,
			})
		case "/knowledge/episodes":
			var req struct {
				GroupIDs []string `json:"group_ids"`
				LastN    int      `json:"last_n"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, 3, req.LastN)
			_ = json.NewEncoder(w).Encode(KnowledgeEpisodesResult{
				Episodes: []KnowledgeEpisode{{UUID: "ep-123", Name: "ep-large", GroupID: "sess-1"}},
				Count:    1,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewHTTPKnowledgeClient(srv.URL, "", 5*time.Second, zap.NewNop())
	ctx := context.Background()
	require.NoError(t, client.Initialize(ctx))

	largeDashContent := "--help " + strings.Repeat("A", 220*1024)
	epRes, err := client.AddEpisode(ctx, "ep-large", largeDashContent, "unit-test", "sess-1", "conversation", "agent-1", nil)
	require.NoError(t, err)
	assert.Equal(t, "ep-123", epRes.EpisodeUUID)
	assert.Equal(t, "ep-large", epRes.EpisodeName)

	searchRes, err := client.Search(ctx, "acme", []string{"sess-1"}, 5)
	require.NoError(t, err)
	require.Equal(t, 1, searchRes.Count)
	assert.Equal(t, "ACME", searchRes.Results[0].Name)

	episodesRes, err := client.GetEpisodes(ctx, []string{"sess-1"}, 3)
	require.NoError(t, err)
	require.Equal(t, 1, episodesRes.Count)
	assert.Equal(t, "ep-123", episodesRes.Episodes[0].UUID)
}

func TestKnowledgeClient_TimeoutAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
		case "/knowledge/search":
			time.Sleep(150 * time.Millisecond)
			_, _ = w.Write([]byte(`{"results":[],"count":0}`))
		case "/knowledge/add-episode":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"detail":"neo4j error"}`))
		}
	}))
	defer srv.Close()

	client := NewHTTPKnowledgeClient(srv.URL, "", 50*time.Millisecond, zap.NewNop())
	require.NoError(t, client.Initialize(context.Background()))

	_, err := client.Search(context.Background(), "slow", nil, 5)
	require.Error(t, err)

	_, err = client.AddEpisode(context.Background(), "fail", "body", "", "sess-1", "text", "agent-1", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "status 500")
}

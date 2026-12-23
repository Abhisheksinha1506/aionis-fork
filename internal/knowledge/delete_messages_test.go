package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/memory"
	"github.com/aionis-ai/aionis/internal/tenant"
)

const deleteTestProject = "11111111-1111-1111-1111-111111111111"

// newWorkerBackedService returns a service whose worker answers path using handle.
func newWorkerBackedService(t *testing.T, path string, handle http.HandlerFunc) *KnowledgeMemoryService {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
		case path:
			handle(w, r)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return &KnowledgeMemoryService{
		knowledgeClient: NewHTTPKnowledgeClient(srv.URL, 5*time.Second, zap.NewNop()),
		logger:          zap.NewNop(),
	}
}

func TestDeleteFromKnowledgeGraph_ScopesRequest(t *testing.T) {
	var got KnowledgeDeleteRequest
	svc := newWorkerBackedService(t, "/knowledge/delete-messages", func(w http.ResponseWriter, r *http.Request) {
		got = KnowledgeDeleteRequest{}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		_, _ = w.Write([]byte(`{"episodes":[["m1","m2"]],"legacy_episodes_kept":1}`))
	})
	ctx := tenant.WithProjectID(context.Background(), deleteTestProject)
	target := uuid.New()
	oldest := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	episodes, err := svc.deleteFromKnowledgeGraph(ctx, "s1", "a1", []uuid.UUID{target}, []memory.Message{
		{UUID: uuid.New(), CreatedAt: oldest.Add(time.Hour)},
		{UUID: uuid.New(), CreatedAt: oldest},
	})
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"m1", "m2"}}, episodes)
	assert.Equal(t, deleteTestProject+":s1", got.GroupID)
	assert.Equal(t, "a1", got.AgentID)
	assert.Equal(t, []string{target.String()}, got.MessageUUIDs)
	assert.Equal(t, "Session s1 Agent a1", got.SourceDescription)
	require.NotNil(t, got.OldestSurvivorAt)
	assert.True(t, oldest.Equal(*got.OldestSurvivorAt))

	_, err = svc.deleteFromKnowledgeGraph(ctx, "s1", "a1", []uuid.UUID{target}, nil)
	require.NoError(t, err)
	assert.Nil(t, got.OldestSurvivorAt)
}

func TestDeleteFromKnowledgeGraph_PropagatesWorkerError(t *testing.T) {
	svc := newWorkerBackedService(t, "/knowledge/delete-messages", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	_, err := svc.deleteFromKnowledgeGraph(context.Background(), "s1", "a1", []uuid.UUID{uuid.New()}, nil)
	require.ErrorContains(t, err, "status 500")
}

func TestRebuildEpisodes_ReindexesOnlySurvivors(t *testing.T) {
	type episode struct {
		Content      string   `json:"content"`
		AgentID      string   `json:"agent_id"`
		MessageUUIDs []string `json:"message_uuids"`
	}
	var added []episode
	svc := newWorkerBackedService(t, "/knowledge/add-episode", func(w http.ResponseWriter, r *http.Request) {
		var ep episode
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&ep))
		added = append(added, ep)
		_, _ = w.Write([]byte(`{}`))
	})
	deleted := memory.Message{UUID: uuid.New(), Role: "user", Content: "secret"}
	kept := memory.Message{UUID: uuid.New(), Role: "user", Content: "keep"}
	survivors := excludeMessages([]memory.Message{deleted, kept}, []uuid.UUID{deleted.UUID})

	svc.rebuildEpisodes(context.Background(), "s1", "a1", [][]string{
		{deleted.UUID.String(), kept.UUID.String()},
		{deleted.UUID.String()},
		{},
	}, survivors)

	assert.Equal(t, []episode{{Content: "user: keep", AgentID: "a1", MessageUUIDs: []string{kept.UUID.String()}}}, added)
}

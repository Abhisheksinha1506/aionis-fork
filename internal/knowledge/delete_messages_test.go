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
	"github.com/aionis-ai/aionis/internal/zerrors"
)

const (
	deleteTestProject = "11111111-1111-1111-1111-111111111111"
	testWorkerSecret  = "test-worker-secret"
)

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
		knowledgeClient: NewHTTPKnowledgeClient(srv.URL, testWorkerSecret, 5*time.Second, zap.NewNop()),
		logger:          zap.NewNop(),
	}
}

func TestDeleteFromKnowledgeGraph_ScopesRequest(t *testing.T) {
	var got KnowledgeDeleteRequest
	svc := newWorkerBackedService(t, "/knowledge/delete-messages", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer "+testWorkerSecret, r.Header.Get("Authorization"))
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		_, _ = w.Write([]byte(`{"episodes":[["m1","m2"]],"indexed_message_uuids":["m9"]}`))
	})
	ctx := tenant.WithProjectID(context.Background(), deleteTestProject)
	target := uuid.New()

	removed, err := svc.deleteFromKnowledgeGraph(ctx, "s1", "a1", []uuid.UUID{target})
	require.NoError(t, err)
	assert.Equal(t, &KnowledgeDeleteResult{Episodes: [][]string{{"m1", "m2"}}, IndexedMessageUUIDs: []string{"m9"}}, removed)
	assert.Equal(t, deleteTestProject+":s1", got.GroupID)
	assert.Equal(t, "a1", got.AgentID)
	assert.Equal(t, []string{target.String()}, got.MessageUUIDs)
	assert.Equal(t, "Session s1 Agent a1", got.SourceDescription)
}

func TestDeleteFromKnowledgeGraph_PropagatesWorkerError(t *testing.T) {
	svc := newWorkerBackedService(t, "/knowledge/delete-messages", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	_, err := svc.deleteFromKnowledgeGraph(context.Background(), "s1", "a1", []uuid.UUID{uuid.New()})
	require.ErrorContains(t, err, "status 500")
}

func TestReindexMessages_RestoresOnlyMissingSurvivors(t *testing.T) {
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
	message := func(content string) memory.Message {
		return memory.Message{UUID: uuid.New(), Role: "user", Content: content}
	}
	deleted, first, second := message("secret"), message("first"), message("second")
	indexed, untracked := message("indexed"), message("untracked")
	id := func(m memory.Message) string { return m.UUID.String() }
	survivors := excludeMessages([]memory.Message{deleted, first, second, indexed, untracked}, []uuid.UUID{deleted.UUID})

	svc.reindexMessages(context.Background(), "s1", "a1", &KnowledgeDeleteResult{
		Episodes:            [][]string{{id(deleted), id(first), id(second)}, {id(first)}, {id(deleted)}, {}},
		IndexedMessageUUIDs: []string{id(indexed)},
	}, survivors)

	assert.Equal(t, []episode{
		{Content: "user: first\nuser: second", AgentID: "a1", MessageUUIDs: []string{id(first), id(second)}},
		{Content: "user: untracked", AgentID: "a1", MessageUUIDs: []string{id(untracked)}},
	}, added)
}

func TestWrites_StopWhenSessionLockIsUnavailable(t *testing.T) {
	lockDB, err := initializeDatabase("postgres://aionis@127.0.0.1:1/aionis?sslmode=disable", 1)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lockDB.Close() })
	// No store or worker client is set, so touching either would panic.
	svc := &KnowledgeMemoryService{lockDB: lockDB, logger: zap.NewNop()}

	err = svc.DeleteMessages(context.Background(), "s1", "a1", []uuid.UUID{uuid.New()})
	require.ErrorIs(t, err, zerrors.ErrLockAcquisitionFailed)
	err = svc.PutMemory(context.Background(), "s1", "a1", &memory.Memory{}, false)
	require.ErrorIs(t, err, zerrors.ErrLockAcquisitionFailed)
}

package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/memory"
	"github.com/aionis-ai/aionis/internal/numa"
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
	err = svc.PutMemory(context.Background(), "s1", "a1", &memory.Memory{Messages: []memory.Message{{}}}, false)
	require.ErrorIs(t, err, zerrors.ErrLockAcquisitionFailed)
	err = svc.ReplaceMemory(context.Background(), "s1", "a1", &memory.Memory{Messages: []memory.Message{{}}})
	require.ErrorIs(t, err, zerrors.ErrLockAcquisitionFailed)
	err = svc.DeleteSessionData(context.Background(), "s1", func(context.Context) error {
		t.Error("finish must not run without the lock")
		return nil
	})
	require.ErrorIs(t, err, zerrors.ErrLockAcquisitionFailed)
	assert.Empty(t, svc.locksByProject, "failed attempts must return their reservation")
}

// fakeEmbedder records the texts it embeds and returns embeddings, or err when set.
type fakeEmbedder struct {
	numa.EmbeddingService
	texts      []string
	embeddings [][]float32
	err        error
}

func (f *fakeEmbedder) Embed(ctx context.Context, texts []string) (*numa.EmbeddingBatch, error) {
	f.texts = append(f.texts, texts...)
	if f.err != nil {
		return nil, f.err
	}
	return &numa.EmbeddingBatch{Vectors: f.embeddings, Model: "fake"}, nil
}

func TestEmbedMessages_BatchesOnlyMissingEmbeddings(t *testing.T) {
	embedder := &fakeEmbedder{embeddings: [][]float32{{1}, {2}}}
	svc := &KnowledgeMemoryService{embeddingService: embedder}
	messages := []memory.Message{{Content: "a"}, {Content: "given", Embedding: []float32{9}}, {}, {Content: "b"}}

	require.NoError(t, svc.embedMessages(context.Background(), messages))
	assert.Equal(t, []string{"a", "b"}, embedder.texts)
	assert.Equal(t, []float32{1}, messages[0].Embedding)
	assert.Equal(t, []float32{9}, messages[1].Embedding)
	assert.Empty(t, messages[2].Embedding)
	assert.Equal(t, []float32{2}, messages[3].Embedding)
}

func TestPutMemory_FailsBeforeLockingWhenEmbeddingFails(t *testing.T) {
	for name, embedder := range map[string]*fakeEmbedder{
		"error":       {err: errors.New("provider down")},
		"wrong count": {embeddings: [][]float32{{1}, {2}}},
	} {
		t.Run(name, func(t *testing.T) {
			// No lock pool is set, so trying to lock would panic.
			svc := &KnowledgeMemoryService{embeddingService: embedder}
			require.Error(t, svc.PutMemory(context.Background(), "s1", "a1", &memory.Memory{Messages: []memory.Message{{Content: "x"}}}, false))
		})
	}
}

func TestPutMemory_RejectsInvalidMessageCountBeforeEmbedding(t *testing.T) {
	for _, count := range []int{0, memory.MaxMessagesPerMemory + 1} {
		messages := make([]memory.Message, count)
		for i := range messages {
			messages[i].Content = "x"
		}
		embedder := &fakeEmbedder{}
		svc := &KnowledgeMemoryService{embeddingService: embedder}
		require.ErrorContains(t, svc.PutMemory(context.Background(), "s1", "a1", &memory.Memory{Messages: messages}, false), "messages")
		assert.Empty(t, embedder.texts)
	}
}

func TestReserveProjectLock_CapsEachProjectSeparately(t *testing.T) {
	require.Less(t, maxLocksPerProject, maxLockConnections)
	svc := &KnowledgeMemoryService{}
	for i := 0; i < maxLocksPerProject; i++ {
		require.True(t, svc.reserveProjectLock("p1"))
	}
	assert.False(t, svc.reserveProjectLock("p1"))
	assert.True(t, svc.reserveProjectLock("p2"))

	svc.releaseProjectLock("p1")
	assert.True(t, svc.reserveProjectLock("p1"))

	for i := 0; i < maxLocksPerProject; i++ {
		svc.releaseProjectLock("p1")
	}
	svc.releaseProjectLock("p2")
	assert.Empty(t, svc.locksByProject)
}

func TestReindexMessages_StopsWhenOutOfTime(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// No worker client is set, so indexing anything would panic.
	svc := &KnowledgeMemoryService{logger: zap.NewNop()}
	svc.reindexMessages(ctx, "s1", "a1", &KnowledgeDeleteResult{}, []memory.Message{{UUID: uuid.New(), Content: "x"}})
}

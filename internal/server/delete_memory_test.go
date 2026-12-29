package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/memory"
	"github.com/aionis-ai/aionis/internal/zerrors"
)

// storeLikeMemoryService mirrors the Postgres store's limit handling: a negative limit is an error, 0 means all.
type storeLikeMemoryService struct {
	mockMemoryService
	messages []memory.Message
	readErr  error
	calls    []string
}

func (m *storeLikeMemoryService) GetMessages(ctx context.Context, sessionID, agentID string, lastN int, before uuid.UUID) ([]memory.Message, error) {
	if m.readErr != nil {
		return nil, m.readErr
	}
	if lastN < 0 {
		return nil, errors.New("lastNMessages cannot be negative")
	}
	if lastN > 0 && lastN < len(m.messages) {
		return m.messages[len(m.messages)-lastN:], nil
	}
	return m.messages, nil
}

func (m *storeLikeMemoryService) GetMemory(ctx context.Context, sessionID, agentID string, lastN int, opts ...memory.FilterOption) (*memory.Memory, error) {
	if lastN == 0 {
		lastN = 10
	}
	msgs, err := m.GetMessages(ctx, sessionID, agentID, lastN, uuid.Nil)
	if err != nil {
		return nil, err
	}
	return &memory.Memory{Messages: msgs}, nil
}

func (m *storeLikeMemoryService) GetMessagesByUUID(ctx context.Context, sessionID, agentID string, ids []uuid.UUID) ([]memory.Message, error) {
	if m.readErr != nil {
		return nil, m.readErr
	}
	var found []memory.Message
	for _, msg := range m.messages {
		for _, id := range ids {
			if msg.UUID == id {
				found = append(found, msg)
				break
			}
		}
	}
	return found, nil
}

func (m *storeLikeMemoryService) PutMemory(ctx context.Context, sessionID, agentID string, mem *memory.Memory, skip bool) error {
	m.calls = append(m.calls, "put")
	return m.mockMemoryService.PutMemory(ctx, sessionID, agentID, mem, skip)
}

func (m *storeLikeMemoryService) DeleteMessages(ctx context.Context, sessionID, agentID string, ids []uuid.UUID) error {
	m.calls = append(m.calls, "delete")
	return m.mockMemoryService.DeleteMessages(ctx, sessionID, agentID, ids)
}

const deleteTestQuery = "?agent_id=agent-1&user_id=user-1"

func newDeleteTestService(count int) (*storeLikeMemoryService, []uuid.UUID) {
	svc := &storeLikeMemoryService{}
	ids := make([]uuid.UUID, count)
	for i := range ids {
		ids[i] = uuid.New()
		svc.messages = append(svc.messages, memory.Message{UUID: ids[i], Role: "user", Content: "fact"})
	}
	return svc, ids
}

func serveSessionRequest(svc memory.MemoryService, method, path, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	as := &AppState{MemoryService: svc, Logger: zap.NewNop()}
	router := gin.New()
	router.DELETE("/sessions/v1/:sessionId/memories/", deleteMemory(as))
	router.POST("/sessions/v1/:sessionId/memories/", createMemory(as))
	router.POST("/sessions/v1/:sessionId/knowledge/", createKnowledge(as))
	router.PUT("/sessions/v1/:sessionId/knowledge/", updateKnowledge(as))
	router.DELETE("/sessions/v1/:sessionId/knowledge/", deleteKnowledge(as))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(method, "/sessions/v1/s1/"+path+"/"+deleteTestQuery, strings.NewReader(body)))
	return w
}

func requireDeletedCount(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp struct {
		DeletedCount *int `json:"deleted_count"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.DeletedCount)
	assert.Equal(t, want, *resp.DeletedCount)
}

func TestDelete_WithoutBodyRemovesEveryMessage(t *testing.T) {
	for _, path := range []string{"memories", "knowledge"} {
		t.Run(path, func(t *testing.T) {
			svc, ids := newDeleteTestService(12) // above the default page of 10
			requireDeletedCount(t, serveSessionRequest(svc, http.MethodDelete, path, ""), 12)
			assert.Equal(t, ids, svc.deletedUUIDs)
		})
	}
}

func TestDeleteMemory_SelectedUUIDsOnly(t *testing.T) {
	svc, ids := newDeleteTestService(3)
	body := `{"message_uuids":["` + ids[1].String() + `","` + uuid.NewString() + `"]}`
	requireDeletedCount(t, serveSessionRequest(svc, http.MethodDelete, "memories", body), 1)
	assert.Equal(t, []uuid.UUID{ids[1]}, svc.deletedUUIDs)
}

func TestDeleteMemory_UnknownUUIDDeletesNothing(t *testing.T) {
	svc, _ := newDeleteTestService(2)
	body := `{"message_uuids":["` + uuid.NewString() + `"]}`
	requireDeletedCount(t, serveSessionRequest(svc, http.MethodDelete, "memories", body), 0)
	assert.Empty(t, svc.calls)
}

func TestDeleteMemory_InvalidBodyDeletesNothing(t *testing.T) {
	for _, body := range []string{`{`, `null`, `{}`, `{"message_uuids":null}`, `{"message_uuids":[]}`, `{"message_uuids":["nope"]}`} {
		t.Run(body, func(t *testing.T) {
			svc, _ := newDeleteTestService(2)
			w := serveSessionRequest(svc, http.MethodDelete, "memories", body)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Empty(t, svc.calls)
		})
	}
}

func TestDelete_ReadFailureIsReported(t *testing.T) {
	for _, path := range []string{"memories", "knowledge"} {
		t.Run(path, func(t *testing.T) {
			svc, _ := newDeleteTestService(1)
			svc.readErr = errors.New("db down")
			assert.Equal(t, http.StatusInternalServerError, serveSessionRequest(svc, http.MethodDelete, path, "").Code)
			assert.Empty(t, svc.calls)
		})
	}
}

func TestUpdateKnowledge_ReportsFailure(t *testing.T) {
	svc, _ := newDeleteTestService(2)
	svc.putMemErr = errors.New("provider said: secret detail")
	w := serveSessionRequest(svc, http.MethodPut, "knowledge", `{"messages":[{"role":"user","content":"new"}]}`)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.JSONEq(t, `{"error":"failed to update knowledge"}`, w.Body.String())
	assert.Empty(t, svc.calls, "the handler must leave the replacement to one ReplaceMemory call")
}

func TestCreateKnowledge_HidesInternalErrors(t *testing.T) {
	svc, _ := newDeleteTestService(0)
	svc.putMemErr = errors.New("provider said: secret detail")
	w := serveSessionRequest(svc, http.MethodPost, "knowledge", `{"messages":[{"role":"user","content":"new"}]}`)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.JSONEq(t, `{"error":"failed to create knowledge"}`, w.Body.String())
}

func TestDeleteSession_KeepsSessionWhenContentDeletionFails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name    string
		dataErr error
		status  int
		deleted []string
	}{
		{"content deleted", nil, http.StatusOK, []string{"s1"}},
		{"graph down", errors.New("neo4j down"), http.StatusInternalServerError, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := &mockSessionManager{}
			as := &AppState{
				MemoryService:  &mockMemoryService{deleteSessionErr: tc.dataErr},
				SessionService: manager,
				Logger:         zap.NewNop(),
			}
			router := gin.New()
			router.DELETE("/sessions/:sessionId", deleteSession(as))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/sessions/s1", nil))
			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, tc.deleted, manager.deleted)
		})
	}
}

func TestDeleteUser_DeletesSessionsFirst(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name     string
		dataErr  error
		status   int
		sessions []string
		users    []string
	}{
		{"content deleted", nil, http.StatusOK, []string{"s1", "s2"}, []string{"u1"}},
		{"graph down", errors.New("neo4j down"), http.StatusInternalServerError, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := &mockSessionManager{userIDs: []string{"s1", "s2"}}
			userService := &mockUserService{}
			as := &AppState{
				MemoryService:  &mockMemoryService{deleteSessionErr: tc.dataErr},
				SessionService: manager,
				UserService:    userService,
				Logger:         zap.NewNop(),
			}
			router := gin.New()
			router.DELETE("/users/:userId", deleteUser(as))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/users/u1", nil))
			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, tc.sessions, manager.deleted)
			assert.Equal(t, tc.users, userService.deleted)
		})
	}
}

func TestDeleteSessionType_ReportsReason(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		err    error
		status int
	}{
		{nil, http.StatusOK},
		{zerrors.NewConflictError("session type t1 has active sessions"), http.StatusConflict},
		{zerrors.NewNotFoundError("session type t1"), http.StatusNotFound},
		{errors.New("db down"), http.StatusInternalServerError},
	} {
		as := &AppState{SessionTypeService: &mockSessionTypeManager{deleteErr: tc.err}, Logger: zap.NewNop()}
		router := gin.New()
		router.DELETE("/session-types/:sessionTypeId", deleteSessionType(as))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/session-types/t1", nil))
		assert.Equal(t, tc.status, w.Code)
		assert.NotContains(t, w.Body.String(), "db down")
	}
}

func TestSessionRoutes_RejectOversizedInput(t *testing.T) {
	message := func(size int) string {
		return `{"messages":[{"role":"user","content":"` + strings.Repeat("a", size) + `"}]}`
	}
	tooMany := `{"messages":[` + strings.Repeat(`{"role":"user","content":"a"},`, memory.MaxMessagesPerMemory) + `{"role":"user","content":"a"}]}`
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "memories"}, {http.MethodPost, "knowledge"}, {http.MethodPut, "knowledge"},
	} {
		svc, _ := newDeleteTestService(0)
		for _, body := range []string{message(memory.MaxMessageLength + 1), tooMany, `{"messages":[]}`} {
			assert.Equal(t, http.StatusBadRequest, serveSessionRequest(svc, tc.method, tc.path, body).Code, "%s %s", tc.method, tc.path)
		}
		assert.Nil(t, svc.lastPutMem)
		assert.Nil(t, svc.lastReplaceMem)
		assert.Less(t, serveSessionRequest(svc, tc.method, tc.path, message(memory.MaxMessageLength)).Code, 300, "%s %s", tc.method, tc.path)
	}
}

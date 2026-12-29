package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/config"
	"github.com/aionis-ai/aionis/internal/console"
	"github.com/aionis-ai/aionis/internal/memory"
	"github.com/aionis-ai/aionis/internal/orchestrator"
	"github.com/aionis-ai/aionis/internal/orchestrator/agentgroups"
	"github.com/aionis-ai/aionis/internal/orchestrator/agents"
	"github.com/aionis-ai/aionis/internal/orchestrator/logging"
	"github.com/aionis-ai/aionis/internal/orchestrator/sessions"
	"github.com/aionis-ai/aionis/internal/orchestrator/sessiontypes"
	"github.com/aionis-ai/aionis/internal/orchestrator/users"
)

type mockMemoryService struct {
	mu               sync.Mutex
	lastSearch       *memory.MemorySearchQuery
	searchRes        *memory.MemorySearchResult
	searchError      error
	getMemRes        *memory.Memory
	getMemErr        error
	lastReplaceMem   *memory.Memory
	deleteSessionErr error
	deletedUUIDs     []uuid.UUID
	lastPutMem       *memory.Memory
	putMemErr        error
}

func (m *mockMemoryService) Initialize(ctx context.Context) error         { return nil }
func (m *mockMemoryService) StartupHealthCheck(ctx context.Context) error { return nil }
func (m *mockMemoryService) Close(ctx context.Context) error              { return nil }
func (m *mockMemoryService) HealthCheck(ctx context.Context) error        { return nil }
func (m *mockMemoryService) GetMemory(ctx context.Context, sessionID, agentID string, lastNMessages int, opts ...memory.FilterOption) (*memory.Memory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getMemErr != nil {
		return nil, m.getMemErr
	}
	if m.getMemRes != nil {
		return m.getMemRes, nil
	}
	return &memory.Memory{}, nil
}
func (m *mockMemoryService) PutMemory(ctx context.Context, sessionID, agentID string, mem *memory.Memory, skipProcessing bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastPutMem = mem
	return m.putMemErr
}
func (m *mockMemoryService) ReplaceMemory(ctx context.Context, sessionID, agentID string, mem *memory.Memory) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastReplaceMem = mem
	return m.putMemErr
}
func (m *mockMemoryService) DeleteSessionData(ctx context.Context, sessionID string, finish func(ctx context.Context) error) error {
	if m.deleteSessionErr != nil {
		return m.deleteSessionErr
	}
	return finish(ctx)
}
func (m *mockMemoryService) StartSession(ctx context.Context, sessionID string, create func(ctx context.Context) error) error {
	return create(ctx)
}
func (m *mockMemoryService) SearchMemory(ctx context.Context, query *memory.MemorySearchQuery) (*memory.MemorySearchResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastSearch = query
	if m.searchError != nil {
		return nil, m.searchError
	}
	if m.searchRes != nil {
		return m.searchRes, nil
	}
	return &memory.MemorySearchResult{TotalCount: 0}, nil
}
func (m *mockMemoryService) GetMessages(ctx context.Context, sessionID, agentID string, lastNMessages int, beforeUUID uuid.UUID) ([]memory.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getMemRes != nil {
		return m.getMemRes.Messages, m.getMemErr
	}
	return nil, m.getMemErr
}
func (m *mockMemoryService) GetMessageList(ctx context.Context, sessionID, agentID string, pageNumber, pageSize int) (*memory.MessageListResponse, error) {
	return &memory.MessageListResponse{}, nil
}
func (m *mockMemoryService) GetMessagesByUUID(ctx context.Context, sessionID, agentID string, uuids []uuid.UUID) ([]memory.Message, error) {
	return nil, nil
}
func (m *mockMemoryService) PutMessages(ctx context.Context, sessionID, agentID string, messages []memory.Message) ([]memory.Message, error) {
	return nil, nil
}
func (m *mockMemoryService) UpdateMessages(ctx context.Context, sessionID, agentID string, messages []memory.Message, includeContent bool) error {
	return nil
}
func (m *mockMemoryService) DeleteMessages(ctx context.Context, sessionID, agentID string, messageUUIDs []uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deletedUUIDs = append(m.deletedUUIDs, messageUUIDs...)
	return nil
}
func (m *mockMemoryService) GetFacts(ctx context.Context, agentID string, limit int, opts ...memory.FilterOption) ([]memory.Fact, error) {
	return nil, nil
}
func (m *mockMemoryService) PutFact(ctx context.Context, fact *memory.Fact) error { return nil }
func (m *mockMemoryService) UpdateFact(ctx context.Context, fact *memory.Fact) error {
	return nil
}
func (m *mockMemoryService) DeleteFact(ctx context.Context, factUUID uuid.UUID) error { return nil }
func (m *mockMemoryService) PurgeDeleted(ctx context.Context, agentID string) error   { return nil }

type mockInteractionStore struct {
	mu   sync.Mutex
	logs []*logging.AgentInteractionLog
	ch   chan *logging.AgentInteractionLog
}

func newMockInteractionStore() *mockInteractionStore {
	return &mockInteractionStore{
		ch: make(chan *logging.AgentInteractionLog, 32),
	}
}

func (s *mockInteractionStore) CreateInteractionLog(ctx context.Context, log *logging.AgentInteractionLog) error {
	s.mu.Lock()
	s.logs = append(s.logs, log)
	s.mu.Unlock()
	s.ch <- log
	return nil
}

func (s *mockInteractionStore) GetInteractionsByAgent(ctx context.Context, agentID string, limit int) ([]*logging.AgentInteractionLog, error) {
	return nil, nil
}
func (s *mockInteractionStore) GetInteractionsByUser(ctx context.Context, userID string, limit int) ([]*logging.AgentInteractionLog, error) {
	return nil, nil
}
func (s *mockInteractionStore) GetInteractionsBySpace(ctx context.Context, spaceID string, limit int) ([]*logging.AgentInteractionLog, error) {
	return nil, nil
}
func (s *mockInteractionStore) GetInteractionsBySession(ctx context.Context, sessionID string, limit int) ([]*logging.AgentInteractionLog, error) {
	return nil, nil
}
func (s *mockInteractionStore) GetInteractionsByTimeRange(ctx context.Context, startTime, endTime string, limit int) ([]*logging.AgentInteractionLog, error) {
	return nil, nil
}
func (s *mockInteractionStore) DeleteOldInteractionLogs(ctx context.Context, olderThan string) error {
	return nil
}

func TestSearchMemory_QueryBindingAndScoping(t *testing.T) {
	gin.SetMode(gin.TestMode)

	memSvc := &mockMemoryService{
		searchRes: &memory.MemorySearchResult{TotalCount: 1},
	}
	as := &AppState{
		MemoryService: memSvc,
		Logger:        zap.NewNop(),
	}

	router := gin.New()
	router.GET("/sessions/v1/:sessionId/memories/search", searchMemory(as))

	t.Run("binds query param and enforces session and agent scoping", func(t *testing.T) {
		body := strings.NewReader(`{"text":"evil","agent_id":"other-agent","metadata":{"session_id":"other-session"}}`)
		req := httptest.NewRequest(http.MethodGet, "/sessions/v1/sess-123/memories/search?query=contract+terms&agent_id=agent-1&user_id=user-1&limit=5&min_score=0.6", body)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.NotNil(t, memSvc.lastSearch)
		assert.Equal(t, "contract terms", memSvc.lastSearch.Text)
		assert.Equal(t, "agent-1", memSvc.lastSearch.AgentID)
		assert.Equal(t, 5, memSvc.lastSearch.Limit)
		assert.Equal(t, 0.6, memSvc.lastSearch.MinScore)
		assert.Equal(t, "sess-123", memSvc.lastSearch.Metadata["session_id"])
	})

	t.Run("supports q alias and defaults limit to 10", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/sessions/v1/sess-456/memories/search?q=payment&agent_id=agent-2&user_id=user-2", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "payment", memSvc.lastSearch.Text)
		assert.Equal(t, "agent-2", memSvc.lastSearch.AgentID)
		assert.Equal(t, 10, memSvc.lastSearch.Limit)
		assert.Equal(t, "sess-456", memSvc.lastSearch.Metadata["session_id"])
	})

	t.Run("rejects a query that is too long", func(t *testing.T) {
		memSvc.lastSearch = nil
		url := "/sessions/v1/s/memories/search?agent_id=a&user_id=u&q=" + strings.Repeat("a", memory.MaxSearchQueryLength+1)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Nil(t, memSvc.lastSearch)
	})

	t.Run("returns 400 when query/q or required params are missing", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/sessions/v1/sess-456/memories/search?agent_id=agent-2&user_id=user-2", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)

		req2 := httptest.NewRequest(http.MethodGet, "/sessions/v1/sess-456/memories/search?query=hello", nil)
		w2 := httptest.NewRecorder()
		router.ServeHTTP(w2, req2)
		assert.Equal(t, http.StatusBadRequest, w2.Code)
	})
}

func TestInteractionLoggingMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	store := newMockInteractionStore()
	config.LoadDefault()
	orch, err := orchestrator.NewOrchestrator(config.Get(), store)
	require.NoError(t, err)

	as := &AppState{
		Orchestrator: orch,
		Logger:       zap.NewNop(),
	}

	router := gin.New()
	router.Use(InteractionLoggingMiddleware(as))

	okHandler := func(c *gin.Context) { c.Status(http.StatusOK) }
	sessions := router.Group("/sessions/v1")
	{
		memories := sessions.Group("/:sessionId/memories")
		memories.GET("/", okHandler)
		memories.POST("/", okHandler)
		memories.GET("/search", okHandler)
		memories.DELETE("/", okHandler)

		knowledge := sessions.Group("/:sessionId/knowledge")
		knowledge.GET("/", okHandler)
		knowledge.GET("/search", okHandler)
		knowledge.POST("/", okHandler)
		knowledge.PUT("/", okHandler)
		knowledge.DELETE("/", okHandler)
	}

	cases := []struct {
		name      string
		method    string
		url       string
		wantOp    string
		wantSess  string
		wantAgent string
		wantUser  string
	}{
		{"get_memory", http.MethodGet, "/sessions/v1/sess-m1/memories/?agent_id=a1&user_id=u1", "get_memory", "sess-m1", "a1", "u1"},
		{"create_memory", http.MethodPost, "/sessions/v1/sess-m2/memories/?agent_id=a1&user_id=u1", "create_memory", "sess-m2", "a1", "u1"},
		{"search_memory", http.MethodGet, "/sessions/v1/sess-m3/memories/search?agent_id=a1&user_id=u1&query=hi", "search_memory", "sess-m3", "a1", "u1"},
		{"delete_memory", http.MethodDelete, "/sessions/v1/sess-m4/memories/?agent_id=a1&user_id=u1", "delete_memory", "sess-m4", "a1", "u1"},
		{"get_knowledge", http.MethodGet, "/sessions/v1/sess-k1/knowledge/?agent_id=a2&user_id=u2", "get_knowledge", "sess-k1", "a2", "u2"},
		{"search_knowledge_query", http.MethodGet, "/sessions/v1/sess-k2/knowledge/?agent_id=a2&user_id=u2&query=foo", "search_knowledge", "sess-k2", "a2", "u2"},
		{"search_knowledge_path", http.MethodGet, "/sessions/v1/sess-k3/knowledge/search?agent_id=a2&user_id=u2", "search_knowledge", "sess-k3", "a2", "u2"},
		{"create_knowledge", http.MethodPost, "/sessions/v1/sess-k4/knowledge/?agent_id=a2&user_id=u2", "create_knowledge", "sess-k4", "a2", "u2"},
		{"update_knowledge", http.MethodPut, "/sessions/v1/sess-k5/knowledge/?agent_id=a2&user_id=u2", "update_knowledge", "sess-k5", "a2", "u2"},
		{"delete_knowledge", http.MethodDelete, "/sessions/v1/sess-k6/knowledge/?agent_id=a2&user_id=u2", "delete_knowledge", "sess-k6", "a2", "u2"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.url, nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code)

			select {
			case logged := <-store.ch:
				assert.Equal(t, tc.wantOp, logged.Operation)
				assert.Equal(t, tc.wantSess, logged.SessionID)
				assert.Equal(t, tc.wantAgent, logged.AgentID)
				assert.Equal(t, tc.wantUser, logged.UserID)
				assert.True(t, logged.Success)
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for interaction log for %s", tc.name)
			}
		})
	}
}

func TestIsValidDeveloperAuth_And_401Hint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("AIONIS_CLUSTER_API_KEY", "super-secret-prod-key-999")
	config.LoadDefault()
	config.ApplyEnvOverrides()

	assert.True(t, IsValidDeveloperAuth("Bearer super-secret-prod-key-999"))
	assert.True(t, IsValidDeveloperAuth("Api-Key super-secret-prod-key-999"))
	assert.False(t, IsValidDeveloperAuth("Bearer wrong-key"))
	assert.False(t, IsValidDeveloperAuth("Bearer super-secret-prod-key-99"))
	assert.False(t, IsValidDeveloperAuth("Basic super-secret-prod-key-999"))
	assert.False(t, IsValidDeveloperAuth(""))

	as := &AppState{Logger: zap.NewNop()}
	router := gin.New()
	router.Use(AccessControlMiddleware(as))
	router.GET("/cluster/v1/agents/", func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(http.MethodGet, "/cluster/v1/agents/", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusUnauthorized, w.Code)
	assert.NotContains(t, w.Body.String(), "dev_key_aionis_2025")

	var body map[string]string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.NotEmpty(t, body["hint"])
}

func TestValidateAuthConfig(t *testing.T) {
	cfg := &config.Config{}
	assert.Error(t, config.ValidateAuthConfig(cfg), "empty key without AllowDefaultAuth must fail")

	cfg.Common.Auth.ClusterAPIKey = config.DefaultClusterAPIKey
	assert.Error(t, config.ValidateAuthConfig(cfg), "default key without AllowDefaultAuth must fail")

	cfg.Common.Auth.AllowDefaultAuth = true
	assert.NoError(t, config.ValidateAuthConfig(cfg), "default key with AllowDefaultAuth=true should pass")

	cfg.Common.Auth.AllowDefaultAuth = false
	cfg.Common.Auth.ClusterAPIKey = "custom-strong-cluster-key"
	assert.ErrorContains(t, config.ValidateAuthConfig(cfg), "worker_secret", "missing worker secret must fail")

	cfg.Common.Numa.WorkerSecret = "custom-strong-worker-secret"
	assert.NoError(t, config.ValidateAuthConfig(cfg), "custom key and worker secret should pass")
}

func TestNewHTTPServerTimeoutsAndCORS(t *testing.T) {
	srv := NewHTTPServer("127.0.0.1:8080", http.NewServeMux())
	assert.Equal(t, 10*time.Second, srv.ReadHeaderTimeout)
	assert.Equal(t, 30*time.Second, srv.ReadTimeout)
	assert.Equal(t, 60*time.Second, srv.WriteTimeout)
	assert.Equal(t, 120*time.Second, srv.IdleTimeout)

	config.LoadDefault()
	as := &AppState{
		MemoryService: &mockMemoryService{},
		Logger:        zap.NewNop(),
		Config:        config.Get(),
	}
	router := SetupRouter(as)

	// Allowed localhost origin
	reqAllowed := httptest.NewRequest(http.MethodOptions, "/health", nil)
	reqAllowed.Header.Set("Origin", "http://localhost:3000")
	reqAllowed.Header.Set("Access-Control-Request-Method", "GET")
	wAllowed := httptest.NewRecorder()
	router.ServeHTTP(wAllowed, reqAllowed)
	assert.Equal(t, "http://localhost:3000", wAllowed.Header().Get("Access-Control-Allow-Origin"))

	// Disallowed external origin
	reqDenied := httptest.NewRequest(http.MethodOptions, "/health", nil)
	reqDenied.Header.Set("Origin", "https://evil.example.com")
	reqDenied.Header.Set("Access-Control-Request-Method", "GET")
	wDenied := httptest.NewRecorder()
	router.ServeHTTP(wDenied, reqDenied)
	assert.Empty(t, wDenied.Header().Get("Access-Control-Allow-Origin"))
}

// --- Mocks for Console & ValidateAgentAccess tests ---

type mockAgentManager struct {
	agents map[string]*agents.Agent
}

func (m *mockAgentManager) RegisterAgent(ctx context.Context, req *agents.RegisterAgentRequest) (*agents.Agent, error) {
	return &agents.Agent{ID: req.AgentID, Name: req.Name}, nil
}
func (m *mockAgentManager) ListAgents(ctx context.Context, req *agents.ListAgentsRequest) ([]*agents.Agent, error) {
	var out []*agents.Agent
	for _, a := range m.agents {
		out = append(out, a)
	}
	return out, nil
}
func (m *mockAgentManager) GetAgent(ctx context.Context, agentID string) (*agents.Agent, error) {
	if a, ok := m.agents[agentID]; ok {
		return a, nil
	}
	return nil, assert.AnError
}
func (m *mockAgentManager) UpdateAgent(ctx context.Context, agentID string, variable string, newValue interface{}) (*agents.Agent, error) {
	return nil, nil
}
func (m *mockAgentManager) DeleteAgent(ctx context.Context, req *agents.DeleteAgentRequest) error {
	return nil
}

type mockSessionManager struct {
	deleted  []string
	userIDs  []string // session IDs returned for any user
	sessions map[string]*sessions.Session
}

func (m *mockSessionManager) CreateSession(ctx context.Context, req *sessions.CreateSessionRequest) (*sessions.Session, error) {
	return nil, nil
}
func (m *mockSessionManager) DeleteSession(ctx context.Context, req *sessions.DeleteSessionRequest) error {
	m.deleted = append(m.deleted, req.SessionID)
	return nil
}
func (m *mockSessionManager) GetSession(ctx context.Context, sessionID string) (*sessions.Session, error) {
	if s, ok := m.sessions[sessionID]; ok {
		return s, nil
	}
	return nil, assert.AnError
}

func (m *mockSessionManager) ListUserSessionIDs(ctx context.Context, userID string) ([]string, error) {
	return m.userIDs, nil
}

type mockSessionTypeManager struct {
	types     map[string]*sessiontypes.SessionType
	deleteErr error
}

func (m *mockSessionTypeManager) RegisterSessionType(ctx context.Context, req *sessiontypes.RegisterSessionTypeRequest) (*sessiontypes.SessionType, error) {
	return nil, nil
}
func (m *mockSessionTypeManager) ListSessionTypes(ctx context.Context, agentGroupID *string) ([]*sessiontypes.SessionType, error) {
	return nil, nil
}
func (m *mockSessionTypeManager) GetSessionType(ctx context.Context, sessionTypeID string) (*sessiontypes.SessionType, error) {
	if st, ok := m.types[sessionTypeID]; ok {
		return st, nil
	}
	return nil, assert.AnError
}
func (m *mockSessionTypeManager) UpdateSessionType(ctx context.Context, sessionTypeID string, variable string, newValue interface{}) (*sessiontypes.SessionType, error) {
	return nil, nil
}
func (m *mockSessionTypeManager) DeleteSessionType(ctx context.Context, sessionTypeID string) error {
	return m.deleteErr
}

type mockAgentGroupManager struct {
	members map[string]map[string]bool
}

func (m *mockAgentGroupManager) RegisterAgentGroup(ctx context.Context, req *agentgroups.RegisterAgentGroupRequest) (*agentgroups.AgentGroup, error) {
	return nil, nil
}
func (m *mockAgentGroupManager) ListAgentGroups(ctx context.Context, req *agentgroups.ListAgentGroupRequest) ([]*agentgroups.AgentGroup, error) {
	return nil, nil
}
func (m *mockAgentGroupManager) GetAgentGroup(ctx context.Context, groupID string) (*agentgroups.AgentGroup, error) {
	return nil, nil
}
func (m *mockAgentGroupManager) UpdateAgentGroup(ctx context.Context, groupID string, variable string, newValue interface{}) (*agentgroups.AgentGroup, error) {
	return nil, nil
}
func (m *mockAgentGroupManager) UpdateAgentGroupAdvanced(ctx context.Context, req *agentgroups.UpdateAgentGroupRequest) (*agentgroups.AgentGroup, error) {
	return nil, nil
}
func (m *mockAgentGroupManager) DeleteAgentGroup(ctx context.Context, req *agentgroups.DeleteAgentGroupRequest) error {
	return nil
}
func (m *mockAgentGroupManager) IsAgentInGroup(ctx context.Context, agentID, groupID string) (bool, error) {
	if grp, ok := m.members[groupID]; ok {
		return grp[agentID], nil
	}
	return false, nil
}

type mockUserService struct{ deleted []string }

func (m *mockUserService) CreateUser(ctx context.Context, req *users.CreateUserRequest) (*users.User, error) {
	return nil, nil
}
func (m *mockUserService) DeleteUser(ctx context.Context, userID string) error {
	m.deleted = append(m.deleted, userID)
	return nil
}

func TestConsoleAPIAuthAndNoKeyLeak(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("AIONIS_CLUSTER_API_KEY", "console-secret-key-123")
	config.LoadDefault()
	config.ApplyEnvOverrides()

	agentMgr := &mockAgentManager{agents: map[string]*agents.Agent{}}
	sessionMgr := &mockSessionManager{sessions: map[string]*sessions.Session{}}
	as := &AppState{
		MemoryService:  &mockMemoryService{},
		AgentService:   agentMgr,
		SessionService: sessionMgr,
		Logger:         zap.NewNop(),
		Config:         config.Get(),
	}

	router := SetupRouter(as)
	cs := console.NewConsoleService(agentMgr, sessionMgr, &mockUserService{}, zap.NewNop(), config.Get())
	cs.SetupRoutes(router)

	// Unauthenticated requests must be rejected with 401
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/console/api/config"},
		{http.MethodGet, "/console/api/agents"},
		{http.MethodPost, "/console/api/agents"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code, "expected 401 for %s %s", tc.method, tc.path)
	}

	// Authenticated GET /console/api/config must succeed and omit cluster_api_key
	req := httptest.NewRequest(http.MethodGet, "/console/api/config", nil)
	req.Header.Set("Authorization", "Bearer console-secret-key-123")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "console-secret-key-123")
	assert.NotContains(t, w.Body.String(), "cluster_api_key")
}

func TestValidateAgentAccess_SessionAndOwnership(t *testing.T) {
	ctx := context.Background()
	as := &AppState{
		Logger: zap.NewNop(),
		AgentService: &mockAgentManager{
			agents: map[string]*agents.Agent{
				"agent-auth":   {ID: "agent-auth", Permission: "crud", Status: agents.AgentStatusActive},
				"agent-unauth": {ID: "agent-unauth", Permission: "crud", Status: agents.AgentStatusActive},
			},
		},
		SessionService: &mockSessionManager{
			sessions: map[string]*sessions.Session{
				"sess-1": {SessionID: "sess-1", UserID: "owner-1", SessionTypeID: "type-legal"},
				"sess-2": {SessionID: "sess-2", UserID: "owner-1", SessionTypeID: "missing-type"},
			},
		},
		SessionTypeService: &mockSessionTypeManager{
			types: map[string]*sessiontypes.SessionType{
				"type-legal": {TypeID: "type-legal", AgentGroups: []string{"legal-group"}},
			},
		},
		AgentGroupService: &mockAgentGroupManager{
			members: map[string]map[string]bool{
				"legal-group": {"agent-auth": true},
			},
		},
	}

	// Valid owner + authorized agent
	assert.NoError(t, as.ValidateAgentAccess(ctx, "agent-auth", "owner-1", "sess-1", http.MethodGet))

	// Mismatched userID
	err := as.ValidateAgentAccess(ctx, "agent-auth", "attacker", "sess-1", http.MethodGet)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not own session")

	// Unknown sessionID
	err = as.ValidateAgentAccess(ctx, "agent-auth", "owner-1", "nonexistent-sess", http.MethodGet)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")

	// Missing session type fails closed
	err = as.ValidateAgentAccess(ctx, "agent-auth", "owner-1", "sess-2", http.MethodGet)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "session type")

	// Agent not in allowed group for session type
	err = as.ValidateAgentAccess(ctx, "agent-unauth", "owner-1", "sess-1", http.MethodGet)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not authorized")
}

func TestUpdateKnowledge_ValidationAndPersistence(t *testing.T) {
	gin.SetMode(gin.TestMode)

	memSvc := &mockMemoryService{}
	as := &AppState{
		MemoryService: memSvc,
		Logger:        zap.NewNop(),
	}

	router := gin.New()
	router.PUT("/sessions/v1/:sessionId/knowledge/", updateKnowledge(as))

	t.Run("rejects empty messages without deleting existing data", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPut, "/sessions/v1/sess-k1/knowledge/?agent_id=agent-1&user_id=user-1", strings.NewReader(`{"messages":[]}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Nil(t, memSvc.lastReplaceMem)
	})

	t.Run("replaces the stored messages", func(t *testing.T) {
		body := `{"messages":[{"role":"user","content":"new updated fact"}]}`
		req := httptest.NewRequest(http.MethodPut, "/sessions/v1/sess-k1/knowledge/?agent_id=agent-1&user_id=user-1", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.NotNil(t, memSvc.lastReplaceMem)
		assert.Equal(t, "sess-k1", memSvc.lastReplaceMem.SessionID)
		assert.Equal(t, "agent-1", memSvc.lastReplaceMem.AgentID)
		assert.Equal(t, "user-1", memSvc.lastReplaceMem.Metadata["user_id"])
		require.Len(t, memSvc.lastReplaceMem.Messages, 1)
		assert.Equal(t, "new updated fact", memSvc.lastReplaceMem.Messages[0].Content)
	})
}

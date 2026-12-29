package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/config"
	"github.com/aionis-ai/aionis/internal/controlplane"
	"github.com/aionis-ai/aionis/internal/metering"
	"github.com/aionis-ai/aionis/internal/orchestrator/agentgroups"
	"github.com/aionis-ai/aionis/internal/orchestrator/agents"
	"github.com/aionis-ai/aionis/internal/orchestrator/sessions"
	"github.com/aionis-ai/aionis/internal/orchestrator/sessiontypes"
	"github.com/aionis-ai/aionis/internal/tenant"
)

type mockControlPlaneStore struct {
	mu       sync.Mutex
	keys     map[string]*controlplane.ResolvedKey // key_hash -> resolved
	raw      map[string]string                    // key_id -> key_hash
	settings map[string]*controlplane.ProjectSettings
}

func newMockControlPlaneStore() *mockControlPlaneStore {
	return &mockControlPlaneStore{
		keys:     make(map[string]*controlplane.ResolvedKey),
		raw:      make(map[string]string),
		settings: make(map[string]*controlplane.ProjectSettings),
	}
}

func (m *mockControlPlaneStore) CreateOrganizationWithDefaultProject(ctx context.Context, name, ownerEmail, planTier string) (*controlplane.SignupResult, error) {
	rawKey, prefix, hash, err := controlplane.GenerateAPIKey()
	if err != nil {
		return nil, err
	}
	orgID := uuid.New()
	projID := uuid.New()
	keyID := uuid.New()

	m.mu.Lock()
	m.keys[hash] = &controlplane.ResolvedKey{
		KeyID:     keyID.String(),
		OrgID:     orgID.String(),
		ProjectID: projID.String(),
		PlanTier:  planTier,
		Scopes:    []string{"session:rw", "cluster:admin"},
	}
	m.raw[keyID.String()] = hash
	m.mu.Unlock()

	return &controlplane.SignupResult{
		Organization: &controlplane.Organization{ID: orgID, Name: name, PlanTier: planTier},
		Project:      &controlplane.Project{ID: projID, OrgID: orgID, Name: "Default Project"},
		APIKey: &controlplane.APIKeyWithSecret{
			Key:    &controlplane.ProjectAPIKey{ID: keyID, ProjectID: projID, KeyPrefix: prefix, Name: "Default API Key"},
			RawKey: rawKey,
		},
	}, nil
}

func (m *mockControlPlaneStore) ResolveAPIKey(ctx context.Context, rawKey string) (*controlplane.ResolvedKey, error) {
	hash := controlplane.HashAPIKey(rawKey)
	m.mu.Lock()
	defer m.mu.Unlock()
	res, ok := m.keys[hash]
	if !ok {
		return nil, fmt.Errorf("invalid or revoked API key")
	}
	return res, nil
}

func (m *mockControlPlaneStore) CreateProjectAPIKey(ctx context.Context, projectID, name string, scopes []string, agentID string) (*controlplane.APIKeyWithSecret, error) {
	rawKey, prefix, hash, err := controlplane.GenerateAPIKey()
	if err != nil {
		return nil, err
	}
	projUUID, err := uuid.Parse(projectID)
	if err != nil {
		return nil, err
	}
	keyID := uuid.New()
	m.mu.Lock()
	m.keys[hash] = &controlplane.ResolvedKey{
		KeyID:     keyID.String(),
		OrgID:     uuid.NewString(),
		ProjectID: projectID,
		PlanTier:  "free",
		Scopes:    scopes,
		AgentID:   agentID,
	}
	m.raw[keyID.String()] = hash
	m.mu.Unlock()

	return &controlplane.APIKeyWithSecret{
		Key:    &controlplane.ProjectAPIKey{ID: keyID, ProjectID: projUUID, KeyPrefix: prefix, Name: name, Scopes: scopes, AgentID: agentID},
		RawKey: rawKey,
	}, nil
}

func (m *mockControlPlaneStore) RevokeProjectAPIKey(ctx context.Context, projectID, keyID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	hash, ok := m.raw[keyID]
	if !ok {
		return fmt.Errorf("not found")
	}
	res := m.keys[hash]
	if res == nil || res.ProjectID != projectID {
		return fmt.Errorf("not found")
	}
	delete(m.keys, hash)
	delete(m.raw, keyID)
	return nil
}

func (m *mockControlPlaneStore) SetProjectSettings(ctx context.Context, projectID, openAIKey, embeddingModel, encryptionSecret string) (*controlplane.ProjectSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := &controlplane.ProjectSettings{
		ProjectID:          projectID,
		HasOpenAIKey:       openAIKey != "",
		EmbeddingModel:     embeddingModel,
		DecryptedOpenAIKey: openAIKey,
	}
	m.settings[projectID] = s
	return s, nil
}

func (m *mockControlPlaneStore) GetProjectSettings(ctx context.Context, projectID, encryptionSecret string) (*controlplane.ProjectSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.settings[projectID]; ok {
		return s, nil
	}
	return &controlplane.ProjectSettings{ProjectID: projectID}, nil
}

type mockMeteringStore struct {
	mu    sync.Mutex
	usage map[string]*metering.UsageSummary
}

func (m *mockMeteringStore) GetProjectUsage(ctx context.Context, projectID string) (*metering.UsageSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.usage[projectID]; ok {
		return u, nil
	}
	return &metering.UsageSummary{ProjectID: projectID}, nil
}

func (m *mockMeteringStore) IncrementDailyUsage(ctx context.Context, projectID string, messagesDelta, episodesDelta, searchDelta int64) error {
	return nil
}

// Minimal stub managers so ValidateAgentAccess succeeds in middleware tests
type stubAgentMgr struct{ agents.AgentManager }

func (s *stubAgentMgr) GetAgent(ctx context.Context, agentID string) (*agents.Agent, error) {
	return &agents.Agent{ID: agentID, Permission: "crud", Status: agents.AgentStatusActive}, nil
}

type stubSessionMgr struct{ sessions.SessionManager }

func (s *stubSessionMgr) GetSession(ctx context.Context, sessionID string) (*sessions.Session, error) {
	return &sessions.Session{SessionID: sessionID, UserID: "user-1", SessionTypeID: "default"}, nil
}

type stubSessionTypeMgr struct {
	sessiontypes.SessionTypeManager
}

func (s *stubSessionTypeMgr) GetSessionType(ctx context.Context, id string) (*sessiontypes.SessionType, error) {
	return &sessiontypes.SessionType{TypeID: id, AgentGroups: nil}, nil
}

type stubAgentGroupMgr struct{ agentgroups.AgentGroupManager }

func TestControlPlaneAuthAndQuotaEnforcement(t *testing.T) {
	gin.SetMode(gin.TestMode)
	config.LoadDefault()

	cp := newMockControlPlaneStore()
	ms := &mockMeteringStore{usage: make(map[string]*metering.UsageSummary)}

	as := &AppState{
		Logger:             zap.NewNop(),
		Config:             config.Get(),
		ControlPlane:       cp,
		Metering:           ms,
		RateLimiter:        metering.NewRateLimiter(),
		AgentService:       &stubAgentMgr{},
		SessionService:     &stubSessionMgr{},
		SessionTypeService: &stubSessionTypeMgr{},
		AgentGroupService:  &stubAgentGroupMgr{},
	}

	router := gin.New()
	router.Use(AccessControlMiddleware(as))
	router.Use(QuotaEnforcementMiddleware(as))

	control := router.Group("/control/v1")
	{
		control.POST("/signup", signupHandler(as))
		control.GET("/usage", getUsageHandler(as))
		control.POST("/api-keys", createAPIKeyHandler(as))
		control.DELETE("/api-keys/:keyId", revokeAPIKeyHandler(as))
	}
	router.POST("/sessions/v1/:sessionId/memories/", func(c *gin.Context) {
		c.JSON(http.StatusCreated, gin.H{"project_id": tenant.ProjectIDFromContext(c.Request.Context())})
	})

	// 1. Signup creates a free org + project + aionis_live_... key
	signupBody, _ := json.Marshal(map[string]string{"name": "Acme Free", "owner_email": "dev@acme.io", "plan_tier": "free"})
	req := httptest.NewRequest(http.MethodPost, "/control/v1/signup", bytes.NewReader(signupBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusCreated, w.Code)

	var freeSignup struct {
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
		APIKey string `json:"api_key"`
		KeyID  string `json:"key_id"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &freeSignup))
	assert.Contains(t, freeSignup.APIKey, "aionis_live_")

	// 1b. Legacy aionis_live_... key prefix is also accepted for backward compatibility
	legacyRawKey := "aionis_live_0123456789abcdef0123456789abcdef"
	cp.mu.Lock()
	cp.keys[controlplane.HashAPIKey(legacyRawKey)] = &controlplane.ResolvedKey{
		KeyID:     uuid.NewString(),
		OrgID:     uuid.NewString(),
		ProjectID: freeSignup.Project.ID,
		PlanTier:  "free",
		Scopes:    []string{"session:rw"},
	}
	cp.mu.Unlock()
	req = httptest.NewRequest(http.MethodGet, "/control/v1/usage", nil)
	req.Header.Set("Authorization", "Bearer "+legacyRawKey)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)

	// 2. Spoofed X-Project-ID header with valid aionis_live_... key is rejected (403)
	req = httptest.NewRequest(http.MethodGet, "/control/v1/usage", nil)
	req.Header.Set("Authorization", "Bearer "+freeSignup.APIKey)
	req.Header.Set("X-Project-ID", "99999999-9999-9999-9999-999999999999")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)

	// 3. GET /control/v1/usage returns accurate plan and quota metrics
	ms.usage[freeSignup.Project.ID] = &metering.UsageSummary{
		ProjectID:       freeSignup.Project.ID,
		TotalMessages:   42,
		MonthlyEpisodes: 10,
	}
	req = httptest.NewRequest(http.MethodGet, "/control/v1/usage", nil)
	req.Header.Set("Authorization", "Bearer "+freeSignup.APIKey)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var usageResp map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &usageResp))
	assert.Equal(t, "free", usageResp["plan_tier"])
	assert.Equal(t, freeSignup.Project.ID, usageResp["project_id"])

	// 4. QuotaEnforcementMiddleware returns 402 when free project hits 10,000 messages
	ms.usage[freeSignup.Project.ID].TotalMessages = 10000
	req = httptest.NewRequest(http.MethodPost, "/sessions/v1/s1/memories/?agent_id=a1&user_id=user-1", nil)
	req.Header.Set("Authorization", "Bearer "+freeSignup.APIKey)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusPaymentRequired, w.Code)

	// 5. Pro project with 10,000 messages passes
	proRes, err := cp.CreateOrganizationWithDefaultProject(context.Background(), "Acme Pro", "pro@acme.io", "pro")
	require.NoError(t, err)
	ms.usage[proRes.Project.ID.String()] = &metering.UsageSummary{
		ProjectID:       proRes.Project.ID.String(),
		TotalMessages:   10000,
		MonthlyEpisodes: 100,
	}
	req = httptest.NewRequest(http.MethodPost, "/sessions/v1/s1/memories/?agent_id=a1&user_id=user-1", nil)
	req.Header.Set("Authorization", "Bearer "+proRes.APIKey.RawKey)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)

	// 6. Revoking a key causes 401 Unauthorized on subsequent requests
	req = httptest.NewRequest(http.MethodDelete, "/control/v1/api-keys/"+freeSignup.KeyID, nil)
	req.Header.Set("Authorization", "Bearer "+freeSignup.APIKey)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)

	req = httptest.NewRequest(http.MethodGet, "/control/v1/usage", nil)
	req.Header.Set("Authorization", "Bearer "+freeSignup.APIKey)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

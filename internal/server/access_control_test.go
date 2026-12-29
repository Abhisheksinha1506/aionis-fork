package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/config"
	"github.com/aionis-ai/aionis/internal/controlplane"
)

const testClusterKey = "access-control-cluster-key"

// fakeControlPlane resolves every project key to a fixed set of scopes and records signups.
type fakeControlPlane struct {
	controlplane.Store
	scopes      []string
	agentID     string
	signupPlan  string
	signupCalls int
}

func (f *fakeControlPlane) ResolveAPIKey(ctx context.Context, rawKey string) (*controlplane.ResolvedKey, error) {
	return &controlplane.ResolvedKey{
		ProjectID: "11111111-1111-1111-1111-111111111111",
		PlanTier:  controlplane.PlanFree,
		Scopes:    f.scopes,
		AgentID:   f.agentID,
	}, nil
}

func (f *fakeControlPlane) GetProjectSettings(ctx context.Context, projectID, secret string) (*controlplane.ProjectSettings, error) {
	return &controlplane.ProjectSettings{}, nil
}

func (f *fakeControlPlane) CreateOrganizationWithDefaultProject(ctx context.Context, name, ownerEmail, planTier string) (*controlplane.SignupResult, error) {
	f.signupCalls++
	f.signupPlan = planTier
	return &controlplane.SignupResult{
		Organization: &controlplane.Organization{},
		Project:      &controlplane.Project{},
		APIKey:       &controlplane.APIKeyWithSecret{Key: &controlplane.ProjectAPIKey{ID: uuid.New()}},
	}, nil
}

func setAccessControlConfig(t *testing.T, env map[string]string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("AIONIS_CLUSTER_API_KEY", testClusterKey)
	for key, value := range env {
		t.Setenv(key, value)
	}
	config.LoadDefault()
	config.ApplyEnvOverrides()
}

// accessStatus returns the status of a request that passes through the access control middleware only.
// Session requests omit agent_id, so an authorized one stops at 400.
func accessStatus(cp controlplane.Store, method, path, token string) int {
	router := gin.New()
	router.Use(AccessControlMiddleware(&AppState{ControlPlane: cp, Logger: zap.NewNop()}))
	router.NoRoute(func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w.Code
}

func TestAccessControl_EnforcesKeyScopes(t *testing.T) {
	setAccessControlConfig(t, nil)

	const session, admin = "session:rw", "cluster:admin"
	for _, tc := range []struct {
		method, path string
		scopes       []string
		want         int
	}{
		{http.MethodGet, "/sessions/v1/s1/memories/", []string{session}, http.StatusBadRequest},
		{http.MethodGet, "/sessions/v1/s1/memories/", []string{admin}, http.StatusForbidden},
		{http.MethodGet, "/sessions/v1/s1/memories/", nil, http.StatusForbidden},
		{http.MethodPost, "/cluster/v1/agents/", []string{session}, http.StatusForbidden},
		{http.MethodPost, "/cluster/v1/agents/", []string{admin}, http.StatusOK},
		{http.MethodPost, "/console/api/agents", []string{session}, http.StatusForbidden},
		{http.MethodPost, "/control/v1/api-keys", []string{session}, http.StatusForbidden},
		{http.MethodPut, "/control/v1/project/settings", []string{session}, http.StatusForbidden},
		{http.MethodPost, "/control/v1/api-keys", []string{session, admin}, http.StatusOK},
		{http.MethodGet, "/control/v1/usage", []string{session}, http.StatusOK},
		{http.MethodGet, "/control/v1/usage", []string{admin}, http.StatusOK},
		{http.MethodGet, "/control/v1/usage", nil, http.StatusForbidden},
	} {
		got := accessStatus(&fakeControlPlane{scopes: tc.scopes}, tc.method, tc.path, "aionis_live_test")
		assert.Equal(t, tc.want, got, "%s %s with %v", tc.method, tc.path, tc.scopes)
	}
}

func TestAccessControl_BoundKeyActsOnlyAsItsAgent(t *testing.T) {
	setAccessControlConfig(t, nil)
	for _, tc := range []struct {
		name, boundTo, query string
		want                 int
	}{
		{"bound to this agent", "a1", "?agent_id=a1&user_id=user-1", http.StatusOK},
		{"bound to another agent", "a1", "?agent_id=a2&user_id=user-1", http.StatusForbidden},
		{"other agent as a second value", "a1", "?agent_id=a2&agent_id=a1&user_id=user-1", http.StatusForbidden},
		{"missing agent", "a1", "?user_id=user-1", http.StatusBadRequest},
		{"not bound", "", "?agent_id=a2&user_id=user-1", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			as := &AppState{
				ControlPlane:       &fakeControlPlane{scopes: []string{"session:rw"}, agentID: tc.boundTo},
				AgentService:       &stubAgentMgr{},
				SessionService:     &stubSessionMgr{},
				SessionTypeService: &stubSessionTypeMgr{},
				AgentGroupService:  &stubAgentGroupMgr{},
				Logger:             zap.NewNop(),
			}
			router := gin.New()
			router.Use(AccessControlMiddleware(as))
			router.NoRoute(func(c *gin.Context) { c.Status(http.StatusOK) })
			req := httptest.NewRequest(http.MethodGet, "/sessions/v1/s1/memories/"+tc.query, nil)
			req.Header.Set("Authorization", "Bearer aionis_live_test")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			assert.Equal(t, tc.want, w.Code, w.Body.String())
		})
	}
}

func TestCreateAPIKey_BindsAgent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/keys", createAPIKeyHandler(&AppState{ControlPlane: newMockControlPlaneStore(), Logger: zap.NewNop()}))
	for body, want := range map[string]int{
		`{"name":"k","agent_id":" a1 "}`:                                       http.StatusCreated,
		`{"name":"k","agent_id":"a1","scopes":["session:rw","cluster:admin"]}`: http.StatusBadRequest,
		`{"name":"k","agent_id":"` + strings.Repeat("a", 256) + `"}`:           http.StatusBadRequest,
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/keys", strings.NewReader(body)))
		assert.Equal(t, want, w.Code, w.Body.String())
		if want == http.StatusCreated {
			assert.Contains(t, w.Body.String(), `"agent_id":"a1"`)
		}
	}
}

func TestAccessControl_KeylessSessionsNeedOptIn(t *testing.T) {
	setAccessControlConfig(t, nil)
	assert.Equal(t, http.StatusUnauthorized, accessStatus(nil, http.MethodGet, "/sessions/v1/s1/memories/", ""))

	setAccessControlConfig(t, map[string]string{"AIONIS_ALLOW_DEFAULT_AUTH": "true"})
	assert.Equal(t, http.StatusBadRequest, accessStatus(nil, http.MethodGet, "/sessions/v1/s1/memories/", ""))
	assert.Equal(t, http.StatusUnauthorized, accessStatus(nil, http.MethodPost, "/cluster/v1/agents/", ""))
}

func TestSignup_AlwaysStartsOnFreePlan(t *testing.T) {
	setAccessControlConfig(t, nil)

	for plan, want := range map[string]int{
		"":           http.StatusCreated,
		"free":       http.StatusCreated,
		" Free ":     http.StatusCreated,
		"oss":        http.StatusBadRequest,
		"pro":        http.StatusBadRequest,
		"enterprise": http.StatusBadRequest,
	} {
		cp := &fakeControlPlane{}
		router := gin.New()
		router.POST("/signup", signupHandler(&AppState{ControlPlane: cp, Logger: zap.NewNop()}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/signup", strings.NewReader(`{"name":"Acme","plan_tier":"`+plan+`"}`)))

		require.Equal(t, want, w.Code, "plan %q", plan)
		if want == http.StatusCreated {
			assert.Equal(t, controlplane.PlanFree, cp.signupPlan)
		} else {
			assert.Zero(t, cp.signupCalls)
		}
	}
}

func TestCreateAPIKey_RejectsUnknownScopes(t *testing.T) {
	setAccessControlConfig(t, nil)
	// The fake store panics if the handler reaches it.
	router := gin.New()
	router.POST("/api-keys", createAPIKeyHandler(&AppState{ControlPlane: &fakeControlPlane{}, Logger: zap.NewNop()}))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api-keys", strings.NewReader(`{"name":"k","scopes":["session:rw","root"]}`)))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "root")
}

func TestSetupRouter_RejectsOversizedBodies(t *testing.T) {
	setAccessControlConfig(t, nil)
	config.Get().Common.Http.MaxRequestSize = 64
	router := SetupRouter(&AppState{MemoryService: &mockMemoryService{}, ControlPlane: &fakeControlPlane{}, Logger: zap.NewNop(), Config: config.Get()})

	body := `{"name":"` + strings.Repeat("x", 100) + `"}`
	for name, declareLength := range map[string]bool{"declared length": true, "chunked": false} {
		req := httptest.NewRequest(http.MethodPost, "/control/v1/signup", strings.NewReader(body))
		if !declareLength {
			req.ContentLength = -1
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.GreaterOrEqual(t, w.Code, 400, name)
		if declareLength {
			assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
		}
	}
}

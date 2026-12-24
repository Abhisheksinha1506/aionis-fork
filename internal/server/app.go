package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/billing"
	"github.com/aionis-ai/aionis/internal/config"
	"github.com/aionis-ai/aionis/internal/controlplane"
	"github.com/aionis-ai/aionis/internal/graph"
	"github.com/aionis-ai/aionis/internal/knowledge"
	"github.com/aionis-ai/aionis/internal/memory"
	"github.com/aionis-ai/aionis/internal/metering"
	"github.com/aionis-ai/aionis/internal/numa"
	"github.com/aionis-ai/aionis/internal/orchestrator"
	"github.com/aionis-ai/aionis/internal/orchestrator/agentgroups"
	"github.com/aionis-ai/aionis/internal/orchestrator/agents"
	"github.com/aionis-ai/aionis/internal/orchestrator/logging"
	"github.com/aionis-ai/aionis/internal/orchestrator/sessions"
	"github.com/aionis-ai/aionis/internal/orchestrator/sessiontypes"
	"github.com/aionis-ai/aionis/internal/orchestrator/users"
)

// AppState holds all application services.
type AppState struct {
	MemoryService      memory.MemoryService
	Logger             *zap.Logger
	Config             *config.Config
	Orchestrator       *orchestrator.Orchestrator
	AgentService       agents.AgentManager
	AgentGroupService  agentgroups.AgentGroupManager
	SessionService     sessions.SessionManager
	SessionTypeService sessiontypes.SessionTypeManager
	UserService        users.UserService
	ControlPlane       controlplane.Store
	Billing            billing.Store
	Metering           metering.Store
	RateLimiter        *metering.RateLimiter

	mcpMu      sync.Mutex
	MCPProcess *os.Process // MCP server process
	mcpDone    chan error
}

// NewAppState creates and initializes the application state.
func NewAppState(logger *zap.Logger) (*AppState, error) {
	pgConfig := config.Postgres()

	logger.Info("Database configuration",
		zap.String("host", pgConfig.Host),
		zap.Int("port", pgConfig.Port),
		zap.String("database", pgConfig.Database),
		zap.String("user", pgConfig.User))

	numaConfig := config.Numa()
	neo4jConfig := graph.Neo4jConfig{
		URI:      numaConfig.Neo4j.URI,
		Username: numaConfig.Neo4j.Username,
		Password: numaConfig.Neo4j.Password,
		Database: numaConfig.Neo4j.Database,
	}

	if neo4jConfig.URI == "" {
		return nil, fmt.Errorf("Neo4j URI is required for Aionis - please configure numa.neo4j.uri")
	}

	memoryConfig := &knowledge.KnowledgeMemoryServiceConfig{
		DatabaseURL:          pgConfig.DSN(),
		MaxConnections:       pgConfig.MaxOpenConnections,
		EnableMigrations:     true,
		Neo4jURI:             neo4jConfig.URI,
		Neo4jUser:            neo4jConfig.Username,
		Neo4jPassword:        neo4jConfig.Password,
		OpenAIAPIKey:         "",
		PythonPath:           ".venv/bin/python",
		KnowledgeServicePath: "internal/knowledge/python/knowledge_service.py",
		WorkerURL:            numaConfig.WorkerURL,
		WorkerSecret:         numaConfig.WorkerSecret,
		EmbeddingConfig: numa.EmbeddingServiceConfig{
			Provider:     "local",
			Dimension:    384,
			Model:        "all-MiniLM-L6-v2",
			BaseURL:      numaConfig.WorkerURL,
			WorkerSecret: numaConfig.WorkerSecret,
		},
		TokenCounterType: "simple",
	}

	memoryService, err := knowledge.NewKnowledgeMemoryService(memoryConfig, logger)
	if err != nil {
		return nil, fmt.Errorf("failed to create knowledge-enhanced memory service: %w", err)
	}

	db := memoryService.GetDB()
	interactionStore := logging.NewPostgresInteractionStore(db)

	orchestratorService, err := orchestrator.NewOrchestrator(config.Get(), interactionStore)
	if err != nil {
		return nil, fmt.Errorf("failed to create orchestrator: %w", err)
	}

	agentGroupStore := agentgroups.NewPostgresStore(db)
	agentGroupService := agentgroups.NewService(agentGroupStore)

	agentStore := agents.NewPostgresStore(db)
	agentService := agents.NewServiceWithAgentGroups(agentStore, agentGroupStore)

	userStore := users.NewUserStore(db)
	userService := users.NewUserService(userStore)

	sessionTypeStore := sessiontypes.NewPostgresStore(db)
	sessionTypeService := sessiontypes.NewSessionTypeService(sessionTypeStore)

	sessionStore := sessions.NewPostgresStore(db)
	sessionService := sessions.NewService(sessionStore)

	cpStore := controlplane.NewPostgresStore(db)
	billingStore := billing.NewPostgresStore(db)
	meteringStore := metering.NewPostgresStore(db)
	rateLimiter := metering.NewRateLimiter()

	return &AppState{
		MemoryService:      memoryService,
		Logger:             logger,
		Config:             config.Get(),
		Orchestrator:       orchestratorService,
		AgentService:       agentService,
		AgentGroupService:  agentGroupService,
		SessionService:     sessionService,
		SessionTypeService: sessionTypeService,
		UserService:        userService,
		ControlPlane:       cpStore,
		Billing:            billingStore,
		Metering:           meteringStore,
		RateLimiter:        rateLimiter,
	}, nil
}

// NewCORSConfig builds the CORS middleware configuration from loaded HTTP settings.
func NewCORSConfig(allowOrigins []string) cors.Config {
	if len(allowOrigins) == 0 {
		allowOrigins = []string{
			"http://localhost:8080",
			"http://127.0.0.1:8080",
		}
	}
	return cors.Config{
		AllowOrigins:     allowOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: false,
		MaxAge:           12 * time.Hour,
	}
}

// SetupRouter configures all HTTP routes and middleware.
func SetupRouter(as *AppState) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)

	router := gin.New()

	var allowOrigins []string
	var maxRequestSize int64
	if as.Config != nil {
		allowOrigins = as.Config.Common.Http.CORSAllowOrigins
		maxRequestSize = as.Config.Common.Http.MaxRequestSize
	}
	router.Use(cors.New(NewCORSConfig(allowOrigins)))
	router.Use(gin.Logger())
	router.Use(gin.Recovery())
	router.Use(RequestSizeMiddleware(maxRequestSize))

	router.GET("/health", func(c *gin.Context) {
		ctx := c.Request.Context()
		err := as.MemoryService.StartupHealthCheck(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status":    "unhealthy",
				"timestamp": time.Now().Format(time.RFC3339),
				"error":     err.Error(),
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"status":    "healthy",
			"timestamp": time.Now().Format(time.RFC3339),
			"services": gin.H{
				"database": "healthy",
				"memory":   "healthy",
			},
		})
	})

	router.Use(AccessControlMiddleware(as))
	router.Use(QuotaEnforcementMiddleware(as))
	router.Use(InteractionLoggingMiddleware(as))

	billingWebhooks := router.Group("/billing/v1/webhooks")
	{
		billingWebhooks.POST("/stripe", stripeWebhookHandler(as))
		billingWebhooks.POST("/razorpay", razorpayWebhookHandler(as))
	}

	control := router.Group("/control/v1")
	{
		control.POST("/signup", signupHandler(as))
		control.GET("/usage", getUsageHandler(as))
		control.GET("/billing", getBillingHandler(as))
		control.GET("/project/settings", getProjectSettingsHandler(as))
		control.PUT("/project/settings", putProjectSettingsHandler(as))
		control.POST("/api-keys", createAPIKeyHandler(as))
		control.DELETE("/api-keys/:keyId", revokeAPIKeyHandler(as))
	}

	cluster := router.Group("/cluster/v1")
	{
		usersGroup := cluster.Group("/users")
		{
			usersGroup.POST("/", createUser(as))
			usersGroup.DELETE("/:userId", deleteUser(as))
		}

		agentsGroup := cluster.Group("/agents")
		{
			agentsGroup.POST("/", registerAgent(as))
			agentsGroup.GET("/:agentId", getAgent(as))
			agentsGroup.PUT("/:agentId", updateAgent(as))
			agentsGroup.DELETE("/:agentId", deleteAgent(as))
			agentsGroup.GET("/", listAgents(as))
		}

		agentGroups := cluster.Group("/agent-groups")
		{
			agentGroups.POST("/", registerAgentGroup(as))
			agentGroups.GET("/", listAgentGroups(as))
			agentGroups.GET("/:groupId", getAgentGroup(as))
			agentGroups.PUT("/:groupId", updateAgentGroup(as))
			agentGroups.DELETE("/:groupId", deleteAgentGroup(as))
		}

		sessionTypes := cluster.Group("/session-types")
		{
			sessionTypes.POST("/", registerSessionType(as))
			sessionTypes.GET("/", listSessionTypes(as))
			sessionTypes.GET("/:sessionTypeId", getSessionType(as))
			sessionTypes.PUT("/:sessionTypeId", updateSessionType(as))
			sessionTypes.DELETE("/:sessionTypeId", deleteSessionType(as))
		}

		sessionsGroup := cluster.Group("/sessions")
		{
			sessionsGroup.POST("/", createSession(as))
			sessionsGroup.DELETE("/:sessionId", deleteSession(as))
		}

		monitoring := cluster.Group("/monitoring")
		{
			monitoring.GET("/agents/:agentId", monitorAgent(as))
			monitoring.GET("/sessions/:sessionId", monitorSession(as))
		}
	}

	sessionsAPI := router.Group("/sessions/v1")
	{
		memories := sessionsAPI.Group("/:sessionId/memories")
		{
			memories.GET("/", getMemory(as))
			memories.POST("/", createMemory(as))
			memories.GET("/search", searchMemory(as))
			memories.DELETE("/", deleteMemory(as))
		}

		knowledgeGroup := sessionsAPI.Group("/:sessionId/knowledge")
		{
			knowledgeGroup.GET("/", searchKnowledge(as))
			knowledgeGroup.POST("/", createKnowledge(as))
			knowledgeGroup.PUT("/", updateKnowledge(as))
			knowledgeGroup.DELETE("/", deleteKnowledge(as))
		}
	}

	return router
}

// NewHTTPServer creates an http.Server with safe default timeouts.
func NewHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}

// SetupSignalHandler registers SIGINT/SIGTERM graceful shutdown.
func SetupSignalHandler(as *AppState, srv *http.Server, logger *zap.Logger) chan struct{} {
	done := make(chan struct{}, 1)

	signalCh := make(chan os.Signal, 1)
	signal.Notify(signalCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-signalCh
		logger.Info("Shutting down server...")

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			logger.Error("Error during server shutdown", zap.Error(err))
		}

		if err := as.MemoryService.Close(ctx); err != nil {
			logger.Error("Error closing memory service", zap.Error(err))
		}

		StopMCPServer(as, logger)
		done <- struct{}{}
	}()

	return done
}

// StartMCPServer starts the MCP server subprocess if enabled.
func StartMCPServer(as *AppState) error {
	mcpConfig := config.MCP()
	if !mcpConfig.Enabled {
		as.Logger.Info("MCP server disabled in configuration")
		return nil
	}

	as.Logger.Info("Starting MCP server",
		zap.String("python_path", mcpConfig.PythonPath),
		zap.Int("port", mcpConfig.Port))

	cmd := exec.Command(mcpConfig.PythonPath, "-m", "internal.mcp.server")
	httpConfig := config.Http()
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("AIONIS_BASE_URL=http://localhost:%d", httpConfig.Port),
		fmt.Sprintf("AIONIS_TIMEOUT=%d", mcpConfig.Timeout),
		fmt.Sprintf("AIONIS_BASE_URL=http://localhost:%d", httpConfig.Port),
		fmt.Sprintf("AIONIS_TIMEOUT=%d", mcpConfig.Timeout),
		fmt.Sprintf("MCP_LOG_LEVEL=%s", mcpConfig.LogLevel),
	)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start MCP server: %w", err)
	}

	doneCh := make(chan error, 1)
	as.mcpMu.Lock()
	as.MCPProcess = cmd.Process
	as.mcpDone = doneCh
	as.mcpMu.Unlock()

	as.Logger.Info("MCP server started successfully", zap.Int("pid", cmd.Process.Pid))

	go func() {
		err := cmd.Wait()
		if err != nil {
			as.Logger.Error("MCP server process ended", zap.Error(err))
		} else {
			as.Logger.Info("MCP server process ended normally")
		}
		as.mcpMu.Lock()
		as.MCPProcess = nil
		as.mcpMu.Unlock()
		doneCh <- err
		close(doneCh)
	}()

	return nil
}

// StopMCPServer stops the MCP server subprocess.
func StopMCPServer(as *AppState, logger *zap.Logger) {
	as.mcpMu.Lock()
	proc := as.MCPProcess
	done := as.mcpDone
	as.mcpMu.Unlock()

	if proc == nil {
		return
	}

	logger.Info("Stopping MCP server", zap.Int("pid", proc.Pid))

	if err := proc.Signal(syscall.SIGTERM); err != nil {
		logger.Error("Failed to send SIGTERM to MCP server", zap.Error(err))
		if err := proc.Kill(); err != nil {
			logger.Error("Failed to kill MCP server", zap.Error(err))
		}
	}

	if done != nil {
		select {
		case err := <-done:
			if err != nil {
				logger.Error("MCP server shutdown error", zap.Error(err))
			} else {
				logger.Info("MCP server shutdown successfully")
			}
		case <-time.After(5 * time.Second):
			logger.Warn("MCP server shutdown timeout, force killing")
			_ = proc.Kill()
		}
	}
}

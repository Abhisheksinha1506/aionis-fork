package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/driver/pgdriver"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/memory"
	"github.com/aionis-ai/aionis/internal/numa"
	"github.com/aionis-ai/aionis/internal/tenant"
	"github.com/aionis-ai/aionis/internal/zerrors"
)

const (
	// maxLockConnections bounds the PostgreSQL connections used only to hold session locks.
	maxLockConnections = 10
	// maxLocksPerProject bounds the locks one project holds on this instance, so it cannot use up
	// every lock connection and block other tenants.
	maxLocksPerProject = 5
	// maxLockedWork bounds the work done under one lock. It is far above normal durations, because
	// abandoning a worker call releases the lock while the worker may still be writing.
	maxLockedWork = 2 * time.Minute
	// lockWaitTimeout is how long a write waits for another write to the same session and agent.
	lockWaitTimeout = 30 * time.Second
	// lockRetryInterval is the delay between attempts to take a session lock.
	lockRetryInterval = 50 * time.Millisecond

	defaultSearchLimit = 10
	maxSearchLimit     = 100
	// minSearchScore is the lowest cosine similarity that counts as a match by meaning. A lower request
	// is raised to it, because unrelated short texts often score between 0 and 0.2.
	minSearchScore = 0.3
	// queryEmbeddingTimeout bounds the embedding of a search query, which then falls back to text.
	queryEmbeddingTimeout = 10 * time.Second
)

// initializeDatabase initializes PostgreSQL database connection
func initializeDatabase(databaseURL string, maxConnections int) (*bun.DB, error) {
	sqldb := sql.OpenDB(pgdriver.NewConnector(pgdriver.WithDSN(databaseURL)))
	sqldb.SetMaxOpenConns(maxConnections)
	sqldb.SetMaxIdleConns(maxConnections / 2)
	sqldb.SetConnMaxLifetime(time.Hour)

	db := bun.NewDB(sqldb, pgdialect.New())
	return db, nil
}

// initializeTokenCounter creates a simple token counter
func initializeTokenCounter(counterType string) memory.TokenCounter {
	return &SimpleTokenCounter{}
}

// SimpleTokenCounter implements basic token counting
type SimpleTokenCounter struct{}

func (s *SimpleTokenCounter) CountTokens(text string) int {
	return len(strings.Fields(text)) // Simple word count approximation
}

func (s *SimpleTokenCounter) CountTokensBatch(texts []string) []int {
	counts := make([]int, len(texts))
	for i, text := range texts {
		counts[i] = s.CountTokens(text)
	}
	return counts
}

// KnowledgeMemoryService - Knowledge graph enhanced memory service
// Uses direct Neo4j integration for knowledge extraction and storage
type KnowledgeMemoryService struct {
	// Core services
	knowledgeClient  *KnowledgeClient // Direct Neo4j knowledge integration
	embeddingService numa.EmbeddingService
	tokenCounter     memory.TokenCounter
	db               *bun.DB // PostgreSQL for sessions/users only
	lockDB           *bun.DB // Separate pool for session locks, so waiting writes cannot starve db
	locksMu          sync.Mutex
	locksByProject   map[string]int // Locks held or being tried per project; guarded by locksMu
	config           *KnowledgeMemoryServiceConfig
	logger           *zap.Logger

	// Store for PostgreSQL operations (sessions, users)
	pgStore *memory.AionisMemoryStore
}

// KnowledgeMemoryServiceConfig - Configuration for knowledge graph-enhanced memory service
type KnowledgeMemoryServiceConfig struct {
	DatabaseURL      string // PostgreSQL for sessions/users only
	MaxConnections   int
	EnableMigrations bool

	// Knowledge graph configuration
	Neo4jURI      string
	Neo4jUser     string
	Neo4jPassword string
	OpenAIAPIKey  string // Optional for knowledge extraction

	// Python / Worker paths
	PythonPath           string // Path to Python executable in .venv
	KnowledgeServicePath string // Path to our Python extraction service
	WorkerURL            string // Persistent Python worker URL (e.g. http://127.0.0.1:8091)
	WorkerSecret         string // Shared secret sent to the Python worker

	// Embedding configuration
	EmbeddingConfig  numa.EmbeddingServiceConfig
	TokenCounterType string
}

// NewKnowledgeMemoryService creates a memory service using knowledge graph integration
func NewKnowledgeMemoryService(config *KnowledgeMemoryServiceConfig, logger *zap.Logger) (*KnowledgeMemoryService, error) {
	if config == nil {
		return nil, fmt.Errorf("configuration cannot be nil")
	}

	// Validate required configuration
	if config.Neo4jURI == "" || config.Neo4jUser == "" || config.Neo4jPassword == "" {
		return nil, fmt.Errorf("Neo4j configuration is required for knowledge graph")
	}

	if config.PythonPath == "" {
		return nil, fmt.Errorf("Python path is required for extraction service")
	}

	if config.KnowledgeServicePath == "" {
		return nil, fmt.Errorf("Extraction service path is required")
	}

	logger.Info("Initializing Knowledge Memory Service",
		zap.String("neo4j_uri", config.Neo4jURI),
		zap.String("python_path", config.PythonPath),
		zap.String("knowledge_service_path", config.KnowledgeServicePath))

	// Initialize PostgreSQL database for sessions/users
	db, err := initializeDatabase(config.DatabaseURL, config.MaxConnections)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize PostgreSQL database: %w", err)
	}

	lockDB, err := initializeDatabase(config.DatabaseURL, maxLockConnections)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to initialize PostgreSQL lock connections: %w", err)
	}

	// Initialize embedding service
	embeddingService, err := numa.NewEmbeddingService(config.EmbeddingConfig)
	if err != nil {
		db.Close()
		lockDB.Close()
		return nil, fmt.Errorf("failed to initialize embedding service: %w", err)
	}

	// Initialize token counter
	tokenCounter := initializeTokenCounter(config.TokenCounterType)

	// Initialize PostgreSQL store for sessions/users
	pgStore := memory.NewAionisMemoryStore(db, embeddingService, nil, nil, tokenCounter)

	// Initialize Knowledge client
	knowledgeClient := NewHTTPKnowledgeClient(
		config.WorkerURL,
		config.WorkerSecret,
		0,
		logger,
	)

	service := &KnowledgeMemoryService{
		knowledgeClient:  knowledgeClient,
		embeddingService: embeddingService,
		tokenCounter:     tokenCounter,
		db:               db,
		lockDB:           lockDB,
		config:           config,
		logger:           logger,
		pgStore:          pgStore,
	}

	// Run migrations if enabled
	if config.EnableMigrations {
		err = service.runMigrations(context.Background())
		if err != nil {
			service.Close(context.Background())
			return nil, fmt.Errorf("failed to run migrations: %w", err)
		}
	}

	logger.Info("Knowledge memory service initialized successfully")
	return service, nil
}

// Initialize initializes the knowledge memory service (alias for existing method)
func (s *KnowledgeMemoryService) Initialize(ctx context.Context) error {
	// This method already exists, just creating an alias to match interface
	return nil // Already initialized in NewKnowledgeMemoryService
}

// StartupHealthCheck performs critical health checks for startup
func (s *KnowledgeMemoryService) StartupHealthCheck(ctx context.Context) error {
	return s.HealthCheck(ctx)
}

// Close closes the knowledge memory service and cleans up resources
func (s *KnowledgeMemoryService) Close(ctx context.Context) error {
	var errs []error
	for _, db := range []*bun.DB{s.db, s.lockDB} {
		if db != nil {
			errs = append(errs, db.Close())
		}
	}
	return errors.Join(errs...)
}

// HealthCheck performs a health check
func (s *KnowledgeMemoryService) HealthCheck(ctx context.Context) error {
	// Check PostgreSQL
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("PostgreSQL health check failed: %w", err)
	}

	// Check Knowledge
	if err := s.knowledgeClient.HealthCheck(ctx); err != nil {
		return fmt.Errorf("Knowledge health check failed: %w", err)
	}

	return nil
}

// sessionLock names the advisory lock of one agent in a session, or of the whole session when agentID is
// empty. A whole-session lock excludes every agent lock of that session.
type sessionLock struct {
	groupID string
	agentID string
}

// withSessionLock runs work while holding a PostgreSQL advisory lock for the caller's project, session
// and agent, so graph and message writes from any server instance cannot interleave. An empty agentID
// locks the session for every agent. It returns an
// ErrLockAcquisitionFailed error without running work if the lock is not free within lockWaitTimeout.
//
// A client disconnect stops the wait but not work, which runs for at most maxLockedWork: abandoning a
// worker call would release the lock while the worker may still be writing.
func (s *KnowledgeMemoryService) withSessionLock(ctx context.Context, sessionID, agentID string, work func(ctx context.Context) error) error {
	waitCtx, cancel := context.WithTimeout(ctx, lockWaitTimeout)
	defer cancel()

	lock := sessionLock{groupID: tenant.NamespaceGroupID(ctx, sessionID), agentID: agentID}
	for {
		release, acquired, err := s.trySessionLock(waitCtx, lock)
		if err != nil {
			return zerrors.NewAdvisoryLockError(err)
		}
		if acquired {
			defer release()
			workCtx, cancelWork := context.WithTimeout(context.WithoutCancel(ctx), maxLockedWork)
			defer cancelWork()
			return work(workCtx)
		}
		select {
		case <-waitCtx.Done():
			return zerrors.NewAdvisoryLockError(waitCtx.Err())
		case <-time.After(lockRetryInterval):
		}
	}
}

// reserveProjectLock counts one lock against projectID and reports whether it is within
// maxLocksPerProject. Each successful reservation needs one releaseProjectLock call.
func (s *KnowledgeMemoryService) reserveProjectLock(projectID string) bool {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	if s.locksByProject[projectID] >= maxLocksPerProject {
		return false
	}
	if s.locksByProject == nil {
		s.locksByProject = make(map[string]int)
	}
	s.locksByProject[projectID]++
	return true
}

// releaseProjectLock returns a reservation made by reserveProjectLock.
func (s *KnowledgeMemoryService) releaseProjectLock(projectID string) {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	if s.locksByProject[projectID]--; s.locksByProject[projectID] == 0 {
		delete(s.locksByProject, projectID)
	}
}

// trySessionLock makes one attempt to take lock. Only a successful attempt keeps
// its connection and project reservation, until release is called, so waiting writes use up neither.
func (s *KnowledgeMemoryService) trySessionLock(ctx context.Context, lock sessionLock) (release func(), acquired bool, err error) {
	projectID := tenant.ProjectIDFromContext(ctx)
	if !s.reserveProjectLock(projectID) {
		return nil, false, nil
	}
	defer func() {
		if !acquired {
			s.releaseProjectLock(projectID)
		}
	}()

	conn, err := s.lockDB.Conn(ctx)
	if err != nil {
		return nil, false, err
	}
	// The transaction holds the lock, so it must not end when ctx does.
	tx, err := conn.BeginTx(context.WithoutCancel(ctx), nil)
	if err != nil {
		_ = conn.Close()
		return nil, false, err
	}
	closeTx := func() {
		_ = tx.Rollback()
		_ = conn.Close()
	}

	sessionKey := fmt.Sprintf("%q", lock.groupID)
	if lock.agentID == "" {
		err = tx.NewRaw("SELECT pg_try_advisory_xact_lock(hashtextextended(?, 0))", sessionKey).Scan(ctx, &acquired)
	} else {
		// Agents share the session lock, so they exclude a whole-session lock but not each other.
		err = tx.NewRaw(
			"SELECT pg_try_advisory_xact_lock_shared(hashtextextended(?, 0)) AND pg_try_advisory_xact_lock(hashtextextended(?, 0))",
			sessionKey, fmt.Sprintf("%s/%q", sessionKey, lock.agentID)).Scan(ctx, &acquired)
	}
	if err != nil || !acquired {
		closeTx()
		return nil, false, err
	}
	return func() {
		closeTx()
		s.releaseProjectLock(projectID)
	}, true, nil
}

// PutMemory stores memory in PostgreSQL and processes it into knowledge graph.
// Writes to the same session and agent run one at a time.
func (s *KnowledgeMemoryService) PutMemory(ctx context.Context, sessionID, agentID string, mem *memory.Memory, skipProcessing bool) error {
	if err := s.prepareMessages(ctx, mem.Messages); err != nil {
		return err
	}
	return s.withSessionLock(ctx, sessionID, agentID, func(ctx context.Context) error {
		if err := s.checkSessionOwner(ctx, sessionID); err != nil {
			return err
		}
		return s.putMemory(ctx, sessionID, agentID, mem, skipProcessing)
	})
}

// ReplaceMemory stores mem and then deletes the agent's older messages in the session. The new messages
// are stored first, so a failure never loses the old ones; the whole call can be retried.
func (s *KnowledgeMemoryService) ReplaceMemory(ctx context.Context, sessionID, agentID string, mem *memory.Memory) error {
	if err := s.prepareMessages(ctx, mem.Messages); err != nil {
		return err
	}
	return s.withSessionLock(ctx, sessionID, agentID, func(ctx context.Context) error {
		if err := s.checkSessionOwner(ctx, sessionID); err != nil {
			return err
		}
		old, err := s.pgStore.GetMessages(ctx, sessionID, agentID, "", 0, uuid.Nil)
		if err != nil {
			return fmt.Errorf("failed to load session messages: %w", err)
		}
		if err := s.putMemory(ctx, sessionID, agentID, mem, false); err != nil {
			return err
		}
		if len(old) == 0 {
			return nil
		}
		oldUUIDs := make([]uuid.UUID, len(old))
		for i, msg := range old {
			oldUUIDs[i] = msg.UUID
		}
		return s.deleteMessages(ctx, sessionID, agentID, oldUUIDs)
	})
}

// DeleteSessionData deletes the graph data and messages of every agent in a session, then runs finish
// while the session is still locked against writes. If any step fails, the call can be retried.
func (s *KnowledgeMemoryService) DeleteSessionData(ctx context.Context, sessionID string, finish func(ctx context.Context) error) error {
	return s.withSessionLock(ctx, sessionID, "", func(ctx context.Context) error {
		if err := s.knowledgeClient.Initialize(ctx); err != nil {
			return fmt.Errorf("failed to initialize knowledge client: %w", err)
		}
		if err := s.knowledgeClient.DeleteGroup(ctx, tenant.NamespaceGroupID(ctx, sessionID)); err != nil {
			return err
		}
		if err := s.pgStore.DeleteSessionMessages(ctx, sessionID); err != nil {
			return err
		}
		return finish(ctx)
	})
}

// StartSession runs create while the session ID is locked against writes, so that a new session never exposes
// what an earlier session with the same ID left behind. Leftover messages return an ErrConflict error.
// Leftover graph data without messages is only a copy of deleted text, so it is removed. If a session with
// this ID is active, nothing is removed and create reports the duplicate.
func (s *KnowledgeMemoryService) StartSession(ctx context.Context, sessionID string, create func(ctx context.Context) error) error {
	return s.withSessionLock(ctx, sessionID, "", func(ctx context.Context) error {
		projectID := tenant.ProjectUUIDFromContext(ctx)
		active, err := s.db.NewSelect().
			Model((*memory.SessionSchema)(nil)).
			Where("project_id = ? AND session_id = ?", projectID, sessionID).
			Where("deleted_at IS NULL").
			Exists(ctx)
		if err != nil {
			return fmt.Errorf("failed to check for an active session: %w", err)
		}
		if active {
			return create(ctx)
		}

		hasMessages, err := s.db.NewSelect().
			Model((*memory.MessageSchema)(nil)).
			Where("project_id = ? AND session_id = ?", projectID, sessionID).
			Where("deleted_at IS NULL").
			Exists(ctx)
		if err != nil {
			return fmt.Errorf("failed to check stored messages: %w", err)
		}
		if hasMessages {
			return zerrors.NewConflictError(fmt.Sprintf("messages of an earlier session with id %s are still stored; delete that session first", sessionID))
		}

		if err := s.knowledgeClient.Initialize(ctx); err != nil {
			return fmt.Errorf("failed to initialize knowledge client: %w", err)
		}
		if err := s.knowledgeClient.DeleteGroup(ctx, tenant.NamespaceGroupID(ctx, sessionID)); err != nil {
			return fmt.Errorf("failed to clear leftover graph data: %w", err)
		}
		return create(ctx)
	})
}

// checkSessionOwner returns an error if the session no longer belongs to the user that the request was
// authorized as. The ID of a deleted session can be reused, so a slow request could otherwise reach a new
// session of another user. Check writes under the session lock, and reads after loading the data.
func (s *KnowledgeMemoryService) checkSessionOwner(ctx context.Context, sessionID string) error {
	authorizedUser := tenant.SessionUserFromContext(ctx)
	if authorizedUser == "" {
		return nil
	}
	owner, err := s.getUserIDFromSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if owner != authorizedUser {
		return fmt.Errorf("session %s changed its owner during the request", sessionID)
	}
	return nil
}

// prepareMessages checks the message limits and then embeds the messages. Call it before locking, so a
// slow embedding provider does not hold up other writes. The store enforces the same limits.
func (s *KnowledgeMemoryService) prepareMessages(ctx context.Context, messages []memory.Message) error {
	if err := memory.ValidateMessages(messages); err != nil {
		return err
	}
	return s.embedMessages(ctx, messages)
}

// embedMessages sets the embedding of every message that has content and no embedding yet.
func (s *KnowledgeMemoryService) embedMessages(ctx context.Context, messages []memory.Message) error {
	var pending []int
	var texts []string
	for i, msg := range messages {
		if len(msg.Embedding) == 0 && msg.Content != "" {
			pending = append(pending, i)
			texts = append(texts, msg.Content)
		}
	}
	if len(pending) == 0 {
		return nil
	}

	batch, err := s.embeddingService.Embed(ctx, texts)
	if err != nil {
		return fmt.Errorf("failed to generate message embeddings: %w", err)
	}
	if len(batch.Vectors) != len(pending) {
		return fmt.Errorf("expected %d message embeddings, got %d", len(pending), len(batch.Vectors))
	}
	for i, index := range pending {
		messages[index].Embedding = batch.Vectors[i]
		messages[index].EmbeddingModel = batch.Model
	}
	return nil
}

// putMemory implements PutMemory. The caller must hold the session lock.
func (s *KnowledgeMemoryService) putMemory(ctx context.Context, sessionID, agentID string, mem *memory.Memory, skipProcessing bool) error {
	// Get userID from session for PostgreSQL storage
	userID, err := s.getUserIDFromSession(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("failed to get user ID for session: %w", err)
	}

	// Store in PostgreSQL for API compatibility (always skip processing in pgStore since we handle it here)
	err = s.pgStore.PutMemory(ctx, sessionID, agentID, userID, mem, true)
	if err != nil {
		return fmt.Errorf("failed to store in PostgreSQL: %w", err)
	}

	// Process into knowledge graph if not skipping
	if !skipProcessing {
		err = s.processIntoKnowledgeGraph(ctx, mem, sessionID, agentID)
		if err != nil {
			s.logger.Warn("Failed to process into knowledge graph", zap.Error(err))
			// Don't fail the entire operation if knowledge processing fails
		}
	}

	return nil
}

// episodeSourceDescription labels the episodes an agent creates in a session.
func episodeSourceDescription(sessionID, agentID string) string {
	return fmt.Sprintf("Session %s Agent %s", sessionID, agentID)
}

// processIntoKnowledgeGraph processes messages into the knowledge graph
func (s *KnowledgeMemoryService) processIntoKnowledgeGraph(ctx context.Context, mem *memory.Memory, sessionID, agentID string) error {
	if len(mem.Messages) == 0 {
		return nil
	}

	s.logger.Debug("Starting knowledge graph processing",
		zap.String("sessionID", sessionID),
		zap.String("agentID", agentID),
		zap.Int("message_count", len(mem.Messages)))

	// Initialize knowledge client if not already done
	if err := s.knowledgeClient.Initialize(ctx); err != nil {
		return fmt.Errorf("failed to initialize knowledge client: %w", err)
	}

	// Combine all messages into episode content
	var contentParts []string
	messageUUIDs := make([]string, 0, len(mem.Messages))
	for _, msg := range mem.Messages {
		messageUUIDs = append(messageUUIDs, msg.UUID.String())
		contentParts = append(contentParts, fmt.Sprintf("%s: %s", msg.Role, msg.Content))
	}
	content := strings.Join(contentParts, "\n")

	// Create episode name from session and agent
	episodeName := fmt.Sprintf("session_%s_agent_%s_%d", sessionID, agentID, len(mem.Messages))

	// Namespace groupID by tenant project_id + sessionID for multi-tenant isolation
	groupID := tenant.NamespaceGroupID(ctx, sessionID)

	s.logger.Debug("Adding episode to knowledge graph",
		zap.String("episode_name", episodeName),
		zap.String("group_id", groupID),
		zap.String("agent_id", agentID),
		zap.Int("content_length", len(content)))

	// Add episode to knowledge graph with session-scoped groupID
	result, err := s.knowledgeClient.AddEpisode(ctx, episodeName, content, episodeSourceDescription(sessionID, agentID), groupID, "conversation", agentID, messageUUIDs)
	if err != nil {
		s.logger.Error("Knowledge graph processing failed",
			zap.Error(err),
			zap.String("episode_name", episodeName))
		return fmt.Errorf("failed to add episode to knowledge graph: %w", err)
	}

	s.logger.Debug("Successfully processed messages into knowledge graph",
		zap.String("episode_uuid", result.EpisodeUUID),
		zap.String("session_id", sessionID),
		zap.String("agent_id", agentID),
		zap.Int("nodes_created", result.NodesCreated),
		zap.Int("edges_created", result.EdgesCreated))

	return nil
}

// SearchMemory finds messages of every agent in the session named by the "session_id" metadata, by text
// and by meaning, together with matching facts from the knowledge graph. Embedding and graph failures are
// logged and leave a text search. Without a session it returns facts only.
func (s *KnowledgeMemoryService) SearchMemory(ctx context.Context, query *memory.MemorySearchQuery) (*memory.MemorySearchResult, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	limit = min(limit, maxSearchLimit)

	sessionID, _ := query.Metadata["session_id"].(string)
	if sessionID == "" {
		facts, err := s.searchFacts(ctx, query, limit)
		if err != nil {
			return nil, err
		}
		return &memory.MemorySearchResult{Messages: []memory.Message{}, Facts: facts, TotalCount: len(facts)}, nil
	}

	embedCtx, cancel := context.WithTimeout(ctx, queryEmbeddingTimeout)
	defer cancel()
	embedding, err := s.embeddingService.Embed(embedCtx, []string{query.Text})
	if err != nil {
		s.logger.Warn("Failed to embed search query; searching by text only", zap.Error(err))
		embedding = nil
	}
	messages, err := s.pgStore.SearchSessionMessages(ctx, sessionID, query.Text, embedding, max(query.MinScore, minSearchScore), limit)
	if err != nil {
		return nil, err
	}

	facts, err := s.searchFacts(ctx, query, limit)
	if err != nil {
		s.logger.Warn("Failed to search knowledge graph; returning messages only", zap.Error(err))
		facts = []memory.Fact{}
	}
	if err := s.checkSessionOwner(ctx, sessionID); err != nil {
		return nil, err
	}
	return &memory.MemorySearchResult{Messages: messages, Facts: facts, TotalCount: len(messages)}, nil
}

// searchFacts searches the knowledge graph within the query's session, or else its agent, or else the
// caller's project.
func (s *KnowledgeMemoryService) searchFacts(ctx context.Context, query *memory.MemorySearchQuery, limit int) ([]memory.Fact, error) {
	groupID := tenant.ProjectIDFromContext(ctx)
	if sessionID, _ := query.Metadata["session_id"].(string); sessionID != "" {
		groupID = tenant.NamespaceGroupID(ctx, sessionID)
	} else if query.AgentID != "" {
		groupID = tenant.NamespaceGroupID(ctx, query.AgentID)
	}

	result, err := s.knowledgeClient.Search(ctx, query.Text, []string{groupID}, limit)
	if err != nil {
		return nil, fmt.Errorf("knowledge graph search failed: %w", err)
	}

	facts := make([]memory.Fact, 0, len(result.Results))
	for _, edge := range result.Results {
		// A malformed graph value leaves the zero UUID or time; the fact text is still useful.
		id, _ := uuid.Parse(edge.UUID)
		createdAt, _ := time.Parse(time.RFC3339Nano, edge.CreatedAt)
		facts = append(facts, memory.Fact{
			UUID:      id,
			Content:   edge.Fact,
			AgentID:   query.AgentID,
			CreatedAt: createdAt,
			UpdatedAt: createdAt,
			Rating:    0.8, // Default high rating for KG facts
			Metadata:  map[string]any{"source": "knowledge_graph", "entity": edge.Name},
		})
	}
	return facts, nil
}

// GetMemory retrieves memory using Knowledge
func (s *KnowledgeMemoryService) GetMemory(ctx context.Context, sessionID, agentID string, lastNMessages int, opts ...memory.FilterOption) (*memory.Memory, error) {
	mem, err := s.pgStore.GetMemory(ctx, sessionID, agentID, "", lastNMessages, opts...)
	if err != nil {
		return nil, err
	}
	if err := s.checkSessionOwner(ctx, sessionID); err != nil {
		return nil, err
	}
	return mem, nil
}

// Message management methods (delegate to PostgreSQL store for API compatibility)
func (s *KnowledgeMemoryService) GetMessages(ctx context.Context, sessionID, agentID string, lastNMessages int, beforeUUID uuid.UUID) ([]memory.Message, error) {
	messages, err := s.pgStore.GetMessages(ctx, sessionID, agentID, "", lastNMessages, beforeUUID)
	if err != nil {
		return nil, err
	}
	if err := s.checkSessionOwner(ctx, sessionID); err != nil {
		return nil, err
	}
	return messages, nil
}

func (s *KnowledgeMemoryService) GetMessageList(ctx context.Context, sessionID, agentID string, pageNumber, pageSize int) (*memory.MessageListResponse, error) {
	return s.pgStore.GetMessageList(ctx, sessionID, agentID, "", pageNumber, pageSize)
}

func (s *KnowledgeMemoryService) GetMessagesByUUID(ctx context.Context, sessionID, agentID string, uuids []uuid.UUID) ([]memory.Message, error) {
	return s.pgStore.GetMessagesByUUID(ctx, sessionID, agentID, "", uuids)
}

func (s *KnowledgeMemoryService) PutMessages(ctx context.Context, sessionID, agentID string, messages []memory.Message) ([]memory.Message, error) {
	return s.pgStore.PutMessages(ctx, sessionID, agentID, "", messages)
}

func (s *KnowledgeMemoryService) UpdateMessages(ctx context.Context, sessionID, agentID string, messages []memory.Message, includeContent bool) error {
	return s.pgStore.UpdateMessages(ctx, sessionID, agentID, "", messages, includeContent)
}

// DeleteMessages removes messages from the knowledge graph first and PostgreSQL second, so a graph
// failure leaves the messages in place and the call can be retried. Surviving messages that the graph
// no longer holds are indexed again; a failure there is logged, as for writes, and repaired by the
// next delete. Writes to the same session and agent run one at a time.
func (s *KnowledgeMemoryService) DeleteMessages(ctx context.Context, sessionID, agentID string, messageUUIDs []uuid.UUID) error {
	if len(messageUUIDs) == 0 {
		return nil
	}
	return s.withSessionLock(ctx, sessionID, agentID, func(ctx context.Context) error {
		if err := s.checkSessionOwner(ctx, sessionID); err != nil {
			return err
		}
		return s.deleteMessages(ctx, sessionID, agentID, messageUUIDs)
	})
}

// deleteMessages implements DeleteMessages. The caller must hold the session lock.
func (s *KnowledgeMemoryService) deleteMessages(ctx context.Context, sessionID, agentID string, messageUUIDs []uuid.UUID) error {
	messages, err := s.pgStore.GetMessages(ctx, sessionID, agentID, "", 0, uuid.Nil)
	if err != nil {
		return fmt.Errorf("failed to load session messages: %w", err)
	}

	removed, err := s.deleteFromKnowledgeGraph(ctx, sessionID, agentID, messageUUIDs)
	if err != nil {
		return err
	}

	if err := s.pgStore.DeleteMessages(ctx, sessionID, agentID, "", messageUUIDs); err != nil {
		// Nothing was deleted from PostgreSQL, so restore the graph data of every message.
		s.reindexMessages(ctx, sessionID, agentID, removed, messages)
		return err
	}

	s.reindexMessages(ctx, sessionID, agentID, removed, excludeMessages(messages, messageUUIDs))
	return nil
}

// excludeMessages returns the messages whose UUID is not in excluded, preserving order.
func excludeMessages(messages []memory.Message, excluded []uuid.UUID) []memory.Message {
	skip := make(map[uuid.UUID]struct{}, len(excluded))
	for _, id := range excluded {
		skip[id] = struct{}{}
	}
	var kept []memory.Message
	for _, msg := range messages {
		if _, found := skip[msg.UUID]; !found {
			kept = append(kept, msg)
		}
	}
	return kept
}

// deleteFromKnowledgeGraph removes graph data derived from messageUUIDs, and all of the agent's episodes
// stored without message UUIDs.
func (s *KnowledgeMemoryService) deleteFromKnowledgeGraph(ctx context.Context, sessionID, agentID string, messageUUIDs []uuid.UUID) (*KnowledgeDeleteResult, error) {
	if err := s.knowledgeClient.Initialize(ctx); err != nil {
		return nil, fmt.Errorf("failed to initialize knowledge client: %w", err)
	}

	req := KnowledgeDeleteRequest{
		GroupID:           tenant.NamespaceGroupID(ctx, sessionID),
		AgentID:           agentID,
		MessageUUIDs:      make([]string, len(messageUUIDs)),
		SourceDescription: episodeSourceDescription(sessionID, agentID),
	}
	for i, id := range messageUUIDs {
		req.MessageUUIDs[i] = id.String()
	}
	return s.knowledgeClient.DeleteMessages(ctx, req)
}

// reindexMessages adds the available messages that the graph no longer holds back to it.
func (s *KnowledgeMemoryService) reindexMessages(ctx context.Context, sessionID, agentID string, removed *KnowledgeDeleteResult, available []memory.Message) {
	episodes := episodesToRebuild(removed, available)
	for i, episode := range episodes {
		if ctx.Err() != nil {
			s.logger.Warn("Ran out of time to rebuild knowledge episodes; the next delete resumes",
				zap.String("session_id", sessionID),
				zap.Int("remaining", len(episodes)-i))
			return
		}
		if err := s.processIntoKnowledgeGraph(ctx, &memory.Memory{Messages: episode}, sessionID, agentID); err != nil {
			s.logger.Warn("Failed to rebuild knowledge episode after deletion",
				zap.String("session_id", sessionID),
				zap.Error(err))
		}
	}
}

// episodesToRebuild groups the available messages missing from the graph into episodes. Messages keep
// the grouping of their removed episode; a message with no known episode gets its own.
func episodesToRebuild(removed *KnowledgeDeleteResult, available []memory.Message) [][]memory.Message {
	missing := make(map[string]memory.Message, len(available))
	for _, msg := range available {
		missing[msg.UUID.String()] = msg
	}
	for _, id := range removed.IndexedMessageUUIDs {
		delete(missing, id)
	}

	var episodes [][]memory.Message
	for _, uuids := range removed.Episodes {
		var remaining []memory.Message
		for _, id := range uuids {
			if msg, found := missing[id]; found {
				remaining = append(remaining, msg)
				delete(missing, id)
			}
		}
		if len(remaining) > 0 {
			episodes = append(episodes, remaining)
		}
	}
	for _, msg := range available {
		if _, found := missing[msg.UUID.String()]; found {
			episodes = append(episodes, []memory.Message{msg})
		}
	}
	return episodes
}

// Fact methods - not implemented for now (Knowledge handles knowledge graph)
func (s *KnowledgeMemoryService) GetFacts(ctx context.Context, agentID string, limit int, opts ...memory.FilterOption) ([]memory.Fact, error) {
	return s.pgStore.GetFacts(ctx, "", agentID, limit, opts...)
}

func (s *KnowledgeMemoryService) PutFact(ctx context.Context, fact *memory.Fact) error {
	return fmt.Errorf("PutFact not implemented - use PutMemory with Knowledge")
}

func (s *KnowledgeMemoryService) UpdateFact(ctx context.Context, fact *memory.Fact) error {
	return fmt.Errorf("UpdateFact not implemented - use PutMemory with Knowledge")
}

func (s *KnowledgeMemoryService) DeleteFact(ctx context.Context, factUUID uuid.UUID) error {
	return fmt.Errorf("DeleteFact not implemented - Knowledge manages knowledge graph")
}

func (s *KnowledgeMemoryService) PurgeDeleted(ctx context.Context, spaceID string) error {
	return fmt.Errorf("PurgeDeleted not implemented - Knowledge manages knowledge graph")
}

// Utility methods
func (s *KnowledgeMemoryService) runMigrations(ctx context.Context) error {
	// Only run basic PostgreSQL migrations using memory package
	err := memory.CreateTables(ctx, s.db)
	if err != nil {
		return fmt.Errorf("failed to create tables: %w", err)
	}

	err = memory.CreateIndexes(ctx, s.db)
	if err != nil {
		return fmt.Errorf("failed to create indexes: %w", err)
	}

	s.logger.Info("PostgreSQL migrations completed")
	return nil
}

// DefaultKnowledgeMemoryServiceConfig returns default configuration
func DefaultKnowledgeMemoryServiceConfig() *KnowledgeMemoryServiceConfig {
	return &KnowledgeMemoryServiceConfig{
		DatabaseURL:          "postgres://localhost:5432/aionis?sslmode=disable",
		MaxConnections:       10,
		EnableMigrations:     true,
		Neo4jURI:             "bolt://localhost:7687",
		Neo4jUser:            "neo4j",
		Neo4jPassword:        "password",
		PythonPath:           ".venv/bin/python",
		KnowledgeServicePath: "internal/knowledge/python/knowledge_service.py",
		EmbeddingConfig: numa.EmbeddingServiceConfig{
			Provider:  "local",
			Dimension: 384,
			Model:     "all-MiniLM-L6-v2",
		},
		TokenCounterType: "simple",
	}
}

// GetDB returns the database connection for orchestrator
func (s *KnowledgeMemoryService) GetDB() *bun.DB {
	return s.db
}

// Week 3: Conflict detection and resolution methods
// These methods are required by knowledge handlers but missing from KnowledgeMemoryService

// DetectVersionConflict detects version conflicts for sequential agent operations
func (s *KnowledgeMemoryService) DetectVersionConflict(
	ctx context.Context,
	resourceID string,
	expectedVersion int,
	agentID string,
	userID string,
) (*numa.ConflictDetection, error) {
	s.logger.Info("DEBUG: Starting conflict detection",
		zap.String("resource_id", resourceID),
		zap.String("agent_id", agentID),
		zap.String("user_id", userID),
		zap.Int("expected_version", expectedVersion))

	// Get current version from database
	currentVersion, lastModifiedBy, err := s.getCurrentResourceVersion(ctx, resourceID, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to get current resource version: %w", err)
	}

	s.logger.Info("DEBUG: Comparing versions for conflict detection",
		zap.Int("expected_version", expectedVersion),
		zap.Int("current_version", currentVersion),
		zap.Bool("conflict_detected", expectedVersion != currentVersion))

	// Check for conflict
	if expectedVersion != currentVersion {
		conflictID := uuid.New().String()
		conflict := &numa.ConflictDetection{
			ConflictID:       conflictID,
			UserID:           userID,
			ResourceID:       resourceID,
			ExpectedVersion:  expectedVersion,
			ActualVersion:    currentVersion,
			ConflictingAgent: agentID,
			LastModifiedBy:   lastModifiedBy,
			DetectedAt:       time.Now(),
			Status:           "detected",
		}

		s.logger.Warn("Version conflict detected",
			zap.String("conflict_id", conflictID),
			zap.String("resource_id", resourceID),
			zap.Int("expected_version", expectedVersion),
			zap.Int("actual_version", currentVersion),
			zap.String("agent_id", agentID))

		return conflict, nil
	}

	s.logger.Info("DEBUG: No conflict detected - versions match")
	return nil, nil // No conflict
}

// ResolveConflict resolves conflicts using specified strategy
func (s *KnowledgeMemoryService) ResolveConflict(
	ctx context.Context,
	conflict numa.ConflictDetection,
	strategy string,
	resolvedBy string,
) (numa.ConflictResolution, error) {
	resolution := numa.ConflictResolution{
		ConflictID:           conflict.ConflictID,
		ResolutionType:       "auto",
		Strategy:             strategy,
		ResolvedBy:           resolvedBy,
		ResolvedAt:           time.Now(),
		ResolutionData:       make(map[string]interface{}),
		RequiresManualAction: false,
	}

	// Implement resolution strategies
	switch strategy {
	case "last_writer_wins":
		// Accept the newer version, increment for next write
		resolution.ResolutionData["outcome"] = "accepted_newer_version"
		resolution.RequiresManualAction = false
	case "retry":
		// Suggest agent retry with current version
		resolution.ResolutionData["suggested_action"] = "retry_with_current_version"
		resolution.ResolutionData["current_version"] = conflict.ActualVersion
		resolution.RequiresManualAction = true
	default:
		resolution.Strategy = "manual"
		resolution.RequiresManualAction = true
		resolution.ResolutionData["reason"] = "unknown_strategy"
	}

	s.logger.Info("Resolved conflict",
		zap.String("conflict_id", conflict.ConflictID),
		zap.String("strategy", strategy),
		zap.String("resolved_by", resolvedBy),
		zap.Bool("requires_manual_action", resolution.RequiresManualAction))

	return resolution, nil
}

// PutMemoryWithVersionCheck stores memory with version conflict detection
func (s *KnowledgeMemoryService) PutMemoryWithVersionCheck(
	ctx context.Context,
	sessionID, agentID string,
	memory *memory.Memory,
	expectedVersion int,
) (*numa.ConflictDetection, error) {
	// Get userID from session for conflict detection
	userID, err := s.getUserIDFromSession(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user ID for session: %w", err)
	}

	// Check for version conflicts first
	conflict, err := s.DetectVersionConflict(ctx, sessionID, expectedVersion, agentID, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to detect version conflict: %w", err)
	}

	if conflict != nil {
		// Return conflict for agent to handle
		return conflict, nil
	}

	// No conflict, proceed with normal storage
	err = s.PutMemory(ctx, sessionID, agentID, memory, false)
	if err != nil {
		return nil, fmt.Errorf("failed to store memory: %w", err)
	}

	// Update version
	err = s.incrementResourceVersion(ctx, sessionID, userID, agentID)
	if err != nil {
		s.logger.Error("Failed to increment resource version",
			zap.String("session_id", sessionID),
			zap.String("agent_id", agentID),
			zap.Error(err))
		// Don't fail the operation for version tracking issues
	}

	return nil, nil
}

// getUserIDFromSession gets the userID associated with a session
func (s *KnowledgeMemoryService) getUserIDFromSession(ctx context.Context, sessionID string) (string, error) {
	var session memory.SessionSchema
	err := s.db.NewSelect().
		Model(&session).
		Where("project_id = ?", tenant.ProjectUUIDFromContext(ctx)).
		Where("session_id = ?", sessionID).
		Where("deleted_at IS NULL").
		Scan(ctx)

	if err != nil {
		return "", fmt.Errorf("failed to get session: %w", err)
	}

	return session.UserID, nil
}

// getCurrentResourceVersion gets the current version of a resource from PostgreSQL
func (s *KnowledgeMemoryService) getCurrentResourceVersion(ctx context.Context, resourceID, userID string) (int, string, error) {
	// Use memory package SessionSchema - without metadata since it's removed
	var session memory.SessionSchema

	s.logger.Info("DEBUG: Getting current resource version",
		zap.String("resource_id", resourceID),
		zap.String("user_id", userID))

	err := s.db.NewSelect().
		Model(&session).
		Where("project_id = ?", tenant.ProjectUUIDFromContext(ctx)).
		Where("session_id = ? AND user_id = ?", resourceID, userID).
		Where("deleted_at IS NULL").
		Scan(ctx)

	if err != nil {
		s.logger.Info("DEBUG: No session found in database - starting with version 0",
			zap.String("resource_id", resourceID),
			zap.String("user_id", userID),
			zap.Error(err))
		// Resource doesn't exist yet, start with version 0
		return 0, "", nil
	}

	// Since Metadata field is removed, use simple version tracking
	version := 1 // default version
	lastModifiedBy := ""

	s.logger.Info("DEBUG: Found current resource version",
		zap.String("resource_id", resourceID),
		zap.String("user_id", userID),
		zap.Int("version", version),
		zap.String("last_modified_by", lastModifiedBy))

	return version, lastModifiedBy, nil
}

// incrementResourceVersion increments the version of a resource
func (s *KnowledgeMemoryService) incrementResourceVersion(ctx context.Context, resourceID, userID, agentID string) error {
	// Get current version from database
	currentVersion, _, err := s.getCurrentResourceVersion(ctx, resourceID, userID)
	if err != nil {
		return err
	}

	newVersion := currentVersion + 1

	s.logger.Info("DEBUG: Incrementing resource version",
		zap.String("resource_id", resourceID),
		zap.String("user_id", userID),
		zap.Int("current_version", currentVersion),
		zap.Int("new_version", newVersion),
		zap.String("agent_id", agentID))

	// Since Metadata field is removed, just update the updated_at timestamp
	result, err := s.db.NewUpdate().
		Model((*memory.SessionSchema)(nil)).
		Set("updated_at = ?", time.Now()).
		Where("project_id = ?", tenant.ProjectUUIDFromContext(ctx)).
		Where("session_id = ? AND user_id = ?", resourceID, userID).
		Where("deleted_at IS NULL").
		Exec(ctx)

	if err != nil {
		return fmt.Errorf("failed to update session version: %w", err)
	}

	// Check if any rows were affected
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	// If no rows were updated, create a new session record
	if rowsAffected == 0 {
		s.logger.Info("DEBUG: Creating new session record for version tracking",
			zap.String("resource_id", resourceID),
			zap.String("user_id", userID))

		// Create basic session schema without removed fields
		sessionSchema := memory.SessionSchema{
			SessionID:     resourceID,
			UserID:        userID,
			SessionTypeID: "knowledge",
			BaseSchema: memory.BaseSchema{
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			},
		}

		_, err = s.db.NewInsert().
			Model(&sessionSchema).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("failed to create session record: %w", err)
		}
	}

	return nil
}

// SearchKnowledge searches through the knowledge graph
func (s *KnowledgeMemoryService) SearchKnowledge(ctx context.Context, query *memory.MemorySearchQuery) (*memory.MemorySearchResult, error) {
	// Use the memory service for search, removing SpaceID references
	searchRequest := &memory.MemorySearchQuery{
		Text:     query.Text,
		AgentID:  query.AgentID,
		Limit:    query.Limit,
		MinScore: query.MinScore,
	}

	return s.SearchMemory(ctx, searchRequest)
}

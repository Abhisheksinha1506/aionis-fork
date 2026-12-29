package controlplane

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Store defines control-plane operations for organizations, projects, and API keys.
type Store interface {
	CreateOrganizationWithDefaultProject(ctx context.Context, name, ownerEmail, planTier string) (*SignupResult, error)
	ResolveAPIKey(ctx context.Context, rawKey string) (*ResolvedKey, error)
	CreateProjectAPIKey(ctx context.Context, projectID, name string, scopes []string, agentID string) (*APIKeyWithSecret, error)
	RevokeProjectAPIKey(ctx context.Context, projectID, keyID string) error
	SetProjectSettings(ctx context.Context, projectID, openAIKey, embeddingModel, encryptionSecret string) (*ProjectSettings, error)
	GetProjectSettings(ctx context.Context, projectID, encryptionSecret string) (*ProjectSettings, error)
}

// PostgresStore implements Store using PostgreSQL via Bun.
type PostgresStore struct {
	db *bun.DB
}

// NewPostgresStore creates a new control-plane Postgres store.
func NewPostgresStore(db *bun.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

var slugSanitizer = regexp.MustCompile(`[^a-z0-9-]+`)

func makeSlug(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, " ", "-")
	s = slugSanitizer.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "org"
	}
	return fmt.Sprintf("%s-%s", s, uuid.NewString()[:8])
}

// CreateOrganizationWithDefaultProject creates an organization, its default project, and an initial API key.
func (s *PostgresStore) CreateOrganizationWithDefaultProject(ctx context.Context, name, ownerEmail, planTier string) (*SignupResult, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("organization name is required")
	}
	if planTier == "" {
		planTier = PlanFree
	}
	planTier = strings.ToLower(strings.TrimSpace(planTier))
	if !IsValidPlanTier(planTier) {
		return nil, fmt.Errorf("invalid plan_tier %q", planTier)
	}

	rawKey, keyPrefix, keyHash, err := GenerateAPIKey()
	if err != nil {
		return nil, err
	}

	var emailPtr *string
	if trimmedEmail := strings.TrimSpace(ownerEmail); trimmedEmail != "" {
		emailPtr = &trimmedEmail
	}

	now := time.Now().UTC()
	org := &Organization{
		ID:         uuid.New(),
		Name:       strings.TrimSpace(name),
		Slug:       makeSlug(name),
		OwnerEmail: emailPtr,
		PlanTier:   planTier,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	proj := &Project{
		ID:        uuid.New(),
		OrgID:     org.ID,
		Name:      "Default Project",
		Slug:      "default",
		CreatedAt: now,
		UpdatedAt: now,
	}
	apiKey := &ProjectAPIKey{
		ID:        uuid.New(),
		ProjectID: proj.ID,
		KeyPrefix: keyPrefix,
		KeyHash:   keyHash,
		Name:      "Default API Key",
		Scopes:    []string{ScopeSessionRW, ScopeClusterAdmin},
		CreatedAt: now,
	}

	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(org).Exec(ctx); err != nil {
			return fmt.Errorf("failed to create organization: %w", err)
		}
		if _, err := tx.NewInsert().Model(proj).Exec(ctx); err != nil {
			return fmt.Errorf("failed to create default project: %w", err)
		}
		if _, err := tx.NewInsert().Model(apiKey).Exec(ctx); err != nil {
			return fmt.Errorf("failed to create project API key: %w", err)
		}
		return createDefaultSessionType(ctx, tx, proj.ID)
	})
	if err != nil {
		return nil, err
	}

	return &SignupResult{
		Organization: org,
		Project:      proj,
		APIKey: &APIKeyWithSecret{
			Key:    apiKey,
			RawKey: rawKey,
		},
	}, nil
}

// createDefaultSessionType gives a new project the same "default" agent group and session type that
// database_setup.sql creates for the default project.
func createDefaultSessionType(ctx context.Context, tx bun.Tx, projectID uuid.UUID) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO agent_groups (id, project_id, name, agent_ids, description)
		VALUES ('default', ?, 'Default Agent Group', '[]'::jsonb, 'Default agent group for system initialization')
	`, projectID); err != nil {
		return fmt.Errorf("failed to create default agent group: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO session_types (id, project_id, name, agent_group_ids, description)
		VALUES ('default', ?, 'Default Session Type', '["default"]'::jsonb, 'Default session type for system initialization')
	`, projectID); err != nil {
		return fmt.Errorf("failed to create default session type: %w", err)
	}
	return nil
}

// ResolveAPIKey hashes rawKey with SHA-256, verifies it is active, updates last_used_at asynchronously, and returns tenant context.
func (s *PostgresStore) ResolveAPIKey(ctx context.Context, rawKey string) (*ResolvedKey, error) {
	trimmed := strings.TrimSpace(rawKey)
	if !HasSupportedAPIKeyPrefix(trimmed) {
		return nil, fmt.Errorf("invalid API key format")
	}

	keyHash := HashAPIKey(trimmed)

	var row struct {
		KeyID     uuid.UUID `bun:"key_id"`
		ProjectID uuid.UUID `bun:"project_id"`
		OrgID     uuid.UUID `bun:"org_id"`
		PlanTier  string    `bun:"plan_tier"`
		Scopes    []string  `bun:"scopes,type:jsonb"`
		AgentID   string    `bun:"agent_id"`
	}

	err := s.db.NewSelect().
		TableExpr("project_api_keys AS pak").
		ColumnExpr("pak.id AS key_id, pak.project_id AS project_id, p.org_id AS org_id, o.plan_tier AS plan_tier, pak.scopes AS scopes, COALESCE(pak.agent_id, '') AS agent_id").
		Join("JOIN projects AS p ON p.id = pak.project_id").
		Join("JOIN organizations AS o ON o.id = p.org_id").
		Where("pak.key_hash = ?", keyHash).
		Where("pak.revoked_at IS NULL").
		Scan(ctx, &row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("invalid or revoked API key")
		}
		return nil, fmt.Errorf("failed to resolve API key: %w", err)
	}

	// Non-blocking update of last_used_at
	keyID := row.KeyID
	go func() {
		updateCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = s.db.NewUpdate().
			Model((*ProjectAPIKey)(nil)).
			Set("last_used_at = ?", time.Now().UTC()).
			Where("id = ?", keyID).
			Exec(updateCtx)
	}()

	return &ResolvedKey{
		KeyID:     row.KeyID.String(),
		OrgID:     row.OrgID.String(),
		ProjectID: row.ProjectID.String(),
		PlanTier:  row.PlanTier,
		Scopes:    row.Scopes,
		AgentID:   row.AgentID,
	}, nil
}

// CreateProjectAPIKey generates and persists a new API key for an existing project. A non-empty agentID
// limits the key to that agent.
func (s *PostgresStore) CreateProjectAPIKey(ctx context.Context, projectID, name string, scopes []string, agentID string) (*APIKeyWithSecret, error) {
	projUUID, err := uuid.Parse(strings.TrimSpace(projectID))
	if err != nil {
		return nil, fmt.Errorf("invalid project_id: %w", err)
	}
	if strings.TrimSpace(name) == "" {
		name = "API Key"
	}
	if len(scopes) == 0 {
		scopes = []string{ScopeSessionRW}
	}
	if err := ValidateScopes(scopes); err != nil {
		return nil, err
	}
	if err := ValidateAgentBinding(agentID, scopes); err != nil {
		return nil, err
	}

	rawKey, keyPrefix, keyHash, err := GenerateAPIKey()
	if err != nil {
		return nil, err
	}

	apiKey := &ProjectAPIKey{
		ID:        uuid.New(),
		ProjectID: projUUID,
		KeyPrefix: keyPrefix,
		KeyHash:   keyHash,
		Name:      strings.TrimSpace(name),
		Scopes:    scopes,
		AgentID:   agentID,
		CreatedAt: time.Now().UTC(),
	}

	if _, err := s.db.NewInsert().Model(apiKey).Exec(ctx); err != nil {
		return nil, fmt.Errorf("failed to create project API key: %w", err)
	}

	return &APIKeyWithSecret{
		Key:    apiKey,
		RawKey: rawKey,
	}, nil
}

// RevokeProjectAPIKey revokes an active API key scoped to projectID.
func (s *PostgresStore) RevokeProjectAPIKey(ctx context.Context, projectID, keyID string) error {
	projUUID, err := uuid.Parse(strings.TrimSpace(projectID))
	if err != nil {
		return fmt.Errorf("invalid project_id: %w", err)
	}
	keyUUID, err := uuid.Parse(strings.TrimSpace(keyID))
	if err != nil {
		return fmt.Errorf("invalid key_id: %w", err)
	}

	res, err := s.db.NewUpdate().
		Model((*ProjectAPIKey)(nil)).
		Set("revoked_at = ?", time.Now().UTC()).
		Where("id = ? AND project_id = ? AND revoked_at IS NULL", keyUUID, projUUID).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to revoke API key: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to check rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("API key %s not found or already revoked", keyID)
	}
	return nil
}

// SetProjectSettings encrypts and stores BYOK OpenAI key and embedding model for projectID.
func (s *PostgresStore) SetProjectSettings(ctx context.Context, projectID, openAIKey, embeddingModel, encryptionSecret string) (*ProjectSettings, error) {
	projUUID, err := uuid.Parse(strings.TrimSpace(projectID))
	if err != nil {
		return nil, fmt.Errorf("invalid project_id: %w", err)
	}

	var encryptedPtr *string
	hasKey := false
	if trimmedKey := strings.TrimSpace(openAIKey); trimmedKey != "" {
		aesKey, err := DeriveAES256Key(encryptionSecret)
		if err != nil {
			return nil, fmt.Errorf("cannot encrypt OpenAI key: %w", err)
		}
		enc, err := EncryptSecret(trimmedKey, aesKey)
		if err != nil {
			return nil, err
		}
		encryptedPtr = &enc
		hasKey = true
	}

	var modelPtr *string
	if trimmedModel := strings.TrimSpace(embeddingModel); trimmedModel != "" {
		modelPtr = &trimmedModel
	}

	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO project_settings (project_id, openai_api_key_encrypted, embedding_model, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET
			openai_api_key_encrypted = COALESCE(EXCLUDED.openai_api_key_encrypted, project_settings.openai_api_key_encrypted),
			embedding_model = COALESCE(EXCLUDED.embedding_model, project_settings.embedding_model),
			updated_at = EXCLUDED.updated_at
	`, projUUID, encryptedPtr, modelPtr, now)
	if err != nil {
		return nil, fmt.Errorf("failed to save project settings: %w", err)
	}

	return &ProjectSettings{
		ProjectID:      projUUID.String(),
		HasOpenAIKey:   hasKey,
		EmbeddingModel: strings.TrimSpace(embeddingModel),
		UpdatedAt:      now,
	}, nil
}

// GetProjectSettings retrieves masked settings (and optionally decrypts the OpenAI key for internal use).
func (s *PostgresStore) GetProjectSettings(ctx context.Context, projectID, encryptionSecret string) (*ProjectSettings, error) {
	projUUID, err := uuid.Parse(strings.TrimSpace(projectID))
	if err != nil {
		return nil, fmt.Errorf("invalid project_id: %w", err)
	}

	var row struct {
		EncryptedKey   *string   `bun:"openai_api_key_encrypted"`
		EmbeddingModel *string   `bun:"embedding_model"`
		UpdatedAt      time.Time `bun:"updated_at"`
	}

	err = s.db.NewSelect().
		TableExpr("project_settings").
		Column("openai_api_key_encrypted", "embedding_model", "updated_at").
		Where("project_id = ?", projUUID).
		Scan(ctx, &row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return &ProjectSettings{ProjectID: projUUID.String(), HasOpenAIKey: false}, nil
		}
		return nil, fmt.Errorf("failed to load project settings: %w", err)
	}

	out := &ProjectSettings{
		ProjectID: projUUID.String(),
		UpdatedAt: row.UpdatedAt,
	}
	if row.EmbeddingModel != nil {
		out.EmbeddingModel = *row.EmbeddingModel
	}
	if row.EncryptedKey != nil && *row.EncryptedKey != "" {
		out.HasOpenAIKey = true
		if strings.TrimSpace(encryptionSecret) != "" {
			if aesKey, err := DeriveAES256Key(encryptionSecret); err == nil {
				if plain, err := DecryptSecret(*row.EncryptedKey, aesKey); err == nil {
					out.DecryptedOpenAIKey = plain
				}
			}
		}
	}
	return out, nil
}

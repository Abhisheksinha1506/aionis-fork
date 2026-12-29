package sessions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/aionis-ai/aionis/internal/tenant"
	"github.com/aionis-ai/aionis/internal/zerrors"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// PostgresStore implements SessionStore interface with PostgreSQL storage
type PostgresStore struct {
	db *bun.DB
}

// NewPostgresStore creates a new PostgreSQL store
func NewPostgresStore(db *bun.DB) *PostgresStore {
	return &PostgresStore{
		db: db,
	}
}

// SessionSchema represents the sessions table schema
type SessionSchema struct {
	bun.BaseModel `bun:"table:sessions,alias:s"`

	UUID          string     `bun:"uuid,pk,type:uuid,default:gen_random_uuid()" json:"uuid"`
	ProjectID     string     `bun:"project_id,notnull,type:uuid,default:'00000000-0000-0000-0000-000000000001'" json:"project_id"`
	SessionID     string     `bun:"session_id,notnull" json:"session_id"`
	UserID        string     `bun:"user_id,notnull" json:"user_id"`
	SessionName   *string    `bun:"session_name,nullzero" json:"session_name,omitempty"`
	SessionTypeID string     `bun:"session_type_id,notnull" json:"session_type_id"`
	CreatedAt     time.Time  `bun:"created_at,nullzero,notnull,default:current_timestamp" json:"created_at"`
	UpdatedAt     time.Time  `bun:"updated_at,nullzero,notnull,default:current_timestamp" json:"updated_at"`
	DeletedAt     *time.Time `bun:"deleted_at,soft_delete,nullzero" json:"deleted_at,omitempty"`
}

// CreateSession creates a new session. It returns an ErrConflict error if messages are still stored under the
// session ID, because the new session would expose them. Versions that deleted sessions without their content
// left such messages behind.
func (s *PostgresStore) CreateSession(ctx context.Context, session *Session) error {
	hasMessages, err := s.db.NewSelect().
		Table("messages").
		Where("project_id = ? AND session_id = ?", tenant.ProjectIDFromContext(ctx), session.SessionID).
		Where("deleted_at IS NULL").
		Exists(ctx)
	if err != nil {
		return fmt.Errorf("failed to check stored messages: %w", err)
	}
	if hasMessages {
		return zerrors.NewConflictError(fmt.Sprintf("messages of an earlier session with id %s are still stored; delete that session first", session.SessionID))
	}

	schema := &SessionSchema{
		UUID:          session.UUID.String(),
		ProjectID:     tenant.ProjectIDFromContext(ctx),
		SessionID:     session.SessionID,
		UserID:        session.UserID,
		SessionName:   session.SessionName,
		SessionTypeID: session.SessionTypeID,
		CreatedAt:     session.CreatedAt,
		UpdatedAt:     session.UpdatedAt,
	}

	_, err = s.db.NewInsert().
		Model(schema).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to create session: %w", err)
	}

	return nil
}

// DeleteSession soft-deletes a session by setting deleted_at timestamp
func (s *PostgresStore) DeleteSession(ctx context.Context, sessionID string) error {
	now := time.Now()
	projectID := tenant.ProjectIDFromContext(ctx)

	result, err := s.db.NewUpdate().
		Model((*SessionSchema)(nil)).
		Where("project_id = ?", projectID).
		Where("session_id = ?", sessionID).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", now).
		Set("updated_at = ?", now).
		Exec(ctx)

	if err != nil {
		return fmt.Errorf("failed to delete session: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("session with id %s not found or already deleted", sessionID)
	}

	return nil
}

// GetSession retrieves a session by ID (active sessions only)
func (s *PostgresStore) GetSession(ctx context.Context, sessionID string) (*Session, error) {
	projectID := tenant.ProjectIDFromContext(ctx)
	var schema SessionSchema
	err := s.db.NewSelect().
		Model(&schema).
		Where("project_id = ?", projectID).
		Where("session_id = ?", sessionID).
		Where("deleted_at IS NULL").
		Scan(ctx)

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("session with id %s not found or deleted", sessionID)
		}
		return nil, fmt.Errorf("failed to get session: %w", err)
	}

	return schemaToSession(schema), nil
}

// ListUserSessionIDs returns the IDs of the user's active sessions
func (s *PostgresStore) ListUserSessionIDs(ctx context.Context, userID string) ([]string, error) {
	var sessionIDs []string
	err := s.db.NewSelect().
		Model((*SessionSchema)(nil)).
		Column("session_id").
		Where("project_id = ?", tenant.ProjectIDFromContext(ctx)).
		Where("user_id = ?", userID).
		Where("deleted_at IS NULL").
		Scan(ctx, &sessionIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to list sessions of user: %w", err)
	}
	return sessionIDs, nil
}

// schemaToSession converts database schema to session model
func schemaToSession(schema SessionSchema) *Session {
	uuid, _ := uuid.Parse(schema.UUID)
	return &Session{
		UUID:          uuid,
		SessionID:     schema.SessionID,
		UserID:        schema.UserID,
		SessionName:   schema.SessionName,
		SessionTypeID: schema.SessionTypeID,
		CreatedAt:     schema.CreatedAt,
		UpdatedAt:     schema.UpdatedAt,
	}
}

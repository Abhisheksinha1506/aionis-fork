package controlplane

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const (
	APIKeyPrefix       = "aionis_live_"
	LegacyAPIKeyPrefix = "aionis_live_"
)

// HasSupportedAPIKeyPrefix reports whether rawKey starts with aionis_live_ or legacy aionis_live_.
func HasSupportedAPIKeyPrefix(rawKey string) bool {
	trimmed := strings.TrimSpace(rawKey)
	return strings.HasPrefix(trimmed, APIKeyPrefix) || strings.HasPrefix(trimmed, LegacyAPIKeyPrefix)
}

// PlanTier values supported by the control plane.
const (
	PlanOSS        = "oss"
	PlanFree       = "free"
	PlanPro        = "pro"
	PlanEnterprise = "enterprise"
)

// Scopes an API key can hold.
const (
	ScopeSessionRW    = "session:rw"    // Read and write session memory and knowledge
	ScopeClusterAdmin = "cluster:admin" // Manage users, agents, sessions, keys, settings and billing
)

// ValidateScopes returns an error naming the first unsupported scope.
func ValidateScopes(scopes []string) error {
	for _, scope := range scopes {
		if scope != ScopeSessionRW && scope != ScopeClusterAdmin {
			return fmt.Errorf("unsupported scope %q: use %q or %q", scope, ScopeSessionRW, ScopeClusterAdmin)
		}
	}
	return nil
}

// maxAgentIDLength is the size of the agent_id column.
const maxAgentIDLength = 255

// ValidateAgentBinding returns an error if a key with these scopes cannot be bound to agentID. An empty
// agentID means the key is not bound. An admin key cannot be bound, because it could create an unbound key.
func ValidateAgentBinding(agentID string, scopes []string) error {
	if agentID == "" {
		return nil
	}
	if len(agentID) > maxAgentIDLength {
		return fmt.Errorf("agent_id is too long (max %d bytes)", maxAgentIDLength)
	}
	if slices.Contains(scopes, ScopeClusterAdmin) {
		return fmt.Errorf("a key with agent_id cannot have the %q scope", ScopeClusterAdmin)
	}
	return nil
}

// Organization represents a tenant organization.
type Organization struct {
	bun.BaseModel `bun:"table:organizations,alias:o"`

	ID         uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()" json:"id"`
	Name       string    `bun:"name,notnull" json:"name"`
	Slug       string    `bun:"slug,notnull,unique" json:"slug"`
	OwnerEmail *string   `bun:"owner_email" json:"owner_email,omitempty"`
	PlanTier   string    `bun:"plan_tier,notnull,default:'oss'" json:"plan_tier"`
	CreatedAt  time.Time `bun:"created_at,nullzero,notnull,default:current_timestamp" json:"created_at"`
	UpdatedAt  time.Time `bun:"updated_at,nullzero,notnull,default:current_timestamp" json:"updated_at"`
}

// Project represents an isolated tenant project belonging to an organization.
type Project struct {
	bun.BaseModel `bun:"table:projects,alias:p"`

	ID        uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()" json:"id"`
	OrgID     uuid.UUID `bun:"org_id,notnull,type:uuid" json:"org_id"`
	Name      string    `bun:"name,notnull" json:"name"`
	Slug      string    `bun:"slug,notnull" json:"slug"`
	CreatedAt time.Time `bun:"created_at,nullzero,notnull,default:current_timestamp" json:"created_at"`
	UpdatedAt time.Time `bun:"updated_at,nullzero,notnull,default:current_timestamp" json:"updated_at"`
}

// ProjectAPIKey represents a hashed per-project API key.
type ProjectAPIKey struct {
	bun.BaseModel `bun:"table:project_api_keys,alias:pak"`

	ID         uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()" json:"id"`
	ProjectID  uuid.UUID  `bun:"project_id,notnull,type:uuid" json:"project_id"`
	KeyPrefix  string     `bun:"key_prefix,notnull" json:"key_prefix"`
	KeyHash    string     `bun:"key_hash,notnull,unique" json:"-"`
	Name       string     `bun:"name,notnull" json:"name"`
	Scopes     []string   `bun:"scopes,type:jsonb,notnull" json:"scopes"`
	AgentID    string     `bun:"agent_id,nullzero" json:"agent_id,omitempty"`
	LastUsedAt *time.Time `bun:"last_used_at" json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `bun:"revoked_at" json:"revoked_at,omitempty"`
	CreatedAt  time.Time  `bun:"created_at,nullzero,notnull,default:current_timestamp" json:"created_at"`
}

// ResolvedKey holds the tenant identity resolved from a raw aionis_live_... API key.
type ResolvedKey struct {
	KeyID     string   `json:"key_id"`
	OrgID     string   `json:"org_id"`
	ProjectID string   `json:"project_id"`
	PlanTier  string   `json:"plan_tier"`
	Scopes    []string `json:"scopes"`
	AgentID   string   `json:"agent_id,omitempty"` // the only agent the key may act as; empty allows every agent
}

// APIKeyWithSecret is returned once upon key creation.
type APIKeyWithSecret struct {
	Key    *ProjectAPIKey `json:"key"`
	RawKey string         `json:"api_key"`
}

// SignupResult is returned upon creating a new organization + default project + API key.
type SignupResult struct {
	Organization *Organization     `json:"organization"`
	Project      *Project          `json:"project"`
	APIKey       *APIKeyWithSecret `json:"api_key"`
}

// ProjectSettings holds BYOK embedding configuration for a project.
// DecryptedOpenAIKey is never serialized to JSON.
type ProjectSettings struct {
	ProjectID          string    `json:"project_id"`
	HasOpenAIKey       bool      `json:"has_openai_key"`
	EmbeddingModel     string    `json:"embedding_model,omitempty"`
	UpdatedAt          time.Time `json:"updated_at,omitempty"`
	DecryptedOpenAIKey string    `json:"-"`
}

// GenerateAPIKey generates a high-entropy aionis_live_<hex> key, its prefix, and its SHA-256 hash.
func GenerateAPIKey() (rawKey string, prefix string, hash string, err error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", fmt.Errorf("failed to generate random API key: %w", err)
	}
	rawKey = APIKeyPrefix + hex.EncodeToString(buf)
	prefix = rawKey[:20] // "aionis_live_" (12) + 8 hex chars
	hash = HashAPIKey(rawKey)
	return rawKey, prefix, hash, nil
}

// HashAPIKey computes the hex-encoded SHA-256 hash of a raw API key.
func HashAPIKey(rawKey string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawKey)))
	return hex.EncodeToString(sum[:])
}

// IsValidPlanTier validates supported plan tiers.
func IsValidPlanTier(planTier string) bool {
	switch strings.ToLower(strings.TrimSpace(planTier)) {
	case PlanOSS, PlanFree, PlanPro, PlanEnterprise:
		return true
	default:
		return false
	}
}

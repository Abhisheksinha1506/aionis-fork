package tenant

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// DefaultProjectID is the default OSS single-tenant project UUID.
const DefaultProjectID = "00000000-0000-0000-0000-000000000001"

// DefaultOrgID is the default OSS single-tenant organization UUID.
const DefaultOrgID = "00000000-0000-0000-0000-000000000001"

// GinContextProjectKey is the key used to store project_id in gin.Context.
const GinContextProjectKey = "aionis_project_id"

type contextKey struct{}
type openAIKeyContextKey struct{}

// WithOpenAIKey stores a per-request BYOK OpenAI API key in ctx.
func WithOpenAIKey(ctx context.Context, key string) context.Context {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, openAIKeyContextKey{}, trimmed)
}

// OpenAIKeyFromContext retrieves the BYOK OpenAI API key from ctx, or "".
func OpenAIKeyFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(openAIKeyContextKey{}).(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

// WithProjectID returns a new context carrying the given projectID.
// If projectID is empty or whitespace, DefaultProjectID is stored.
func WithProjectID(ctx context.Context, projectID string) context.Context {
	trimmed := strings.TrimSpace(projectID)
	if trimmed == "" {
		trimmed = DefaultProjectID
	}
	return context.WithValue(ctx, contextKey{}, trimmed)
}

// ProjectIDFromContext extracts the project_id from ctx, falling back to DefaultProjectID.
func ProjectIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return DefaultProjectID
	}
	if v, ok := ctx.Value(contextKey{}).(string); ok {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return DefaultProjectID
}

// ProjectUUIDFromContext returns the parsed UUID for ProjectIDFromContext(ctx).
func ProjectUUIDFromContext(ctx context.Context) uuid.UUID {
	id, err := uuid.Parse(ProjectIDFromContext(ctx))
	if err != nil {
		return uuid.MustParse(DefaultProjectID)
	}
	return id
}

// NamespaceGroupID prefixes a Neo4j group/session/agent identifier with the tenant project_id.
func NamespaceGroupID(ctx context.Context, scopeID string) string {
	return NamespaceGroupIDWithProject(ProjectIDFromContext(ctx), scopeID)
}

// NamespaceGroupIDWithProject prefixes scopeID with projectID as "<project_id>:<scope_id>".
func NamespaceGroupIDWithProject(projectID, scopeID string) string {
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		pid = DefaultProjectID
	}
	sid := strings.TrimSpace(scopeID)
	prefix := pid + ":"
	if strings.HasPrefix(sid, prefix) {
		return sid
	}
	return fmt.Sprintf("%s:%s", pid, sid)
}

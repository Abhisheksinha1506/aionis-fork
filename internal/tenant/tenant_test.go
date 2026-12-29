package tenant

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProjectIDContextAndNamespacing(t *testing.T) {
	// Unset context falls back to DefaultProjectID
	assert.Equal(t, DefaultProjectID, ProjectIDFromContext(context.Background()))
	assert.Equal(t, DefaultProjectID, ProjectIDFromContext(nil))

	// Empty projectID falls back to DefaultProjectID
	ctxEmpty := WithProjectID(context.Background(), "   ")
	assert.Equal(t, DefaultProjectID, ProjectIDFromContext(ctxEmpty))

	// Distinct project IDs produce distinct Neo4j group_ids for the same session_id
	projA := "11111111-1111-1111-1111-111111111111"
	projB := "22222222-2222-2222-2222-222222222222"

	ctxA := WithProjectID(context.Background(), projA)
	ctxB := WithProjectID(context.Background(), projB)

	assert.Equal(t, projA, ProjectIDFromContext(ctxA))
	assert.Equal(t, projB, ProjectIDFromContext(ctxB))

	gidA := NamespaceGroupID(ctxA, "shared-session-1")
	gidB := NamespaceGroupID(ctxB, "shared-session-1")
	assert.Equal(t, projA+":shared-session-1", gidA)
	assert.Equal(t, projB+":shared-session-1", gidB)
	assert.NotEqual(t, gidA, gidB)

	// Idempotent if already prefixed
	assert.Equal(t, gidA, NamespaceGroupID(ctxA, gidA))
}

func TestIsCanonicalScopeID(t *testing.T) {
	const projectID = "11111111-1111-1111-1111-111111111111"
	ctx := WithProjectID(context.Background(), projectID)
	for scopeID, want := range map[string]bool{
		"s1":              true,
		"a:b":             true,
		" s1":             false,
		"s1\n":            false,
		projectID + ":s1": false,
	} {
		if got := IsCanonicalScopeID(ctx, scopeID); got != want {
			t.Errorf("IsCanonicalScopeID(%q) = %v, want %v", scopeID, got, want)
		}
	}
}

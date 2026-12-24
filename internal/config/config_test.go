package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadAionisYAMLExample(t *testing.T) {
	examplePath := filepath.Join("..", "..", "aionis.yaml.example")
	require.NoError(t, LoadFromFile(examplePath))

	t.Setenv("AIONIS_CONFIG_FILE", examplePath)
	Load()

	assert.Equal(t, "aionis", Postgres().User)
	assert.Equal(t, "aionis", Postgres().Database)
	assert.Equal(t, "http://127.0.0.1:8091", Numa().WorkerURL)
	assert.Equal(t, "https://checkout.example.com", Billing().CheckoutURL)
	assert.Equal(t, "https://portal.example.com", Billing().PortalURL)
	assert.True(t, Auth().OpenSignup)
	assert.True(t, Console().Enabled)
}

func TestConfigEnvPrecedence_AionisPrimaryAionisFallback(t *testing.T) {
	// 1. AIONIS_* fallback when AIONIS_* is unset
	t.Setenv("AIONIS_CLUSTER_API_KEY", "legacy-cluster-key")
	t.Setenv("AIONIS_WORKER_URL", "http://legacy-worker:8091")
	t.Setenv("AIONIS_STRIPE_WEBHOOK_SECRET", "whsec_legacy")
	Load()
	assert.Equal(t, "legacy-cluster-key", Auth().ClusterAPIKey)
	assert.Equal(t, "http://legacy-worker:8091", Numa().WorkerURL)
	assert.Equal(t, "whsec_legacy", Billing().StripeWebhookSecret)

	// 2. AIONIS_* overrides AIONIS_* when both are set
	t.Setenv("AIONIS_CLUSTER_API_KEY", "aionis-cluster-key")
	t.Setenv("AIONIS_WORKER_URL", "http://aionis-worker:8091")
	t.Setenv("AIONIS_WORKER_SECRET", "worker-secret")
	t.Setenv("AIONIS_STRIPE_WEBHOOK_SECRET", "whsec_aionis")
	Load()
	assert.Equal(t, "aionis-cluster-key", Auth().ClusterAPIKey)
	assert.Equal(t, "http://aionis-worker:8091", Numa().WorkerURL)
	assert.Equal(t, "worker-secret", Numa().WorkerSecret)
	assert.Equal(t, "whsec_aionis", Billing().StripeWebhookSecret)
}

func TestPostgresSSLMode(t *testing.T) {
	t.Setenv("AIONIS_CONFIG_FILE", filepath.Join("..", "..", "aionis.yaml.example"))
	for mode, want := range map[string]string{"": "disable", "disable": "disable", "require": "require", "verify-full": "verify-full"} {
		t.Setenv("AIONIS_DB_SSLMODE", mode)
		Load()
		require.NoError(t, ValidatePostgres(), mode)
		assert.Contains(t, Postgres().DSN(), "?sslmode="+want)
	}
	assert.Contains(t, postgresConfigCommon{}.DSN(), "?sslmode=disable", "config files without sslmode keep working")

	// The driver has no plaintext fallback for "prefer", so accepting it would mislead.
	for _, mode := range []string{"prefer", "allow", "requierd", "disable&host=evil"} {
		t.Setenv("AIONIS_DB_SSLMODE", mode)
		Load()
		assert.ErrorContains(t, ValidatePostgres(), "AIONIS_DB_SSLMODE", mode)
	}
}

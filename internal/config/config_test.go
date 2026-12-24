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
	assert.Equal(t, "https://checkout.aionis.dev", Billing().CheckoutURL)
	assert.Equal(t, "https://portal.aionis.dev", Billing().PortalURL)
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

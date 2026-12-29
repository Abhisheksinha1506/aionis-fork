package numa

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aionis-ai/aionis/internal/tenant"
)

func TestSentenceTransformersEmbeddingService_Success(t *testing.T) {
	vec := make([]float32, 384)
	for i := range vec {
		vec[i] = 0.01
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/embed", r.URL.Path)
		assert.Equal(t, http.MethodPost, r.Method)

		var req struct {
			Texts []string `json:"texts"`
			Model string   `json:"model"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		assert.Equal(t, []string{"hello world"}, req.Texts)
		assert.Equal(t, "all-MiniLM-L6-v2", req.Model)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"embeddings": [][]float32{vec},
		})
	}))
	defer srv.Close()

	svc, err := NewEmbeddingService(EmbeddingServiceConfig{
		Provider: "local",
		BaseURL:  srv.URL,
	})
	require.NoError(t, err)
	assert.Equal(t, 384, svc.GetDimension())

	got, err := svc.GenerateEmbedding(context.Background(), "hello world")
	require.NoError(t, err)
	assert.Len(t, got, 384)

	empty, err := svc.GenerateEmbeddings(context.Background(), []string{})
	require.NoError(t, err)
	assert.Empty(t, empty)
}

func TestSentenceTransformersEmbeddingService_ErrorsAndTimeout(t *testing.T) {
	t.Run("http 500 error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"detail":"model error"}`))
		}))
		defer srv.Close()

		svc := NewSentenceTransformersEmbeddingService(srv.URL, "")
		_, err := svc.GenerateEmbeddings(context.Background(), []string{"hello"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "status 500")
	})

	t.Run("dimension mismatch", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"embeddings":[[0.1,0.2]]}`))
		}))
		defer srv.Close()

		svc := NewSentenceTransformersEmbeddingService(srv.URL, "")
		_, err := svc.GenerateEmbeddings(context.Background(), []string{"hello"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "expected embedding dimension 384")
	})

	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(150 * time.Millisecond)
			_, _ = w.Write([]byte(`{"embeddings":[]}`))
		}))
		defer srv.Close()

		svc := NewSentenceTransformersEmbeddingService(srv.URL, "")
		svc.httpClient.Timeout = 40 * time.Millisecond

		_, err := svc.GenerateEmbeddings(context.Background(), []string{"hello"})
		require.Error(t, err)
	})
}

func TestNewEmbeddingService_LocalSendsWorkerSecret(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	svc, err := NewEmbeddingService(EmbeddingServiceConfig{Provider: "local", BaseURL: srv.URL, WorkerSecret: "worker-secret"})
	require.NoError(t, err)
	_, err = svc.GenerateEmbedding(context.Background(), "hello")
	require.Error(t, err)
	assert.Equal(t, "Bearer worker-secret", auth)
}

func TestEmbeddingServices_OmitProviderResponseFromErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("echoed private text"))
	}))
	defer srv.Close()

	for _, provider := range []string{"openai", "local"} {
		svc, err := NewEmbeddingService(EmbeddingServiceConfig{Provider: provider, APIKey: "test-key", BaseURL: srv.URL})
		require.NoError(t, err)
		_, err = svc.GenerateEmbeddings(context.Background(), []string{"hello"})
		require.ErrorContains(t, err, "status 401")
		assert.NotContains(t, err.Error(), "echoed private text")
	}
}

func TestEmbed_NamesTheModelThatProducedTheVectors(t *testing.T) {
	vector, err := json.Marshal(make([]float32, 384))
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"embeddings":[%s],"model":"mock"}`, vector)
	}))
	defer srv.Close()

	batch, err := NewSentenceTransformersEmbeddingService(srv.URL, "").Embed(context.Background(), []string{"hello"})
	require.NoError(t, err)
	assert.Equal(t, "mock", batch.Model)
	assert.Len(t, batch.Vectors, 1)
}

func TestDynamicEmbeddingService_UsesTheProjectModel(t *testing.T) {
	fallback := NewLocalEmbeddingService(384)
	svc := NewDynamicEmbeddingService(fallback, 384)
	assert.Same(t, fallback, svc.serviceFor(tenant.WithEmbeddingModel(context.Background(), "text-embedding-3-large")), "no key")

	withKey := tenant.WithOpenAIKey(context.Background(), "test-key")
	for model, want := range map[string]string{
		"":                       "text-embedding-3-small",
		"text-embedding-3-large": "text-embedding-3-large",
		"text-embedding-ada-002": "text-embedding-3-small", // cannot return 384 dimensions
	} {
		got, ok := svc.serviceFor(tenant.WithEmbeddingModel(withKey, model)).(*OpenAIEmbeddingService)
		require.True(t, ok)
		assert.Equal(t, want, got.model)
		assert.Equal(t, 384, got.dimension)
	}
}

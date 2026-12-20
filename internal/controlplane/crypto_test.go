package controlplane

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncryptDecryptSecretAndMaskedJSON(t *testing.T) {
	key, err := DeriveAES256Key("super-secret-aionis-master-key")
	require.NoError(t, err)
	require.Len(t, key, 32)

	plain := "sk-proj-test-openai-key-12345"
	enc, err := EncryptSecret(plain, key)
	require.NoError(t, err)
	assert.NotEqual(t, plain, enc)

	dec, err := DecryptSecret(enc, key)
	require.NoError(t, err)
	assert.Equal(t, plain, dec)

	wrongKey, err := DeriveAES256Key("wrong-master-key")
	require.NoError(t, err)
	_, err = DecryptSecret(enc, wrongKey)
	require.Error(t, err)

	// Ensure ProjectSettings JSON never exposes DecryptedOpenAIKey
	settings := ProjectSettings{
		ProjectID:          "proj-1",
		HasOpenAIKey:       true,
		EmbeddingModel:     "text-embedding-3-small",
		DecryptedOpenAIKey: plain,
	}
	rawJSON, err := json.Marshal(settings)
	require.NoError(t, err)
	assert.NotContains(t, string(rawJSON), plain)
	assert.Contains(t, string(rawJSON), `"has_openai_key":true`)
}

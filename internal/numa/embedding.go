package numa

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/aionis-ai/aionis/internal/tenant"
)

// EmbeddingService defines the interface for embedding generation services
type EmbeddingService interface {
	GenerateEmbedding(ctx context.Context, text string) ([]float32, error)
	GenerateEmbeddings(ctx context.Context, texts []string) ([][]float32, error)
	// Embed generates one embedding per text and names the model that produced them.
	Embed(ctx context.Context, texts []string) (*EmbeddingBatch, error)
	GetDimension() int
}

// EmbeddingBatch holds embeddings from one model. Vectors from different models are not comparable.
type EmbeddingBatch struct {
	Vectors [][]float32
	Model   string
}

// OpenAIEmbeddingService implements EmbeddingService using OpenAI's API
type OpenAIEmbeddingService struct {
	apiKey     string
	model      string
	dimension  int
	httpClient *http.Client
	baseURL    string
}

// OpenAIEmbeddingRequest represents the request structure for OpenAI embeddings API
type OpenAIEmbeddingRequest struct {
	Input          interface{} `json:"input"`
	Model          string      `json:"model"`
	EncodingFormat string      `json:"encoding_format,omitempty"`
	Dimensions     int         `json:"dimensions,omitempty"`
}

// OpenAIEmbeddingResponse represents the response structure from OpenAI embeddings API
type OpenAIEmbeddingResponse struct {
	Object string `json:"object"`
	Data   []struct {
		Object    string    `json:"object"`
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
	Model string `json:"model"`
	Usage struct {
		PromptTokens int `json:"prompt_tokens"`
		TotalTokens  int `json:"total_tokens"`
	} `json:"usage"`
}

// NewOpenAIEmbeddingService creates a new OpenAI embedding service
func NewOpenAIEmbeddingService(apiKey, model string) *OpenAIEmbeddingService {
	if apiKey == "" {
		apiKey = os.Getenv("OPENAI_API_KEY")
	}
	if model == "" {
		model = "text-embedding-3-small" // Default to the latest small model
	}

	dimension := 1536 // Default dimension for text-embedding-3-small
	if model == "text-embedding-3-large" {
		dimension = 3072
	}

	return &OpenAIEmbeddingService{
		apiKey:    apiKey,
		model:     model,
		dimension: dimension,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		baseURL: "https://api.openai.com/v1",
	}
}

// GenerateEmbedding generates an embedding for a single text
func (s *OpenAIEmbeddingService) GenerateEmbedding(ctx context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, fmt.Errorf("text cannot be empty")
	}

	embeddings, err := s.GenerateEmbeddings(ctx, []string{text})
	if err != nil {
		return nil, err
	}

	if len(embeddings) == 0 {
		return nil, fmt.Errorf("no embeddings returned")
	}

	return embeddings[0], nil
}

// GenerateEmbeddings generates embeddings for multiple texts
func (s *OpenAIEmbeddingService) GenerateEmbeddings(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}

	if s.apiKey == "" {
		return nil, fmt.Errorf("OpenAI API key not configured")
	}

	// Clean and prepare texts
	cleanTexts := make([]string, len(texts))
	for i, text := range texts {
		cleanTexts[i] = strings.TrimSpace(text)
		if cleanTexts[i] == "" {
			return nil, fmt.Errorf("text at index %d is empty", i)
		}
	}

	request := OpenAIEmbeddingRequest{
		Input:          cleanTexts,
		Model:          s.model,
		EncodingFormat: "float",
	}

	// Set dimensions for models that support it
	if strings.HasPrefix(s.model, "text-embedding-3") {
		request.Dimensions = s.dimension
	}

	requestBody, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", s.baseURL+"/embeddings", bytes.NewBuffer(requestBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.apiKey)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to make request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		// Omit the body: it can echo the input text or part of the API key.
		return nil, fmt.Errorf("OpenAI API error (status %d)", resp.StatusCode)
	}

	var response OpenAIEmbeddingResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}

	if len(response.Data) != len(texts) {
		return nil, fmt.Errorf("expected %d embeddings, got %d", len(texts), len(response.Data))
	}

	embeddings := make([][]float32, len(response.Data))
	for i, data := range response.Data {
		if len(data.Embedding) != s.dimension {
			return nil, fmt.Errorf("expected embedding dimension %d, got %d", s.dimension, len(data.Embedding))
		}
		embeddings[i] = data.Embedding
	}

	return embeddings, nil
}

// Embed implements EmbeddingService.
func (s *OpenAIEmbeddingService) Embed(ctx context.Context, texts []string) (*EmbeddingBatch, error) {
	vectors, err := s.GenerateEmbeddings(ctx, texts)
	if err != nil {
		return nil, err
	}
	return &EmbeddingBatch{Vectors: vectors, Model: "openai/" + s.model}, nil
}

// GetDimension returns the dimension of embeddings produced by this service
func (s *OpenAIEmbeddingService) GetDimension() int {
	return s.dimension
}

// LocalEmbeddingService is a mock implementation for testing/development
type LocalEmbeddingService struct {
	dimension int
}

// NewLocalEmbeddingService creates a new local embedding service for testing
func NewLocalEmbeddingService(dimension int) *LocalEmbeddingService {
	if dimension <= 0 {
		dimension = 384 // Default to all-MiniLM-L6-v2 dimension
	}
	return &LocalEmbeddingService{
		dimension: dimension,
	}
}

// GenerateEmbedding generates a mock embedding for a single text
func (s *LocalEmbeddingService) GenerateEmbedding(ctx context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, fmt.Errorf("text cannot be empty")
	}

	// Generate a deterministic but pseudo-random embedding based on text content
	embedding := make([]float32, s.dimension)
	hash := simpleHash(text)

	for i := 0; i < s.dimension; i++ {
		// Create pseudo-random values between -1 and 1
		hash = (hash*1103515245 + 12345) & 0x7fffffff
		embedding[i] = float32(hash%2000-1000) / 1000.0
	}

	// Normalize the vector
	var norm float32
	for _, val := range embedding {
		norm += val * val
	}
	norm = float32(1.0 / (float64(norm) + 1e-8)) // Add small epsilon to avoid division by zero

	for i := range embedding {
		embedding[i] *= norm
	}

	return embedding, nil
}

// GenerateEmbeddings generates mock embeddings for multiple texts
func (s *LocalEmbeddingService) GenerateEmbeddings(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}

	embeddings := make([][]float32, len(texts))
	for i, text := range texts {
		embedding, err := s.GenerateEmbedding(ctx, text)
		if err != nil {
			return nil, fmt.Errorf("failed to generate embedding for text %d: %w", i, err)
		}
		embeddings[i] = embedding
	}

	return embeddings, nil
}

// Embed implements EmbeddingService.
func (s *LocalEmbeddingService) Embed(ctx context.Context, texts []string) (*EmbeddingBatch, error) {
	vectors, err := s.GenerateEmbeddings(ctx, texts)
	if err != nil {
		return nil, err
	}
	return &EmbeddingBatch{Vectors: vectors, Model: "mock"}, nil
}

// GetDimension returns the dimension of embeddings produced by this service
func (s *LocalEmbeddingService) GetDimension() int {
	return s.dimension
}

// Helper function to generate a simple hash from text
func simpleHash(text string) uint32 {
	var hash uint32 = 5381
	for _, char := range text {
		hash = ((hash << 5) + hash) + uint32(char)
	}
	return hash
}

// EmbeddingServiceConfig represents configuration for embedding services
type EmbeddingServiceConfig struct {
	Provider  string `json:"provider" yaml:"provider"`   // "openai" or "local"
	APIKey    string `json:"api_key" yaml:"api_key"`     // For OpenAI
	Model     string `json:"model" yaml:"model"`         // Model name
	Dimension int    `json:"dimension" yaml:"dimension"` // Embedding dimension
	BaseURL   string `json:"base_url" yaml:"base_url"`   // Custom API base URL
	// WorkerSecret authenticates requests to the Python worker (local provider only)
	WorkerSecret string `json:"-" yaml:"worker_secret"`
}

// SentenceTransformersEmbeddingService calls the persistent Python worker's /embed endpoint.
type SentenceTransformersEmbeddingService struct {
	dimension  int
	modelName  string
	workerURL  string
	secret     string
	httpClient *http.Client
}

// NewSentenceTransformersEmbeddingService creates an embedding service backed by the persistent worker.
func NewSentenceTransformersEmbeddingService(workerURL, workerSecret string) *SentenceTransformersEmbeddingService {
	if workerURL == "" {
		workerURL = os.Getenv("AIONIS_WORKER_URL")
	}
	if workerURL == "" {
		workerURL = os.Getenv("AIONIS_WORKER_URL")
	}
	if workerURL == "" {
		workerURL = "http://127.0.0.1:8091"
	}
	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
	}
	return &SentenceTransformersEmbeddingService{
		dimension: 384, // all-MiniLM-L6-v2 dimension
		modelName: "all-MiniLM-L6-v2",
		workerURL: strings.TrimRight(workerURL, "/"),
		secret:    workerSecret,
		httpClient: &http.Client{
			Timeout:   30 * time.Second,
			Transport: transport,
		},
	}
}

// GenerateEmbedding generates a real embedding using sentence-transformers
func (s *SentenceTransformersEmbeddingService) GenerateEmbedding(ctx context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, fmt.Errorf("text cannot be empty")
	}

	embeddings, err := s.GenerateEmbeddings(ctx, []string{text})
	if err != nil {
		return nil, err
	}

	if len(embeddings) == 0 {
		return nil, fmt.Errorf("no embeddings returned")
	}

	return embeddings[0], nil
}

// GenerateEmbeddings generates real embeddings via the persistent Python worker's /embed endpoint.
func (s *SentenceTransformersEmbeddingService) GenerateEmbeddings(ctx context.Context, texts []string) ([][]float32, error) {
	batch, err := s.Embed(ctx, texts)
	if err != nil {
		return nil, err
	}
	return batch.Vectors, nil
}

// Embed implements EmbeddingService with the model name that the worker reports.
func (s *SentenceTransformersEmbeddingService) Embed(ctx context.Context, texts []string) (*EmbeddingBatch, error) {
	if len(texts) == 0 {
		return &EmbeddingBatch{Vectors: [][]float32{}, Model: s.modelName}, nil
	}

	requestData := map[string]interface{}{
		"texts": texts,
		"model": s.modelName,
	}

	requestJSON, err := json.Marshal(requestData)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.workerURL+"/embed", bytes.NewReader(requestJSON))
	if err != nil {
		return nil, fmt.Errorf("failed to create embedding request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if s.secret != "" {
		req.Header.Set("Authorization", "Bearer "+s.secret)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embedding worker request failed: %w", err)
	}
	defer resp.Body.Close()

	output, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read embedding response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		// Omit the body: validation errors echo the input text.
		return nil, fmt.Errorf("embedding worker error (status %d)", resp.StatusCode)
	}

	// Parse response
	var response struct {
		Embeddings [][]float32 `json:"embeddings"`
		Model      string      `json:"model"`
		Error      string      `json:"error,omitempty"`
	}

	if err := json.Unmarshal(output, &response); err != nil {
		return nil, fmt.Errorf("failed to parse embedding response: %w", err)
	}

	if response.Error != "" {
		return nil, fmt.Errorf("embedding service error: %s", response.Error)
	}

	if len(response.Embeddings) != len(texts) {
		return nil, fmt.Errorf("expected %d embeddings, got %d", len(texts), len(response.Embeddings))
	}

	// Validate embedding dimensions
	for i, embedding := range response.Embeddings {
		if len(embedding) != s.dimension {
			return nil, fmt.Errorf("expected embedding dimension %d, got %d for text %d", s.dimension, len(embedding), i)
		}
	}

	return &EmbeddingBatch{Vectors: response.Embeddings, Model: response.Model}, nil
}

// GetDimension returns the dimension of embeddings produced by this service
func (s *SentenceTransformersEmbeddingService) GetDimension() int {
	return s.dimension
}

// NewEmbeddingService creates an embedding service based on configuration
func NewEmbeddingService(config EmbeddingServiceConfig) (EmbeddingService, error) {
	switch strings.ToLower(config.Provider) {
	case "openai":
		service := NewOpenAIEmbeddingService(config.APIKey, config.Model)
		if config.BaseURL != "" {
			service.baseURL = config.BaseURL
		}
		if config.Dimension > 0 {
			service.dimension = config.Dimension
		}
		return service, nil
	case "sentence-transformers", "local":
		service := NewSentenceTransformersEmbeddingService(config.BaseURL, config.WorkerSecret)
		if config.Model != "" {
			service.modelName = config.Model
		}
		if config.Dimension > 0 {
			service.dimension = config.Dimension
		}
		return NewDynamicEmbeddingService(service, config.Dimension), nil
	case "mock":
		// Only use mock for testing
		return NewLocalEmbeddingService(config.Dimension), nil
	default:
		return nil, fmt.Errorf("unsupported embedding provider: %s", config.Provider)
	}
}

// defaultOpenAIModel is used for projects that have an OpenAI key but no embedding model.
const defaultOpenAIModel = "text-embedding-3-small"

// SupportedOpenAIModels lists the OpenAI models that can return vectors of the stored size.
var SupportedOpenAIModels = []string{defaultOpenAIModel, "text-embedding-3-large"}

// IsSupportedOpenAIModel reports whether model is one of SupportedOpenAIModels.
func IsSupportedOpenAIModel(model string) bool {
	return slices.Contains(SupportedOpenAIModels, model)
}

// DynamicEmbeddingService routes embedding requests to OpenAI when a per-request BYOK key
// is present in ctx (via tenant.OpenAIKeyFromContext), and otherwise falls back to the local worker.
type DynamicEmbeddingService struct {
	fallback  EmbeddingService
	dimension int
}

// NewDynamicEmbeddingService wraps a fallback EmbeddingService with per-request BYOK OpenAI routing.
func NewDynamicEmbeddingService(fallback EmbeddingService, dimension int) *DynamicEmbeddingService {
	if dimension <= 0 && fallback != nil {
		dimension = fallback.GetDimension()
	}
	if dimension <= 0 {
		dimension = 384
	}
	return &DynamicEmbeddingService{
		fallback:  fallback,
		dimension: dimension,
	}
}

// serviceFor returns an OpenAI service with the project's model if ctx has a key, and the fallback otherwise.
func (d *DynamicEmbeddingService) serviceFor(ctx context.Context) EmbeddingService {
	key := tenant.OpenAIKeyFromContext(ctx)
	if key == "" {
		return d.fallback
	}
	model := tenant.EmbeddingModelFromContext(ctx)
	if !IsSupportedOpenAIModel(model) {
		// Nothing is configured, or a value stored before models were checked.
		model = defaultOpenAIModel
	}
	svc := NewOpenAIEmbeddingService(key, model)
	svc.dimension = d.dimension
	return svc
}

func (d *DynamicEmbeddingService) GenerateEmbedding(ctx context.Context, text string) ([]float32, error) {
	return d.serviceFor(ctx).GenerateEmbedding(ctx, text)
}

func (d *DynamicEmbeddingService) GenerateEmbeddings(ctx context.Context, texts []string) ([][]float32, error) {
	return d.serviceFor(ctx).GenerateEmbeddings(ctx, texts)
}

// Embed implements EmbeddingService with the same routing as GenerateEmbeddings.
func (d *DynamicEmbeddingService) Embed(ctx context.Context, texts []string) (*EmbeddingBatch, error) {
	return d.serviceFor(ctx).Embed(ctx, texts)
}

func (d *DynamicEmbeddingService) GetDimension() int {
	return d.dimension
}

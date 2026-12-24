package config

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultClusterAPIKey is the insecure development default key.
const DefaultClusterAPIKey = "aionis_cluster_default_key"

// this is a pointer so that if someone attempts to use it before loading it will
// panic and force them to load it first.
// it is also private so that it cannot be modified after loading.
var _loaded *Config

// Config is the main configuration structure
type Config struct {
	Common Common `yaml:"common"`
}

func getEnvWithFallback(suffix string) string {
	if v := os.Getenv("AIONIS_" + suffix); v != "" {
		return v
	}
	return os.Getenv("AIONIS_" + suffix)
}

// Load loads the configuration following proper precedence: defaults → config file → environment variables
func Load() {
	// Start with defaults
	_loaded = &defaultConfig

	// Try to load from config file and merge over defaults
	configFile := getEnvWithFallback("CONFIG_FILE")
	if configFile == "" {
		if _, err := os.Stat("aionis.yaml"); err == nil {
			configFile = "aionis.yaml"
		} else {
			configFile = "aionis.yaml"
		}
	}

	log.Printf("Attempting to load config file: %s", configFile)

	if err := LoadFromFile(configFile); err != nil {
		log.Printf("Failed to load config file: %v, using defaults", err)
	} else {
		log.Printf("Successfully loaded config from file: %s", configFile)
	}

	// Apply environment variable overrides (highest priority)
	ApplyEnvOverrides()

	// Debug log the final config
	if _loaded != nil {
		log.Printf("Final config - DB Host: %s, DB User: %s, DB Database: %s",
			_loaded.Common.Postgres.Host,
			_loaded.Common.Postgres.User,
			_loaded.Common.Postgres.Database)
	}
}

func LoadDefault() {
	config := defaultConfig
	_loaded = &config
}

// LoadFromFile loads configuration from a YAML file
func LoadFromFile(filename string) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("failed to read config file: %w", err)
	}

	// Start with defaults
	cfg := defaultConfig

	// Merge YAML values over defaults
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse config file: %w", err)
	}

	_loaded = &cfg
	log.Printf("Loaded config from file - DB Host: %s, DB User: %s", cfg.Common.Postgres.Host, cfg.Common.Postgres.User)
	return nil
}

// LoadFromEnv loads configuration from environment variables
func LoadFromEnv() {
	config := defaultConfig

	// Override with environment variables if present
	if dbHost := os.Getenv("AIONIS_DB_HOST"); dbHost != "" {
		config.Common.Postgres.Host = dbHost
	}
	if dbPort := os.Getenv("AIONIS_DB_PORT"); dbPort != "" {
		if port, err := strconv.Atoi(dbPort); err == nil {
			config.Common.Postgres.Port = port
		}
	}
	if dbUser := os.Getenv("AIONIS_DB_USER"); dbUser != "" {
		config.Common.Postgres.User = dbUser
	}
	if dbPassword := os.Getenv("AIONIS_DB_PASSWORD"); dbPassword != "" {
		config.Common.Postgres.Password = dbPassword
	}
	if dbName := os.Getenv("AIONIS_DB_NAME"); dbName != "" {
		config.Common.Postgres.Database = dbName
	}
	if sslMode := os.Getenv("AIONIS_DB_SSLMODE"); sslMode != "" {
		config.Common.Postgres.SSLMode = sslMode
	}

	if redisHost := os.Getenv("AIONIS_REDIS_HOST"); redisHost != "" {
		config.Common.Redis.Host = redisHost
	}
	if redisPort := os.Getenv("AIONIS_REDIS_PORT"); redisPort != "" {
		if port, err := strconv.Atoi(redisPort); err == nil {
			config.Common.Redis.Port = port
		}
	}

	if httpHost := os.Getenv("AIONIS_HTTP_HOST"); httpHost != "" {
		config.Common.Http.Host = httpHost
	}
	if httpPort := os.Getenv("AIONIS_HTTP_PORT"); httpPort != "" {
		if port, err := strconv.Atoi(httpPort); err == nil {
			config.Common.Http.Port = port
		}
	}

	// Numa configuration from environment variables
	if numaEnabled := os.Getenv("AIONIS_NUMA_ENABLED"); numaEnabled != "" {
		if enabled, err := strconv.ParseBool(numaEnabled); err == nil {
			config.Common.Numa.Enabled = enabled // Direct assignment since field is "Enabled"
		}
	}
	if openaiAPIKey := os.Getenv("AIONIS_OPENAI_API_KEY"); openaiAPIKey != "" {
		config.Common.Numa.OpenAIAPIKey = openaiAPIKey
	}
	if embeddingModel := os.Getenv("AIONIS_EMBEDDING_MODEL"); embeddingModel != "" {
		config.Common.Numa.EmbeddingModel = embeddingModel
	}
	if neo4jURI := os.Getenv("AIONIS_NEO4J_URI"); neo4jURI != "" {
		config.Common.Numa.Neo4j.URI = neo4jURI
	}
	if neo4jUsername := os.Getenv("AIONIS_NEO4J_USERNAME"); neo4jUsername != "" {
		config.Common.Numa.Neo4j.Username = neo4jUsername
	}
	if neo4jPassword := os.Getenv("AIONIS_NEO4J_PASSWORD"); neo4jPassword != "" {
		config.Common.Numa.Neo4j.Password = neo4jPassword
	}
	if neo4jDatabase := os.Getenv("AIONIS_NEO4J_DATABASE"); neo4jDatabase != "" {
		config.Common.Numa.Neo4j.Database = neo4jDatabase
	}

	// MCP configuration from environment variables
	if mcpEnabled := os.Getenv("AIONIS_MCP_ENABLED"); mcpEnabled != "" {
		if enabled, err := strconv.ParseBool(mcpEnabled); err == nil {
			config.Common.MCP.Enabled = enabled
		}
	}
	if mcpPort := os.Getenv("AIONIS_MCP_PORT"); mcpPort != "" {
		if port, err := strconv.Atoi(mcpPort); err == nil {
			config.Common.MCP.Port = port
		}
	}
	if mcpPythonPath := os.Getenv("AIONIS_MCP_PYTHON_PATH"); mcpPythonPath != "" {
		config.Common.MCP.PythonPath = mcpPythonPath
	}
	if mcpLogLevel := os.Getenv("AIONIS_MCP_LOG_LEVEL"); mcpLogLevel != "" {
		config.Common.MCP.LogLevel = mcpLogLevel
	}
	if mcpTimeout := os.Getenv("AIONIS_MCP_TIMEOUT"); mcpTimeout != "" {
		if timeout, err := strconv.Atoi(mcpTimeout); err == nil {
			config.Common.MCP.Timeout = timeout
		}
	}

	// Console configuration from environment variables
	if consoleEnabled := os.Getenv("AIONIS_CONSOLE_ENABLED"); consoleEnabled != "" {
		if enabled, err := strconv.ParseBool(consoleEnabled); err == nil {
			config.Common.Console.Enabled = enabled
		}
	}

	_loaded = &config
}

// set sane defaults for all of the config options. when loading the config from
// the file, any options that are not set will be set to these defaults.
var defaultConfig = Config{
	Common: Common{
		Log: logConfig{
			Level:  "info",
			Format: "json",
		},
		Http: httpConfig{
			Host:           "0.0.0.0",
			Port:           8080,
			MaxRequestSize: 5242880,
			CORSAllowOrigins: []string{
				"http://localhost:8080",
				"http://127.0.0.1:8080",
				"http://localhost:3000",
				"http://127.0.0.1:3000",
			},
		},
		Auth: authConfig{
			ClusterAPIKey: "aionis_cluster_default_key", // Default key for development
			OpenSignup:    true,
		},
		Postgres: postgresConfig{
			postgresConfigCommon: postgresConfigCommon{
				User:               "postgres",
				Password:           "postgres",
				Host:               "localhost",
				Port:               5432,
				Database:           "aionis",
				SchemaName:         "public",
				ReadTimeout:        30,
				WriteTimeout:       30,
				MaxOpenConnections: 10,
			},
		},
		Redis: redisConfig{
			Host:     "localhost",
			Port:     6379,
			Password: "",
			Database: 0,
		},
		Carbon: carbonConfig{
			Locale: "en",
		},
		Memory: memoryConfig{
			EnableExtraction: true, // Enable Knowledge functionality by default in Aionis base
			VectorStoreType:  "postgres",
			TokenCounterType: "simple",
		},
		Numa: numaConfig{
			Enabled:        false, // DISABLED by default for Phase 1 Week 1.2 Subphase 1
			OpenAIAPIKey:   "",
			EmbeddingModel: "",
			WorkerURL:      "http://127.0.0.1:8091",
			Neo4j:          neo4jConfig{},
		},
		MCP: mcpConfig{
			Enabled:    false,              // DISABLED by default
			Port:       8081,               // Default MCP server port
			PythonPath: ".venv/bin/python", // Default Python path
			LogLevel:   "INFO",             // Default log level
			Timeout:    30,                 // Default timeout in seconds
		},
		Console: consoleConfig{
			Enabled: true, // ENABLED by default
		},
	},
}

type Common struct {
	Log      logConfig      `yaml:"log"`
	Http     httpConfig     `yaml:"http"`
	Auth     authConfig     `yaml:"auth"`
	Billing  billingConfig  `yaml:"billing"`
	Postgres postgresConfig `yaml:"postgres"`
	Redis    redisConfig    `yaml:"redis"`
	Carbon   carbonConfig   `yaml:"carbon"`
	Memory   memoryConfig   `yaml:"memory"`
	Numa     numaConfig     `yaml:"numa"`
	MCP      mcpConfig      `yaml:"mcp"`
	Console  consoleConfig  `yaml:"console"`
}

type logConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

type httpConfig struct {
	Host             string   `yaml:"host"`
	Port             int      `yaml:"port"`
	MaxRequestSize   int64    `yaml:"max_request_size"`
	CORSAllowOrigins []string `yaml:"cors_allow_origins"`
}

type postgresConfigCommon struct {
	User               string `yaml:"user"`
	Password           string `yaml:"password"`
	Host               string `yaml:"host"`
	Port               int    `yaml:"port"`
	Database           string `yaml:"database"`
	SSLMode            string `yaml:"sslmode"` // disable (default), require or verify-full
	SchemaName         string `yaml:"schema_name"`
	ReadTimeout        int    `yaml:"read_timeout"`
	WriteTimeout       int    `yaml:"write_timeout"`
	MaxOpenConnections int    `yaml:"max_open_connections"`
}

// DSN returns the PostgreSQL connection URL. An empty SSLMode means "disable".
func (c postgresConfigCommon) DSN() string {
	sslMode := c.SSLMode
	if sslMode == "" {
		sslMode = "disable"
	}
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%d/%s?sslmode=%s",
		url.QueryEscape(c.User),
		url.QueryEscape(c.Password),
		c.Host,
		c.Port,
		url.QueryEscape(c.Database),
		url.QueryEscape(sslMode),
	)
}

type postgresConfig struct {
	postgresConfigCommon `yaml:",inline"`
}

type redisConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Password string `yaml:"password"`
	Database int    `yaml:"database"`
}

func (c redisConfig) DSN() string {
	if c.Password != "" {
		return fmt.Sprintf("redis://:%s@%s:%d/%d", c.Password, c.Host, c.Port, c.Database)
	}
	return fmt.Sprintf("redis://%s:%d/%d", c.Host, c.Port, c.Database)
}

type carbonConfig struct {
	// should be the name of one of the language files in carbon
	// https://github.com/golang-module/carbon/tree/master/lang
	Locale string `yaml:"locale"`
}

type memoryConfig struct {
	EnableExtraction bool   `yaml:"enable_extraction"`  // Enable Knowledge functionality (knowledge extraction with Numa)
	VectorStoreType  string `yaml:"vector_store_type"`  // "postgres" or "qdrant"
	TokenCounterType string `yaml:"token_counter_type"` // "tiktoken" or "simple"
}

type authConfig struct {
	ClusterAPIKey    string `yaml:"cluster_api_key"`    // API key for cluster management operations
	AllowDefaultAuth bool   `yaml:"allow_default_auth"` // Local development opt-in: default cluster key, no worker secret, session calls without a key
	SignupSecret     string `yaml:"signup_secret"`      // Optional secret required for POST /control/v1/signup
	OpenSignup       bool   `yaml:"open_signup"`        // Allow open self-serve signup when no secret is required
	EncryptionKey    string `yaml:"encryption_key"`     // AES-256-GCM key for BYOK secrets
}

type billingConfig struct {
	StripeWebhookSecret   string `yaml:"stripe_webhook_secret"`
	RazorpayWebhookSecret string `yaml:"razorpay_webhook_secret"`
	CheckoutURL           string `yaml:"checkout_url"`
	PortalURL             string `yaml:"portal_url"`
}

type numaConfig struct {
	Enabled        bool        `yaml:"enabled"`         // Master switch to enable Numa functionality
	OpenAIAPIKey   string      `yaml:"openai_api_key"`  // OpenAI API key for LLM
	EmbeddingModel string      `yaml:"embedding_model"` // Local embedding model name
	WorkerURL      string      `yaml:"worker_url"`      // Persistent Python worker base URL
	WorkerSecret   string      `yaml:"worker_secret"`   // Shared secret sent to the Python worker
	Neo4j          neo4jConfig `yaml:"neo4j"`           // Neo4j configuration
}

type neo4jConfig struct {
	URI      string `yaml:"uri"`      // Neo4j connection URI
	Username string `yaml:"username"` // Neo4j username
	Password string `yaml:"password"` // Neo4j password
	Database string `yaml:"database"` // Neo4j database name
}

type mcpConfig struct {
	Enabled    bool   `yaml:"enabled"`     // Enable MCP server
	Port       int    `yaml:"port"`        // MCP server port
	PythonPath string `yaml:"python_path"` // Path to Python executable
	LogLevel   string `yaml:"log_level"`   // MCP server log level
	Timeout    int    `yaml:"timeout"`     // Request timeout in seconds
}

type consoleConfig struct {
	Enabled bool `yaml:"enabled"` // Enable Register Console
}

// there should be a getter for each top level field in the config struct.
// these getters will panic if the config has not been loaded.

func Logger() logConfig {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded.Common.Log
}

func Http() httpConfig {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded.Common.Http
}

func Auth() authConfig {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded.Common.Auth
}

func Billing() billingConfig {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded.Common.Billing
}

// ValidateAuth validates the loaded authentication configuration.
func ValidateAuth() error {
	if _loaded == nil {
		return fmt.Errorf("config not loaded - call Load() first")
	}
	return ValidateAuthConfig(_loaded)
}

// ValidatePostgres validates the loaded PostgreSQL configuration. It rejects "prefer" and "allow",
// because the driver would require SSL for them instead of falling back to plaintext.
func ValidatePostgres() error {
	switch mode := Postgres().SSLMode; mode {
	case "", "disable", "require", "verify-full":
		return nil
	default:
		return fmt.Errorf("invalid postgres sslmode %q: set AIONIS_DB_SSLMODE (or postgres.sslmode) to disable, require or verify-full", mode)
	}
}

// ValidateAuthConfig rejects empty or default cluster API keys and an empty worker secret unless
// AllowDefaultAuth is explicitly enabled.
func ValidateAuthConfig(cfg *Config) error {
	if cfg == nil {
		return fmt.Errorf("config cannot be nil")
	}
	key := cfg.Common.Auth.ClusterAPIKey
	if (key == "" || key == DefaultClusterAPIKey) && !cfg.Common.Auth.AllowDefaultAuth {
		return fmt.Errorf("insecure cluster_api_key: configure a non-default cluster_api_key (or AIONIS_CLUSTER_API_KEY) or set AIONIS_DEV_MODE=true / AIONIS_ALLOW_DEFAULT_AUTH=true for local development")
	}
	if cfg.Common.Numa.WorkerSecret == "" && !cfg.Common.Auth.AllowDefaultAuth {
		return fmt.Errorf("missing worker_secret: configure numa.worker_secret (or AIONIS_WORKER_SECRET) with the same value as the Python worker or set AIONIS_DEV_MODE=true / AIONIS_ALLOW_DEFAULT_AUTH=true for local development")
	}
	return nil
}

func Postgres() postgresConfig {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded.Common.Postgres
}

func Redis() redisConfig {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded.Common.Redis
}

func Carbon() carbonConfig {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded.Common.Carbon
}

func Memory() memoryConfig {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded.Common.Memory
}

// Get returns the full configuration
func Numa() numaConfig {
	if _loaded == nil {
		panic("config not loaded")
	}
	return _loaded.Common.Numa
}

func MCP() mcpConfig {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded.Common.MCP
}

func Console() consoleConfig {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded.Common.Console
}

func Get() *Config {
	if _loaded == nil {
		panic("config not loaded - call Load() first")
	}
	return _loaded
}

func ApplyEnvOverrides() {
	if _loaded == nil {
		return
	}

	// Override with environment variables if present (AIONIS_* primary, AIONIS_* fallback)
	if dbHost := getEnvWithFallback("DB_HOST"); dbHost != "" {
		_loaded.Common.Postgres.Host = dbHost
	}
	if dbPort := getEnvWithFallback("DB_PORT"); dbPort != "" {
		if port, err := strconv.Atoi(dbPort); err == nil {
			_loaded.Common.Postgres.Port = port
		}
	}
	if dbUser := getEnvWithFallback("DB_USER"); dbUser != "" {
		_loaded.Common.Postgres.User = dbUser
	}
	if dbPassword := getEnvWithFallback("DB_PASSWORD"); dbPassword != "" {
		_loaded.Common.Postgres.Password = dbPassword
	}
	if dbName := getEnvWithFallback("DB_NAME"); dbName != "" {
		_loaded.Common.Postgres.Database = dbName
	}
	if sslMode := getEnvWithFallback("DB_SSLMODE"); sslMode != "" {
		_loaded.Common.Postgres.SSLMode = sslMode
	}

	if redisHost := getEnvWithFallback("REDIS_HOST"); redisHost != "" {
		_loaded.Common.Redis.Host = redisHost
	}
	if redisPort := getEnvWithFallback("REDIS_PORT"); redisPort != "" {
		if port, err := strconv.Atoi(redisPort); err == nil {
			_loaded.Common.Redis.Port = port
		}
	}

	if httpHost := getEnvWithFallback("HTTP_HOST"); httpHost != "" {
		_loaded.Common.Http.Host = httpHost
	}
	if httpPort := getEnvWithFallback("HTTP_PORT"); httpPort != "" {
		if port, err := strconv.Atoi(httpPort); err == nil {
			_loaded.Common.Http.Port = port
		}
	}
	if corsOrigins := getEnvWithFallback("CORS_ALLOW_ORIGINS"); corsOrigins != "" {
		var origins []string
		for _, o := range strings.Split(corsOrigins, ",") {
			if trimmed := strings.TrimSpace(o); trimmed != "" {
				origins = append(origins, trimmed)
			}
		}
		if len(origins) > 0 {
			_loaded.Common.Http.CORSAllowOrigins = origins
		}
	}

	// Auth configuration from environment variables
	if clusterAPIKey := getEnvWithFallback("CLUSTER_API_KEY"); clusterAPIKey != "" {
		_loaded.Common.Auth.ClusterAPIKey = clusterAPIKey
	}
	if allowDefault := getEnvWithFallback("ALLOW_DEFAULT_AUTH"); allowDefault != "" {
		if enabled, err := strconv.ParseBool(allowDefault); err == nil {
			_loaded.Common.Auth.AllowDefaultAuth = enabled
		}
	}
	if devMode := getEnvWithFallback("DEV_MODE"); devMode != "" {
		if enabled, err := strconv.ParseBool(devMode); err == nil && enabled {
			_loaded.Common.Auth.AllowDefaultAuth = true
		}
	}
	if signupSecret := getEnvWithFallback("SIGNUP_SECRET"); signupSecret != "" {
		_loaded.Common.Auth.SignupSecret = signupSecret
	}
	if openSignup := getEnvWithFallback("OPEN_SIGNUP"); openSignup != "" {
		if enabled, err := strconv.ParseBool(openSignup); err == nil {
			_loaded.Common.Auth.OpenSignup = enabled
		}
	}
	if encKey := getEnvWithFallback("ENCRYPTION_KEY"); encKey != "" {
		_loaded.Common.Auth.EncryptionKey = encKey
	}
	if stripeSecret := getEnvWithFallback("STRIPE_WEBHOOK_SECRET"); stripeSecret != "" {
		_loaded.Common.Billing.StripeWebhookSecret = stripeSecret
	}
	if razorpaySecret := getEnvWithFallback("RAZORPAY_WEBHOOK_SECRET"); razorpaySecret != "" {
		_loaded.Common.Billing.RazorpayWebhookSecret = razorpaySecret
	}
	if checkoutURL := getEnvWithFallback("BILLING_CHECKOUT_URL"); checkoutURL != "" {
		_loaded.Common.Billing.CheckoutURL = checkoutURL
	}
	if portalURL := getEnvWithFallback("BILLING_PORTAL_URL"); portalURL != "" {
		_loaded.Common.Billing.PortalURL = portalURL
	}

	// Numa configuration from environment variables
	if numaEnabled := getEnvWithFallback("NUMA_ENABLED"); numaEnabled != "" {
		if enabled, err := strconv.ParseBool(numaEnabled); err == nil {
			_loaded.Common.Numa.Enabled = enabled
		}
	}
	if openaiAPIKey := getEnvWithFallback("OPENAI_API_KEY"); openaiAPIKey != "" {
		_loaded.Common.Numa.OpenAIAPIKey = openaiAPIKey
	}
	if embeddingModel := getEnvWithFallback("EMBEDDING_MODEL"); embeddingModel != "" {
		_loaded.Common.Numa.EmbeddingModel = embeddingModel
	}
	if workerURL := getEnvWithFallback("WORKER_URL"); workerURL != "" {
		_loaded.Common.Numa.WorkerURL = workerURL
	}
	if workerSecret := getEnvWithFallback("WORKER_SECRET"); workerSecret != "" {
		_loaded.Common.Numa.WorkerSecret = workerSecret
	}
	if neo4jURI := getEnvWithFallback("NEO4J_URI"); neo4jURI != "" {
		_loaded.Common.Numa.Neo4j.URI = neo4jURI
	}
	if neo4jUsername := getEnvWithFallback("NEO4J_USERNAME"); neo4jUsername != "" {
		_loaded.Common.Numa.Neo4j.Username = neo4jUsername
	}
	if neo4jPassword := getEnvWithFallback("NEO4J_PASSWORD"); neo4jPassword != "" {
		_loaded.Common.Numa.Neo4j.Password = neo4jPassword
	}
	if neo4jDatabase := getEnvWithFallback("NEO4J_DATABASE"); neo4jDatabase != "" {
		_loaded.Common.Numa.Neo4j.Database = neo4jDatabase
	}

	// MCP configuration from environment variables
	if mcpEnabled := getEnvWithFallback("MCP_ENABLED"); mcpEnabled != "" {
		if enabled, err := strconv.ParseBool(mcpEnabled); err == nil {
			_loaded.Common.MCP.Enabled = enabled
		}
	}
	if mcpPort := getEnvWithFallback("MCP_PORT"); mcpPort != "" {
		if port, err := strconv.Atoi(mcpPort); err == nil {
			_loaded.Common.MCP.Port = port
		}
	}
	if mcpPythonPath := getEnvWithFallback("MCP_PYTHON_PATH"); mcpPythonPath != "" {
		_loaded.Common.MCP.PythonPath = mcpPythonPath
	}
	if mcpLogLevel := getEnvWithFallback("MCP_LOG_LEVEL"); mcpLogLevel != "" {
		_loaded.Common.MCP.LogLevel = mcpLogLevel
	}
	if mcpTimeout := getEnvWithFallback("MCP_TIMEOUT"); mcpTimeout != "" {
		if timeout, err := strconv.Atoi(mcpTimeout); err == nil {
			_loaded.Common.MCP.Timeout = timeout
		}
	}

	// Console configuration from environment variables
	if consoleEnabled := getEnvWithFallback("CONSOLE_ENABLED"); consoleEnabled != "" {
		if enabled, err := strconv.ParseBool(consoleEnabled); err == nil {
			_loaded.Common.Console.Enabled = enabled
		}
	}
}

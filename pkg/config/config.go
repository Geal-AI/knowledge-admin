package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Config holds all application configuration
type Config struct {
	// Server
	Host string
	Port string

	// Database
	DatabasePath string

	// Repository storage
	ReposDir string

	// OAuth Providers
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string

	GitHubClientID     string
	GitHubClientSecret string
	GitHubRedirectURL  string

	MicrosoftClientID     string
	MicrosoftClientSecret string
	MicrosoftRedirectURL  string

	// Session
	SessionSecret   string
	SessionDuration time.Duration

	// LLM Provider selection: "anthropic" or "ollama" (auto-detected if empty)
	LLMProvider string

	// Anthropic settings
	AnthropicAPIKey    string
	AnthropicModel     string
	AnthropicMaxTokens int

	// Ollama settings
	OllamaBaseURL string
	OllamaModel   string

	// Tavily (for web search)
	TavilyAPIKey string

	// Geal Research Assistant (external research service)
	GPTResearcherURL          string
	GPTResearcherReportType   string // deep, detailed_report, research_report, resource_report, subtopic_report
	GPTResearcherTone         string // Analytical, Objective, Formal, Persuasive, Informative
	GPTResearcherSkipLLM      bool   // If true, skip local LLM integration and save raw research output
	GPTResearcherUseHTTP      bool   // If true, use HTTP instead of WebSocket for research (more reliable)

	// Limits
	MaxUploadSizeMB int

	// Notifications
	PushoverUserKey  string
	PushoverAPIToken string
}

// LoadFromEnv loads configuration from environment variables
func LoadFromEnv() (*Config, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = "."
	}

	defaultDataDir := filepath.Join(homeDir, ".knowledge-admin")
	dataDir := expandPath(getEnv("DATA_DIR", defaultDataDir), homeDir)

	cfg := &Config{
		Host: getEnv("HOST", "0.0.0.0"),
		Port: getEnv("PORT", "8080"),

		DatabasePath: expandPath(getEnv("DATABASE_PATH", filepath.Join(dataDir, "knowledge-admin.db")), homeDir),
		ReposDir:     expandPath(getEnv("REPOS_DIR", filepath.Join(dataDir, "repos")), homeDir),

		GoogleClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
		GoogleRedirectURL:  getEnv("GOOGLE_REDIRECT_URL", "http://localhost:8080/auth/google/callback"),

		GitHubClientID:     os.Getenv("GITHUB_CLIENT_ID"),
		GitHubClientSecret: os.Getenv("GITHUB_CLIENT_SECRET"),
		GitHubRedirectURL:  getEnv("GITHUB_REDIRECT_URL", "http://localhost:8080/auth/github/callback"),

		MicrosoftClientID:     os.Getenv("MICROSOFT_CLIENT_ID"),
		MicrosoftClientSecret: os.Getenv("MICROSOFT_CLIENT_SECRET"),
		MicrosoftRedirectURL:  getEnv("MICROSOFT_REDIRECT_URL", "http://localhost:8080/auth/microsoft/callback"),

		SessionSecret:   getEnv("SESSION_SECRET", "change-me-in-production"),
		SessionDuration: getEnvDuration("SESSION_DURATION", 7*24*time.Hour),

		LLMProvider: os.Getenv("LLM_PROVIDER"),

		AnthropicAPIKey:    os.Getenv("ANTHROPIC_API_KEY"),
		AnthropicModel:     getEnv("ANTHROPIC_MODEL", "claude-sonnet-4-20250514"),
		AnthropicMaxTokens: getEnvInt("ANTHROPIC_MAX_TOKENS", 4096),

		OllamaBaseURL: os.Getenv("OLLAMA_BASE_URL"),
		OllamaModel:   getEnv("OLLAMA_MODEL", "qwen2.5:14b"),

		TavilyAPIKey: os.Getenv("TAVILY_API_KEY"),

		GPTResearcherURL:        os.Getenv("GPT_RESEARCHER_URL"),
		GPTResearcherReportType: getEnv("GPT_RESEARCHER_REPORT_TYPE", "deep"),
		GPTResearcherTone:       getEnv("GPT_RESEARCHER_TONE", "Analytical"),
		GPTResearcherSkipLLM:    getEnvBool("GPT_RESEARCHER_SKIP_LLM", false),
		GPTResearcherUseHTTP:    getEnvBool("GPT_RESEARCHER_USE_HTTP", true), // Default to HTTP (more reliable)

		MaxUploadSizeMB: getEnvInt("MAX_UPLOAD_SIZE_MB", 50),

		PushoverUserKey:  os.Getenv("PUSHOVER_USER_KEY"),
		PushoverAPIToken: os.Getenv("PUSHOVER_API_TOKEN"),
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// Validate checks required configuration
func (c *Config) Validate() error {
	// At least one OAuth provider must be configured
	hasGoogle := c.GoogleClientID != "" && c.GoogleClientSecret != ""
	hasGitHub := c.GitHubClientID != "" && c.GitHubClientSecret != ""
	hasMicrosoft := c.MicrosoftClientID != "" && c.MicrosoftClientSecret != ""

	if !hasGoogle && !hasGitHub && !hasMicrosoft {
		return fmt.Errorf("at least one OAuth provider must be configured (Google, GitHub, or Microsoft)")
	}

	return nil
}

// Addr returns the server address
func (c *Config) Addr() string {
	return fmt.Sprintf("%s:%s", c.Host, c.Port)
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intVal, err := strconv.Atoi(value); err == nil {
			return intVal
		}
	}
	return defaultValue
}

func getEnvBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		return value == "true" || value == "1" || value == "yes"
	}
	return defaultValue
}

func getEnvDuration(key string, defaultValue time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		if duration, err := time.ParseDuration(value); err == nil {
			return duration
		}
	}
	return defaultValue
}

// expandPath expands ~ to the home directory
func expandPath(path, homeDir string) string {
	if len(path) > 0 && path[0] == '~' {
		return filepath.Join(homeDir, path[1:])
	}
	return path
}

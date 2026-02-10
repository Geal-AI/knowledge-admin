package llm

import (
	"fmt"
	"strings"
)

// Config holds LLM configuration
type Config struct {
	// Provider selection: "anthropic" or "ollama"
	Provider string

	// Anthropic settings
	AnthropicAPIKey    string
	AnthropicModel     string
	AnthropicMaxTokens int

	// Ollama settings
	OllamaBaseURL string
	OllamaModel   string
}

// NewProcessor creates a new LLM processor from config
// Returns nil if no provider is configured
func NewProcessorFromConfig(cfg Config) (*Processor, error) {
	provider := strings.ToLower(cfg.Provider)

	// Auto-detect provider if not specified
	if provider == "" {
		if cfg.AnthropicAPIKey != "" {
			provider = "anthropic"
		} else if cfg.OllamaBaseURL != "" {
			provider = "ollama"
		} else {
			return nil, nil // No provider configured
		}
	}

	switch provider {
	case "anthropic", "claude":
		if cfg.AnthropicAPIKey == "" {
			return nil, fmt.Errorf("ANTHROPIC_API_KEY is required for anthropic provider")
		}
		p := NewAnthropicProvider(cfg.AnthropicAPIKey, cfg.AnthropicModel, cfg.AnthropicMaxTokens)
		return NewProcessor(p), nil

	case "ollama", "local":
		if cfg.OllamaBaseURL == "" {
			return nil, fmt.Errorf("OLLAMA_BASE_URL is required for ollama provider")
		}
		p := NewOllamaProvider(cfg.OllamaBaseURL, cfg.OllamaModel)
		// Check if Ollama is available
		if !p.IsAvailable() {
			return nil, fmt.Errorf("Ollama server at %s is not reachable", cfg.OllamaBaseURL)
		}
		return NewProcessor(p), nil

	default:
		return nil, fmt.Errorf("unknown LLM provider: %s (supported: anthropic, ollama)", provider)
	}
}

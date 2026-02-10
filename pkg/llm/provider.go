package llm

// Provider is the interface for LLM backends
type Provider interface {
	// Complete sends a prompt and returns the response text
	Complete(prompt string) (string, error)

	// Name returns the provider name for logging
	Name() string
}

// ProcessResult contains structured output from AI processing (legacy single-file)
type ProcessResult struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// KBProcessResult contains comprehensive output for knowledge base integration
type KBProcessResult struct {
	// Documents to create (may be multiple if content is chunked)
	Documents []DocumentResult `json:"documents"`

	// Index updates - entries to add to index/TOC files
	IndexUpdates []IndexUpdate `json:"index_updates,omitempty"`

	// Summary of what was processed
	Summary string `json:"summary"`
}

// DocumentResult represents a single document to create
type DocumentResult struct {
	Path        string   `json:"path"`
	Title       string   `json:"title"`
	Content     string   `json:"content"`
	Tags        []string `json:"tags,omitempty"`
	Category    string   `json:"category,omitempty"`
	RelatedDocs []string `json:"related_docs,omitempty"` // Paths to related existing docs
}

// IndexUpdate represents an update to an index file
type IndexUpdate struct {
	IndexPath   string `json:"index_path"`  // e.g., "README.md" or "topics/index.md"
	Section     string `json:"section"`     // Section heading to add under
	Entry       string `json:"entry"`       // Markdown entry to add (e.g., "- [Title](path)")
	Description string `json:"description"` // Optional description
}

// SearchResultForPrompt is a simplified search result for prompts
type SearchResultForPrompt struct {
	Title   string
	URL     string
	Content string
}

// ExistingDoc represents an existing document in the knowledge base
type ExistingDoc struct {
	Path  string
	Title string
	Tags  []string
}

// Processor wraps an LLM provider with document processing capabilities
type Processor struct {
	provider Provider
}

// NewProcessor creates a new processor with the given provider
func NewProcessor(provider Provider) *Processor {
	return &Processor{provider: provider}
}

// ProcessDocument processes document content and returns organized markdown (legacy)
func (p *Processor) ProcessDocument(content, mimeType, kbStructure string) (*ProcessResult, error) {
	prompt := buildDocumentPrompt(content, mimeType, kbStructure)
	return p.processWithPrompt(prompt)
}

// ProcessDocumentAdvanced processes document with full KB integration
func (p *Processor) ProcessDocumentAdvanced(content, mimeType, kbStructure string, existingDocs []ExistingDoc) (*KBProcessResult, error) {
	prompt := buildAdvancedDocumentPrompt(content, mimeType, kbStructure, existingDocs)
	return p.processAdvancedPrompt(prompt)
}

// ProcessURL processes URL content and returns organized markdown (legacy)
func (p *Processor) ProcessURL(title, content, sourceURL, kbStructure string) (*ProcessResult, error) {
	prompt := buildURLPrompt(title, content, sourceURL, kbStructure)
	return p.processWithPrompt(prompt)
}

// ProcessURLAdvanced processes URL with full KB integration
func (p *Processor) ProcessURLAdvanced(title, content, sourceURL, kbStructure string, existingDocs []ExistingDoc) (*KBProcessResult, error) {
	prompt := buildAdvancedURLPrompt(title, content, sourceURL, kbStructure, existingDocs)
	return p.processAdvancedPrompt(prompt)
}

// Research performs research on a query and returns organized markdown (legacy)
func (p *Processor) Research(query string, searchResults []SearchResultForPrompt, kbStructure string) (*ProcessResult, error) {
	prompt := buildResearchPrompt(query, searchResults, kbStructure)
	return p.processWithPrompt(prompt)
}

// ResearchAdvanced performs research with full KB integration
func (p *Processor) ResearchAdvanced(query string, searchResults []SearchResultForPrompt, kbStructure string, existingDocs []ExistingDoc) (*KBProcessResult, error) {
	prompt := buildAdvancedResearchPrompt(query, searchResults, kbStructure, existingDocs)
	return p.processAdvancedPrompt(prompt)
}

// GenerateCommitMessage generates a commit message for the given changes
func (p *Processor) GenerateCommitMessage(filePath, originalContent, newContent string) (string, error) {
	prompt := buildCommitMessagePrompt(filePath, originalContent, newContent)

	message, err := p.provider.Complete(prompt)
	if err != nil {
		return "", err
	}

	return cleanCommitMessage(message), nil
}

// processWithPrompt sends a processing prompt and parses the JSON response (legacy)
func (p *Processor) processWithPrompt(prompt string) (*ProcessResult, error) {
	response, err := p.provider.Complete(prompt)
	if err != nil {
		return nil, err
	}

	return parseProcessResult(response)
}

// processAdvancedPrompt sends a processing prompt and parses the advanced JSON response
func (p *Processor) processAdvancedPrompt(prompt string) (*KBProcessResult, error) {
	response, err := p.provider.Complete(prompt)
	if err != nil {
		return nil, err
	}

	return parseKBProcessResult(response)
}

// ProviderName returns the name of the underlying provider
func (p *Processor) ProviderName() string {
	return p.provider.Name()
}

// ProviderComplete exposes the underlying provider's Complete method
func (p *Processor) ProviderComplete(prompt string) (string, error) {
	return p.provider.Complete(prompt)
}

// ParseKBProcessResult is exported for use by handlers
func ParseKBProcessResult(response string) (*KBProcessResult, error) {
	return parseKBProcessResult(response)
}

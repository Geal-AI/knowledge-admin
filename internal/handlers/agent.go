package handlers

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/geal-ai/knowledge-admin/internal/database"
	"github.com/geal-ai/knowledge-admin/internal/middleware"
	"github.com/geal-ai/knowledge-admin/pkg/config"
	"github.com/geal-ai/knowledge-admin/pkg/extract"
	"github.com/geal-ai/knowledge-admin/pkg/gitops"
	"github.com/geal-ai/knowledge-admin/pkg/gptresearcher"
	"github.com/geal-ai/knowledge-admin/pkg/llm"
	"github.com/geal-ai/knowledge-admin/pkg/websearch"
	"github.com/go-chi/chi/v5"
)

// AgentHandler handles AI-powered content processing
type AgentHandler struct {
	db            *database.DB
	config        *config.Config
	llm           *llm.Processor
	websearch     *websearch.Client
	gptResearcher *gptresearcher.Client
	taskStore     *TaskStore
}

// NewAgentHandler creates a new agent handler
func NewAgentHandler(db *database.DB, cfg *config.Config, taskStore *TaskStore) *AgentHandler {
	// Create LLM processor from config
	llmProcessor, err := llm.NewProcessorFromConfig(llm.Config{
		Provider:           cfg.LLMProvider,
		AnthropicAPIKey:    cfg.AnthropicAPIKey,
		AnthropicModel:     cfg.AnthropicModel,
		AnthropicMaxTokens: cfg.AnthropicMaxTokens,
		OllamaBaseURL:      cfg.OllamaBaseURL,
		OllamaModel:        cfg.OllamaModel,
	})
	if err != nil {
		slog.Error("failed to create LLM processor", "error", err)
	} else if llmProcessor != nil {
		slog.Info("LLM processor initialized", "provider", llmProcessor.ProviderName())
	}

	var wsClient *websearch.Client
	if cfg.TavilyAPIKey != "" {
		wsClient = websearch.NewClient(cfg.TavilyAPIKey)
	}

	var gptResearcherClient *gptresearcher.Client
	if cfg.GPTResearcherURL != "" {
		gptResearcherClient = gptresearcher.NewClient(cfg.GPTResearcherURL)
		if gptResearcherClient.IsAvailable() {
			slog.Info("Geal Research Assistant service available", "url", cfg.GPTResearcherURL)
		} else {
			slog.Warn("Geal Research Assistant service not reachable", "url", cfg.GPTResearcherURL)
		}
	}

	return &AgentHandler{
		db:            db,
		config:        cfg,
		llm:           llmProcessor,
		websearch:     wsClient,
		gptResearcher: gptResearcherClient,
		taskStore:     taskStore,
	}
}

// AdvancedProcessResponse is the response from advanced processing operations
type AdvancedProcessResponse struct {
	Documents    []DocumentInfo `json:"documents"`
	IndexUpdates int            `json:"index_updates"`
	Summary      string         `json:"summary"`
}

// DocumentInfo represents info about a created document
type DocumentInfo struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

// ProcessFile handles file upload and AI processing
func (h *AgentHandler) ProcessFile(w http.ResponseWriter, r *http.Request) {
	if h.llm == nil {
		http.Error(w, "AI service not configured", http.StatusServiceUnavailable)
		return
	}

	repo, err := h.getRepoWithAccess(r)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	// Parse multipart form (10MB max)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		http.Error(w, "File too large (max 10MB)", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "No file provided", http.StatusBadRequest)
		return
	}
	defer file.Close()

	// Read file content
	content, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, "Failed to read file", http.StatusInternalServerError)
		return
	}

	// Detect content type
	contentType := header.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(content)
	}

	var extractedText string
	var mimeType string

	switch {
	case strings.Contains(contentType, "application/pdf"):
		result, err := extract.ExtractPDFFromBytes(content)
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to extract PDF: %v", err), http.StatusBadRequest)
			return
		}
		extractedText = result.Text
		mimeType = "PDF"

	case strings.Contains(contentType, "image/"):
		extractedText = fmt.Sprintf("[Image: %s]\nBase64: %s", header.Filename, base64.StdEncoding.EncodeToString(content))
		mimeType = "Image"

	case strings.Contains(contentType, "text/") || strings.Contains(contentType, "application/json") || strings.Contains(contentType, "application/xml"):
		extractedText = string(content)
		mimeType = "Text"

	default:
		http.Error(w, fmt.Sprintf("Unsupported file type: %s", contentType), http.StatusBadRequest)
		return
	}

	// Get knowledge base context
	kbStructure := h.getKBStructure(repo.LocalPath)
	existingDocs := h.getExistingDocs(repo.LocalPath)

	// Process with LLM (advanced)
	result, err := h.llm.ProcessDocumentAdvanced(extractedText, mimeType, kbStructure, existingDocs)
	if err != nil {
		slog.Error("AI processing failed", "error", err, "provider", h.llm.ProviderName())
		http.Error(w, fmt.Sprintf("AI processing failed: %v", err), http.StatusInternalServerError)
		return
	}

	// Create all files and update indexes
	response, err := h.processKBResult(repo, result)
	if err != nil {
		slog.Error("Failed to create files", "error", err)
		http.Error(w, fmt.Sprintf("Failed to create files: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// ProcessURLRequest is the request body for URL processing
type ProcessURLRequest struct {
	URL string `json:"url"`
}

// ProcessURL handles URL fetching and AI processing
func (h *AgentHandler) ProcessURL(w http.ResponseWriter, r *http.Request) {
	if h.llm == nil {
		http.Error(w, "AI service not configured", http.StatusServiceUnavailable)
		return
	}

	repo, err := h.getRepoWithAccess(r)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	var req ProcessURLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.URL == "" {
		http.Error(w, "URL is required", http.StatusBadRequest)
		return
	}

	// Extract content from URL
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	urlResult, err := extract.ExtractURL(ctx, req.URL)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to fetch URL: %v", err), http.StatusBadRequest)
		return
	}

	// Get knowledge base context
	kbStructure := h.getKBStructure(repo.LocalPath)
	existingDocs := h.getExistingDocs(repo.LocalPath)

	// Process with LLM (advanced)
	result, err := h.llm.ProcessURLAdvanced(urlResult.Title, urlResult.Content, req.URL, kbStructure, existingDocs)
	if err != nil {
		slog.Error("AI processing failed", "error", err, "provider", h.llm.ProviderName())
		http.Error(w, fmt.Sprintf("AI processing failed: %v", err), http.StatusInternalServerError)
		return
	}

	// Create all files and update indexes
	response, err := h.processKBResult(repo, result)
	if err != nil {
		slog.Error("Failed to create files", "error", err)
		http.Error(w, fmt.Sprintf("Failed to create files: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// ProcessResearchRequest is the request body for research processing
type ProcessResearchRequest struct {
	Query string `json:"query"`
	Async bool   `json:"async,omitempty"` // If true, returns task ID immediately
}

// ProcessResearchResponse is returned when async=true
type ProcessResearchResponse struct {
	TaskID  string `json:"task_id,omitempty"`
	Message string `json:"message,omitempty"`
}

// ProcessResearch handles research queries with web search
func (h *AgentHandler) ProcessResearch(w http.ResponseWriter, r *http.Request) {
	// Check if we have either Geal Research Assistant or local LLM configured
	if h.gptResearcher == nil && h.llm == nil {
		http.Error(w, "AI service not configured", http.StatusServiceUnavailable)
		return
	}

	repo, err := h.getRepoWithAccess(r)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	var req ProcessResearchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Query == "" {
		http.Error(w, "Query is required", http.StatusBadRequest)
		return
	}

	// Default to async for Geal Research Assistant (it takes too long for synchronous)
	if h.gptResearcher != nil && !req.Async {
		req.Async = true // Force async for Geal Research Assistant
	}

	if req.Async && h.taskStore != nil {
		// Create async task and return immediately
		task := h.taskStore.Create("research")
		h.taskStore.UpdateStatus(task.ID, TaskStatusRunning, "Starting research...")

		// Run in background
		go h.runResearchTask(task.ID, repo, req.Query)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(ProcessResearchResponse{
			TaskID:  task.ID,
			Message: "Research started. Poll /api/tasks/" + task.ID + " for status.",
		})
		return
	}

	// Synchronous processing (for local LLM without Geal Research Assistant)
	if h.gptResearcher != nil {
		h.processResearchWithGPTResearcherSync(w, r, repo, req.Query)
		return
	}

	// Fall back to local LLM + web search
	h.processResearchWithLocalLLM(w, r, repo, req.Query)
}

// runResearchTask runs research in the background
func (h *AgentHandler) runResearchTask(taskID string, repo *database.Repo, query string) {
	reportType := gptresearcher.ReportType(h.config.GPTResearcherReportType)
	tone := gptresearcher.Tone(h.config.GPTResearcherTone)

	slog.Info("starting research task",
		"task_id", taskID,
		"query", query,
		"report_type", reportType,
		"tone", tone)

	// Step 1: Call research service
	h.taskStore.UpdateStatus(taskID, TaskStatusRunning, "Researching... (this may take several minutes)")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	result, err := h.gptResearcher.Research(ctx, query, reportType, tone)
	if err != nil {
		slog.Error("Research failed", "task_id", taskID, "error", err)
		h.taskStore.Fail(taskID, fmt.Sprintf("Research failed: %v", err))
		return
	}

	if result.Output == "" {
		slog.Error("Research returned empty output", "task_id", taskID)
		h.taskStore.Fail(taskID, "Research returned empty result")
		return
	}

	slog.Info("Research completed",
		"task_id", taskID,
		"output_length", len(result.Output),
		"sources_count", len(result.Sources))

	// Step 2: Save document
	h.taskStore.UpdateStatus(taskID, TaskStatusRunning, "Saving document...")

	response := h.saveRawResearchSync(repo, query, result.Output, result.Sources)
	if response == nil {
		h.taskStore.Fail(taskID, "Failed to save research document")
		return
	}

	// Step 3: Done - mark complete
	slog.Info("Research task complete",
		"task_id", taskID,
		"document", response.Documents[0].Path)

	h.taskStore.Complete(taskID, response)
}

// processResearchWithGPTResearcherSync uses the external Geal Research Assistant service
func (h *AgentHandler) processResearchWithGPTResearcherSync(w http.ResponseWriter, r *http.Request, repo *database.Repo, query string) {
	reportType := gptresearcher.ReportType(h.config.GPTResearcherReportType)
	tone := gptresearcher.Tone(h.config.GPTResearcherTone)

	slog.Info("using Geal Research Assistant for research",
		"query", query,
		"report_type", reportType,
		"tone", tone)

	// Use a longer timeout for deep research
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()

	// Call Geal Research Assistant with configured report type and tone
	result, err := h.gptResearcher.Research(ctx, query, reportType, tone)
	if err != nil {
		slog.Error("Geal Research Assistant failed", "error", err)
		http.Error(w, fmt.Sprintf("Research failed: %v", err), http.StatusInternalServerError)
		return
	}

	// Convert Geal Research Assistant output to a document
	if result.Output == "" {
		http.Error(w, "Research returned empty result", http.StatusInternalServerError)
		return
	}

	slog.Info("Geal Research Assistant completed, integrating into knowledge base",
		"output_length", len(result.Output),
		"sources_count", len(result.Sources))

	// Stage 2: If we have a local LLM, use it to integrate the research into the KB
	if h.llm != nil {
		h.integrateResearchIntoKB(w, repo, query, result.Output, result.Sources)
		return
	}

	// Fallback: No local LLM, just save the raw research output
	h.saveRawResearch(w, repo, query, result.Output, result.Sources)
}

// integrateResearchIntoKB uses the local LLM to integrate Geal Research Assistant output into the KB
func (h *AgentHandler) integrateResearchIntoKB(w http.ResponseWriter, repo *database.Repo, query, researchContent string, sources []string) {
	slog.Info("integrating research into knowledge base", "query", query)

	// Get knowledge base context
	kbStructure := h.getKBStructure(repo.LocalPath)
	existingDocs := h.getExistingDocs(repo.LocalPath)

	// Format sources for the LLM
	var searchResults []llm.SearchResultForPrompt
	for _, source := range sources {
		searchResults = append(searchResults, llm.SearchResultForPrompt{
			Title:   "Source",
			URL:     source,
			Content: "", // We don't have the content, just the URL
		})
	}

	// Build a prompt that includes the Geal Research Assistant output
	integrationPrompt := h.buildIntegrationPrompt(query, researchContent, sources, kbStructure, existingDocs)

	// Process with local LLM to get KB integration
	response, err := h.llm.ProviderComplete(integrationPrompt)
	if err != nil {
		slog.Error("LLM integration failed, falling back to raw save", "error", err)
		h.saveRawResearch(w, repo, query, researchContent, sources)
		return
	}

	// Parse the LLM response
	result, err := llm.ParseKBProcessResult(response)
	if err != nil {
		slog.Error("Failed to parse LLM integration response, falling back to raw save", "error", err)
		h.saveRawResearch(w, repo, query, researchContent, sources)
		return
	}

	// Create all files and update indexes
	advResponse, err := h.processKBResult(repo, result)
	if err != nil {
		slog.Error("Failed to process KB result", "error", err)
		http.Error(w, fmt.Sprintf("Failed to create files: %v", err), http.StatusInternalServerError)
		return
	}

	// Add integration info to summary
	advResponse.Summary = fmt.Sprintf("Deep research completed with Geal Research Assistant and integrated into knowledge base. %s", advResponse.Summary)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(advResponse); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// buildIntegrationPrompt creates a prompt for integrating Geal Research Assistant output into the KB
func (h *AgentHandler) buildIntegrationPrompt(query, researchContent string, sources []string, kbStructure string, existingDocs []llm.ExistingDoc) string {
	var sourcesText strings.Builder
	if len(sources) > 0 {
		sourcesText.WriteString("SOURCES USED:\n")
		for i, s := range sources {
			sourcesText.WriteString(fmt.Sprintf("%d. %s\n", i+1, s))
		}
	}

	existingDocsText := h.formatExistingDocsForPrompt(existingDocs)

	return fmt.Sprintf(`You are a knowledge base integrator. A deep research report has been generated on the following topic. Your task is to integrate this research into the existing knowledge base with proper organization, cross-linking, and metadata.

RESEARCH QUERY: %s

RESEARCH REPORT:
---
%s
---

%s

KNOWLEDGE BASE STRUCTURE:
%s

EXISTING DOCUMENTS (for cross-linking):
%s

INSTRUCTIONS:
1. PRESERVE ALL CONTENT: This is the most important rule. Keep ALL the valuable research content from the report. Do NOT summarize or condense the content. The full detailed information should be preserved in the output documents.

2. ORGANIZE: Structure the research into a single comprehensive document (or multiple if truly distinct topics). Do NOT create summary/overview documents - keep the full detailed content.

3. CROSS-LINK: Add a "See Also" section at the end linking to related existing docs if any are relevant.

4. PLACEMENT: Place the document in an appropriate directory based on the existing structure.

5. FRONTMATTER: Include YAML frontmatter with:
   - title
   - date (today: %s)
   - tags (include: deep-research, geal-research, and topic-specific tags)
   - category
   - sources (list the source URLs)

6. INDEX UPDATES: Suggest a single entry for README.md or an index file.

7. KEEP IT LONG: The output document should be at least as detailed as the input research. Do not shorten or summarize.

Respond with ONLY valid JSON (no markdown code blocks):

{
  "documents": [
    {
      "path": "topics/category/document-name.md",
      "title": "Document Title",
      "content": "---\ntitle: \"Document Title\"\ndate: %s\ntags:\n  - deep-research\n  - geal-research\n  - topic-tag\ncategory: category-name\nsources:\n  - https://source1.com\n---\n\n# Document Title\n\nContent...\n\n## See Also\n\n- [Related Doc](../path/to/related.md)\n\n## References\n\n- [Source Title](url)",
      "tags": ["deep-research", "geal-research", "topic-tag"],
      "category": "category-name",
      "related_docs": ["path/to/related.md"]
    }
  ],
  "index_updates": [
    {
      "index_path": "README.md",
      "section": "## Research",
      "entry": "- [Document Title](topics/category/document-name.md) - Brief description",
      "description": "Brief description"
    }
  ],
  "summary": "Brief summary of how research was integrated"
}`,
		query,
		truncateForIntegration(researchContent, 50000),
		sourcesText.String(),
		kbStructure,
		existingDocsText,
		time.Now().Format("2006-01-02"),
		time.Now().Format("2006-01-02"),
	)
}

// formatExistingDocsForPrompt formats existing docs for the integration prompt
func (h *AgentHandler) formatExistingDocsForPrompt(docs []llm.ExistingDoc) string {
	if len(docs) == 0 {
		return "(No existing documents)"
	}

	var sb strings.Builder
	for _, doc := range docs {
		sb.WriteString(fmt.Sprintf("- %s: %s", doc.Path, doc.Title))
		if len(doc.Tags) > 0 {
			sb.WriteString(fmt.Sprintf(" [tags: %s]", strings.Join(doc.Tags, ", ")))
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// truncateForIntegration limits content length for integration prompts
func truncateForIntegration(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "\n\n... (content truncated for integration)"
}

// truncateForLog limits string length for logging
func truncateForLog(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// saveRawResearch saves Geal Research Assistant output without LLM integration
func (h *AgentHandler) saveRawResearch(w http.ResponseWriter, repo *database.Repo, query, content string, sources []string) {
	// Generate a filename from the query
	filename := h.generateFilenameFromQuery(query)
	path := filepath.Join("research", filename+".md")

	// Create the document with frontmatter
	formattedContent := h.formatResearchAsMarkdown(query, content, sources)

	// Create the file
	docResult := llm.DocumentResult{
		Path:    path,
		Title:   query,
		Content: formattedContent,
		Tags:    []string{"research", "geal-research", "deep-research"},
	}

	git := gitops.New(repo.LocalPath, repo.GitHubToken)

	createdPath, err := h.createDocument(repo.LocalPath, docResult)
	if err != nil {
		slog.Error("failed to create research document", "error", err)
		http.Error(w, fmt.Sprintf("Failed to create document: %v", err), http.StatusInternalServerError)
		return
	}

	// Commit the file
	commitMsg := fmt.Sprintf("Add deep research: %s", query)
	if err := git.AddAndCommit(filepath.Join(repo.LocalPath, createdPath), commitMsg); err != nil {
		slog.Warn("failed to commit research document", "error", err)
	}

	response := &AdvancedProcessResponse{
		Documents: []DocumentInfo{
			{Path: createdPath, Title: query},
		},
		IndexUpdates: 0,
		Summary:      fmt.Sprintf("Deep research completed using Geal Research Assistant. Created: %s (no LLM integration available)", createdPath),
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// integrateResearchIntoKBSync is the sync version that returns the response instead of writing to HTTP
func (h *AgentHandler) integrateResearchIntoKBSync(taskID string, repo *database.Repo, query, researchContent string, sources []string) *AdvancedProcessResponse {
	slog.Info("integrating research into knowledge base (sync)", "query", query)

	// Get knowledge base context
	kbStructure := h.getKBStructure(repo.LocalPath)
	existingDocs := h.getExistingDocs(repo.LocalPath)

	// Build a prompt that includes the Geal Research Assistant output
	integrationPrompt := h.buildIntegrationPrompt(query, researchContent, sources, kbStructure, existingDocs)

	// Update progress before LLM call (this can take a while)
	if taskID != "" && h.taskStore != nil {
		h.taskStore.UpdateStatus(taskID, TaskStatusRunning, "Processing with local AI model...")
	}

	// Process with local LLM to get KB integration
	response, err := h.llm.ProviderComplete(integrationPrompt)
	if err != nil {
		slog.Error("LLM integration failed", "error", err)
		return nil
	}

	if taskID != "" && h.taskStore != nil {
		h.taskStore.UpdateStatus(taskID, TaskStatusRunning, "Organizing documents...")
	}

	// Parse the LLM response
	result, err := llm.ParseKBProcessResult(response)
	if err != nil {
		slog.Error("Failed to parse LLM integration response", "error", err)
		return nil
	}

	if taskID != "" && h.taskStore != nil {
		h.taskStore.UpdateStatus(taskID, TaskStatusRunning, "Saving documents to knowledge base...")
	}

	// Create all files and update indexes
	advResponse, err := h.processKBResult(repo, result)
	if err != nil {
		slog.Error("Failed to process KB result", "error", err)
		return nil
	}

	// Add integration info to summary
	advResponse.Summary = fmt.Sprintf("Deep research completed with Geal Research Assistant and integrated into knowledge base. %s", advResponse.Summary)
	return advResponse
}

// saveRawResearchSync is the sync version that returns the response instead of writing to HTTP
func (h *AgentHandler) saveRawResearchSync(repo *database.Repo, query, content string, sources []string) *AdvancedProcessResponse {
	slog.Debug("saveRawResearchSync called",
		"query", query,
		"content_length", len(content),
		"content_preview", truncateForLog(content, 300),
		"sources_count", len(sources))

	// Generate a filename from the query
	filename := h.generateFilenameFromQuery(query)
	path := filepath.Join("research", filename+".md")

	// Create the document with frontmatter
	formattedContent := h.formatResearchAsMarkdown(query, content, sources)

	slog.Debug("formatted content",
		"formatted_length", len(formattedContent),
		"formatted_preview", truncateForLog(formattedContent, 500))

	// Create the file
	docResult := llm.DocumentResult{
		Path:    path,
		Title:   query,
		Content: formattedContent,
		Tags:    []string{"research", "geal-research", "deep-research"},
	}

	git := gitops.New(repo.LocalPath, repo.GitHubToken)

	createdPath, err := h.createDocument(repo.LocalPath, docResult)
	if err != nil {
		slog.Error("failed to create research document", "error", err)
		return nil
	}

	// Commit the file
	commitMsg := fmt.Sprintf("Add deep research: %s", query)
	if err := git.AddAndCommit(filepath.Join(repo.LocalPath, createdPath), commitMsg); err != nil {
		slog.Warn("failed to commit research document", "error", err)
	}

	return &AdvancedProcessResponse{
		Documents: []DocumentInfo{
			{Path: createdPath, Title: query},
		},
		IndexUpdates: 0,
		Summary:      fmt.Sprintf("Deep research completed using Geal Research Assistant. Created: %s", createdPath),
	}
}

// enhanceWithCrossLinks uses the LLM to add cross-links and index entries without modifying content
func (h *AgentHandler) enhanceWithCrossLinks(taskID string, repo *database.Repo, docPath string, query string) {
	existingDocs := h.getExistingDocs(repo.LocalPath)
	if len(existingDocs) == 0 {
		slog.Info("no existing documents to cross-link with")
		return
	}

	// Build a simple prompt for cross-linking
	prompt := h.buildCrossLinkPrompt(docPath, query, existingDocs)

	// Call LLM for cross-link suggestions
	response, err := h.llm.ProviderComplete(prompt)
	if err != nil {
		slog.Warn("failed to get cross-link suggestions", "error", err)
		return
	}

	// Parse the response
	var result struct {
		SeeAlso      []string `json:"see_also"`       // Paths to related docs
		IndexEntry   string   `json:"index_entry"`    // Entry to add to README
		IndexSection string   `json:"index_section"`  // Section in README
	}
	if err := json.Unmarshal([]byte(response), &result); err != nil {
		// Try to extract JSON from response
		start := strings.Index(response, "{")
		end := strings.LastIndex(response, "}")
		if start >= 0 && end > start {
			if err := json.Unmarshal([]byte(response[start:end+1]), &result); err != nil {
				slog.Warn("failed to parse cross-link response", "error", err)
				return
			}
		} else {
			slog.Warn("failed to parse cross-link response", "error", err)
			return
		}
	}

	git := gitops.New(repo.LocalPath, repo.GitHubToken)
	var filesModified []string

	// Add "See Also" section to the research document
	if len(result.SeeAlso) > 0 {
		fullPath := filepath.Join(repo.LocalPath, docPath)
		content, err := os.ReadFile(fullPath)
		if err == nil {
			// Check if See Also section already exists
			if !strings.Contains(string(content), "## See Also") {
				var seeAlso strings.Builder
				seeAlso.WriteString("\n\n## See Also\n\n")
				for _, relatedPath := range result.SeeAlso {
					// Find the title for this path
					title := filepath.Base(relatedPath)
					for _, doc := range existingDocs {
						if doc.Path == relatedPath {
							title = doc.Title
							break
						}
					}
					// Calculate relative path
					relPath, _ := filepath.Rel(filepath.Dir(docPath), relatedPath)
					seeAlso.WriteString(fmt.Sprintf("- [%s](%s)\n", title, relPath))
				}

				newContent := string(content) + seeAlso.String()
				if err := os.WriteFile(fullPath, []byte(newContent), 0644); err == nil {
					filesModified = append(filesModified, fullPath)
					slog.Info("added See Also section", "path", docPath, "links", len(result.SeeAlso))
				}
			}
		}
	}

	// Add index entry if provided
	if result.IndexEntry != "" {
		indexPath := filepath.Join(repo.LocalPath, "README.md")
		if _, err := os.Stat(indexPath); err == nil {
			section := result.IndexSection
			if section == "" {
				section = "## Research"
			}
			update := llm.IndexUpdate{
				IndexPath: "README.md",
				Section:   section,
				Entry:     result.IndexEntry,
			}
			if err := h.applyIndexUpdate(repo.LocalPath, update); err == nil {
				filesModified = append(filesModified, indexPath)
				slog.Info("added index entry", "section", section)
			}
		}
	}

	// Commit the enhancements
	if len(filesModified) > 0 {
		commitMsg := fmt.Sprintf("Add cross-links for research: %s", query)
		for _, f := range filesModified {
			if err := git.AddAndCommit(f, commitMsg); err != nil {
				slog.Warn("failed to commit enhancement", "file", f, "error", err)
			}
		}
	}
}

// buildCrossLinkPrompt creates a simple prompt for cross-linking
func (h *AgentHandler) buildCrossLinkPrompt(docPath string, query string, existingDocs []llm.ExistingDoc) string {
	var docsText strings.Builder
	for _, doc := range existingDocs {
		if doc.Path == docPath {
			continue // Skip the document we just created
		}
		docsText.WriteString(fmt.Sprintf("- %s: %s", doc.Path, doc.Title))
		if len(doc.Tags) > 0 {
			docsText.WriteString(fmt.Sprintf(" [tags: %s]", strings.Join(doc.Tags, ", ")))
		}
		docsText.WriteString("\n")
	}

	return fmt.Sprintf(`A new research document was created:
Path: %s
Topic: %s

Here are the existing documents in the knowledge base:
%s

Your task is to identify which existing documents are related to this new research and should be cross-linked.

Respond with ONLY valid JSON:
{
  "see_also": ["path/to/related1.md", "path/to/related2.md"],
  "index_entry": "- [%s](research/%s) - Brief one-line description",
  "index_section": "## Research"
}

Rules:
- Only include truly related documents in see_also (max 5)
- If no documents are related, use an empty array []
- The index_entry should be a markdown list item linking to the new document
- Keep the description brief (under 100 characters)`,
		docPath,
		query,
		docsText.String(),
		query,
		filepath.Base(docPath),
	)
}

// processResearchWithLocalLLM uses the built-in LLM and web search
func (h *AgentHandler) processResearchWithLocalLLM(w http.ResponseWriter, r *http.Request, repo *database.Repo, query string) {
	if h.llm == nil {
		http.Error(w, "AI service not configured", http.StatusServiceUnavailable)
		return
	}

	slog.Info("using local LLM for research", "query", query, "provider", h.llm.ProviderName())

	// Perform web search if configured
	var searchResults []llm.SearchResultForPrompt
	if h.websearch != nil && h.websearch.IsConfigured() {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()

		wsResults, err := h.websearch.Search(ctx, query, 5)
		if err != nil {
			slog.Warn("Web search failed, continuing without results", "error", err)
		} else {
			for _, res := range wsResults.Results {
				searchResults = append(searchResults, llm.SearchResultForPrompt{
					Title:   res.Title,
					URL:     res.URL,
					Content: res.Content,
				})
			}
		}
	}

	// Get knowledge base context
	kbStructure := h.getKBStructure(repo.LocalPath)
	existingDocs := h.getExistingDocs(repo.LocalPath)

	// Process with LLM (advanced)
	result, err := h.llm.ResearchAdvanced(query, searchResults, kbStructure, existingDocs)
	if err != nil {
		slog.Error("AI processing failed", "error", err, "provider", h.llm.ProviderName())
		http.Error(w, fmt.Sprintf("AI processing failed: %v", err), http.StatusInternalServerError)
		return
	}

	// Create all files and update indexes
	response, err := h.processKBResult(repo, result)
	if err != nil {
		slog.Error("Failed to create files", "error", err)
		http.Error(w, fmt.Sprintf("Failed to create files: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// generateFilenameFromQuery creates a safe filename from a research query
func (h *AgentHandler) generateFilenameFromQuery(query string) string {
	// Lowercase and replace spaces with hyphens
	filename := strings.ToLower(query)
	filename = strings.ReplaceAll(filename, " ", "-")

	// Remove or replace special characters
	var result strings.Builder
	for _, r := range filename {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			result.WriteRune(r)
		}
	}

	filename = result.String()

	// Collapse multiple hyphens
	for strings.Contains(filename, "--") {
		filename = strings.ReplaceAll(filename, "--", "-")
	}

	// Trim hyphens from ends
	filename = strings.Trim(filename, "-")

	// Limit length
	if len(filename) > 50 {
		filename = filename[:50]
	}

	// Add timestamp to avoid collisions
	filename = fmt.Sprintf("%s-%d", filename, time.Now().Unix())

	return filename
}

// formatResearchAsMarkdown formats Geal Research Assistant output with frontmatter
func (h *AgentHandler) formatResearchAsMarkdown(query, content string, sources []string) string {
	var sb strings.Builder

	reportType := h.config.GPTResearcherReportType
	tone := h.config.GPTResearcherTone

	// Add frontmatter
	sb.WriteString("---\n")
	sb.WriteString(fmt.Sprintf("title: \"%s\"\n", strings.ReplaceAll(query, "\"", "'")))
	sb.WriteString(fmt.Sprintf("date: %s\n", time.Now().Format("2006-01-02")))
	sb.WriteString("tags:\n")
	sb.WriteString(fmt.Sprintf("  - %s-research\n", reportType))
	sb.WriteString("  - geal-research\n")
	sb.WriteString(fmt.Sprintf("report_type: %s\n", reportType))
	sb.WriteString(fmt.Sprintf("tone: %s\n", strings.ToLower(tone)))

	// Add sources to frontmatter
	if len(sources) > 0 {
		sb.WriteString("sources:\n")
		for _, source := range sources {
			sb.WriteString(fmt.Sprintf("  - %s\n", source))
		}
	}
	sb.WriteString("---\n\n")

	// Add the content
	sb.WriteString(content)

	// Add sources section if available (also in body for readability)
	if len(sources) > 0 {
		sb.WriteString("\n\n## References\n\n")
		for _, source := range sources {
			sb.WriteString(fmt.Sprintf("- <%s>\n", source))
		}
	}

	return sb.String()
}

// processKBResult creates all documents and applies index updates
func (h *AgentHandler) processKBResult(repo *database.Repo, result *llm.KBProcessResult) (*AdvancedProcessResponse, error) {
	var createdDocs []DocumentInfo
	var filesToCommit []string

	git := gitops.New(repo.LocalPath, repo.GitHubToken)

	// Create each document
	for _, doc := range result.Documents {
		path, err := h.createDocument(repo.LocalPath, doc)
		if err != nil {
			slog.Error("Failed to create document", "path", doc.Path, "error", err)
			continue
		}
		createdDocs = append(createdDocs, DocumentInfo{
			Path:  path,
			Title: doc.Title,
		})
		filesToCommit = append(filesToCommit, filepath.Join(repo.LocalPath, path))
	}

	// Apply index updates
	indexUpdatesApplied := 0
	for _, update := range result.IndexUpdates {
		if err := h.applyIndexUpdate(repo.LocalPath, update); err != nil {
			slog.Warn("Failed to apply index update", "path", update.IndexPath, "error", err)
			continue
		}
		indexUpdatesApplied++
		filesToCommit = append(filesToCommit, filepath.Join(repo.LocalPath, update.IndexPath))
	}

	// Commit all changes
	if len(filesToCommit) > 0 {
		commitMsg := fmt.Sprintf("Add %d document(s) via AI agent", len(createdDocs))
		if indexUpdatesApplied > 0 {
			commitMsg += fmt.Sprintf(" + update %d index(es)", indexUpdatesApplied)
		}
		for _, f := range filesToCommit {
			if err := git.AddAndCommit(f, commitMsg); err != nil {
				slog.Warn("Failed to commit", "file", f, "error", err)
			}
		}
	}

	return &AdvancedProcessResponse{
		Documents:    createdDocs,
		IndexUpdates: indexUpdatesApplied,
		Summary:      result.Summary,
	}, nil
}

// createDocument creates a single document file
func (h *AgentHandler) createDocument(basePath string, doc llm.DocumentResult) (string, error) {
	path := strings.TrimPrefix(doc.Path, "/")
	if !strings.HasSuffix(path, ".md") {
		path += ".md"
	}

	fullPath := filepath.Join(basePath, path)

	// Security check
	if !isPathWithin(fullPath, basePath) {
		return "", fmt.Errorf("invalid path: outside repository")
	}

	// Handle existing files
	originalPath := path
	counter := 1
	for {
		if _, err := os.Stat(fullPath); os.IsNotExist(err) {
			break
		}
		ext := filepath.Ext(originalPath)
		base := strings.TrimSuffix(originalPath, ext)
		path = fmt.Sprintf("%s-%d%s", base, counter, ext)
		fullPath = filepath.Join(basePath, path)
		counter++
		if counter > 100 {
			return "", fmt.Errorf("too many files with similar names")
		}
	}

	// Create directory
	if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
		return "", fmt.Errorf("failed to create directory: %w", err)
	}

	// Write file
	if err := os.WriteFile(fullPath, []byte(doc.Content), 0644); err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}

	slog.Info("Created document", "path", path, "title", doc.Title, "tags", doc.Tags)
	return path, nil
}

// applyIndexUpdate adds an entry to an index file
func (h *AgentHandler) applyIndexUpdate(basePath string, update llm.IndexUpdate) error {
	indexPath := filepath.Join(basePath, update.IndexPath)

	// Read existing content
	content, err := os.ReadFile(indexPath)
	if err != nil {
		if os.IsNotExist(err) {
			// Create new index file
			newContent := fmt.Sprintf("# Index\n\n%s\n\n%s\n", update.Section, update.Entry)
			return os.WriteFile(indexPath, []byte(newContent), 0644)
		}
		return err
	}

	// Find the section and add entry
	lines := strings.Split(string(content), "\n")
	var newLines []string
	sectionFound := false
	entryAdded := false

	for i, line := range lines {
		newLines = append(newLines, line)

		// Check if this is our target section
		if strings.TrimSpace(line) == update.Section {
			sectionFound = true
			continue
		}

		// If we're in the section and hit the next section or end, add entry
		if sectionFound && !entryAdded {
			// Check if next line is a new section or we're at end
			isEndOfSection := i == len(lines)-1 ||
				(len(lines[i]) > 0 && lines[i][0] == '#') ||
				(i+1 < len(lines) && len(lines[i+1]) > 0 && lines[i+1][0] == '#')

			if isEndOfSection || strings.TrimSpace(line) == "" {
				// Check if entry already exists
				if !strings.Contains(string(content), update.Entry) {
					newLines = append(newLines, update.Entry)
					entryAdded = true
				}
			}
		}
	}

	// If section not found, add it at the end
	if !sectionFound {
		newLines = append(newLines, "", update.Section, update.Entry)
	}

	return os.WriteFile(indexPath, []byte(strings.Join(newLines, "\n")), 0644)
}

// getExistingDocs extracts document info from the knowledge base
func (h *AgentHandler) getExistingDocs(basePath string) []llm.ExistingDoc {
	var docs []llm.ExistingDoc

	filepath.WalkDir(basePath, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}

		// Skip hidden files
		if strings.HasPrefix(d.Name(), ".") {
			return nil
		}

		// Only process markdown files
		if !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}

		relPath, _ := filepath.Rel(basePath, path)

		// Extract title and tags from file
		title, tags := h.extractDocMetadata(path)
		if title == "" {
			title = strings.TrimSuffix(d.Name(), ".md")
		}

		docs = append(docs, llm.ExistingDoc{
			Path:  relPath,
			Title: title,
			Tags:  tags,
		})

		return nil
	})

	// Limit to prevent huge prompts
	if len(docs) > 50 {
		docs = docs[:50]
	}

	return docs
}

// extractDocMetadata extracts title and tags from a markdown file
func (h *AgentHandler) extractDocMetadata(path string) (string, []string) {
	file, err := os.Open(path)
	if err != nil {
		return "", nil
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	var title string
	var tags []string
	inFrontmatter := false
	inTags := false

	lineCount := 0
	for scanner.Scan() && lineCount < 30 {
		line := scanner.Text()
		lineCount++

		// Check for frontmatter
		if line == "---" {
			if !inFrontmatter {
				inFrontmatter = true
				continue
			} else {
				inFrontmatter = false
				continue
			}
		}

		if inFrontmatter {
			// Extract tags
			if strings.HasPrefix(line, "tags:") {
				inTags = true
				continue
			}
			if inTags {
				if strings.HasPrefix(line, "  - ") {
					tag := strings.TrimPrefix(line, "  - ")
					tags = append(tags, strings.TrimSpace(tag))
				} else if !strings.HasPrefix(line, "  ") {
					inTags = false
				}
			}
		}

		// Extract title from first H1
		if title == "" && strings.HasPrefix(line, "# ") {
			title = strings.TrimPrefix(line, "# ")
		}
	}

	return title, tags
}

// Helper: get repo and verify access
func (h *AgentHandler) getRepoWithAccess(r *http.Request) (*database.Repo, error) {
	user := middleware.GetUser(r.Context())
	repoID := chi.URLParam(r, "id")

	hasAccess, err := h.db.HasRepoAccess(repoID, user.ID)
	if err != nil || !hasAccess {
		return nil, err
	}

	repo, err := h.db.GetRepoByID(repoID)
	if err != nil {
		return nil, err
	}

	repo.LocalPath = expandHomePath(repo.LocalPath)
	return repo, nil
}

// Helper: get knowledge base structure as a string for AI context
func (h *AgentHandler) getKBStructure(basePath string) string {
	var structure strings.Builder
	structure.WriteString("Directory structure:\n")

	filepath.WalkDir(basePath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		relPath, _ := filepath.Rel(basePath, path)
		if relPath == "." {
			return nil
		}

		depth := strings.Count(relPath, string(filepath.Separator))
		indent := strings.Repeat("  ", depth)

		if d.IsDir() {
			structure.WriteString(fmt.Sprintf("%s%s/\n", indent, d.Name()))
		} else if strings.HasSuffix(d.Name(), ".md") {
			structure.WriteString(fmt.Sprintf("%s%s\n", indent, d.Name()))
		}

		return nil
	})

	result := structure.String()
	if result == "Directory structure:\n" {
		return "(Empty knowledge base)"
	}

	return result
}

// Regex for extracting links from markdown
var linkRegex = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

package gptresearcher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

// Client is a Geal Research Assistant API client
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient creates a new Geal Research Assistant client
func NewClient(baseURL string) *Client {
	// Ensure URL doesn't have trailing slash
	baseURL = strings.TrimSuffix(baseURL, "/")

	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 10 * time.Minute, // Research can take a while
		},
	}
}

// ReportType represents the type of research report
type ReportType string

const (
	ReportTypeSummary   ReportType = "research_report"
	ReportTypeDetailed  ReportType = "detailed_report"
	ReportTypeResource  ReportType = "resource_report"
	ReportTypeDeep      ReportType = "deep"
	ReportTypeSubtopic  ReportType = "subtopic_report"
)

// ReportSource represents where to search for information
type ReportSource string

const (
	SourceWeb       ReportSource = "web"
	SourceDocuments ReportSource = "local"
	SourceHybrid    ReportSource = "hybrid"
)

// Tone represents the writing tone for the report
type Tone string

const (
	ToneObjective   Tone = "Objective"
	ToneFormal      Tone = "Formal"
	ToneAnalytical  Tone = "Analytical"
	TonePersuasive  Tone = "Persuasive"
	ToneInformative Tone = "Informative"
)

// ResearchRequest represents a request to generate a research report
type ResearchRequest struct {
	Task                 string `json:"task"`
	ReportType           string `json:"report_type"`
	ReportSource         string `json:"report_source"`
	Tone                 string `json:"tone"`
	RepoName             string `json:"repo_name"`
	BranchName           string `json:"branch_name"`
	GenerateInBackground bool   `json:"generate_in_background"`
}

// ResearchResponse represents the response from a research request
type ResearchResponse struct {
	// For background generation
	Message    string `json:"message,omitempty"`
	ResearchID string `json:"research_id,omitempty"`

	// For synchronous generation - try multiple possible field names
	Output  string   `json:"output,omitempty"`
	Report  string   `json:"report,omitempty"`
	Content string   `json:"content,omitempty"`
	Answer  string   `json:"answer,omitempty"`
	Result  string   `json:"result,omitempty"`
	Sources []string `json:"sources,omitempty"`

	Metadata struct {
		ResearchID string `json:"research_id,omitempty"`
		Task       string `json:"task,omitempty"`
		ReportType string `json:"report_type,omitempty"`
	} `json:"metadata,omitempty"`
}

// GetContent returns the research content from whichever field contains it
func (r *ResearchResponse) GetContent() string {
	if r.Output != "" {
		return r.Output
	}
	if r.Report != "" {
		return r.Report
	}
	if r.Content != "" {
		return r.Content
	}
	if r.Answer != "" {
		return r.Answer
	}
	if r.Result != "" {
		return r.Result
	}
	return ""
}

// Report represents a stored research report
type Report struct {
	ID           string        `json:"id"`
	Question     string        `json:"question"`
	Answer       string        `json:"answer"`
	OrderedData  []interface{} `json:"orderedData"`
	ChatMessages []interface{} `json:"chatMessages"`
	Timestamp    int64         `json:"timestamp"`
}

// Research performs a research query and returns the report
func (c *Client) Research(ctx context.Context, query string, reportType ReportType, tone Tone) (*ResearchResponse, error) {
	req := ResearchRequest{
		Task:                 query,
		ReportType:           string(reportType),
		ReportSource:         string(SourceWeb),
		Tone:                 string(tone),
		RepoName:             "",     // Not using git features
		BranchName:           "",     // Not using git features
		GenerateInBackground: false, // We want synchronous response
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	slog.Info("sending research request to Geal Research Assistant",
		"url", c.baseURL+"/report/",
		"query", query,
		"report_type", reportType,
		"tone", tone)

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/report/", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	// Check for error status codes
	if resp.StatusCode != http.StatusOK {
		// Detect Cloudflare or proxy error pages
		if strings.Contains(string(respBody), "cloudflare") || strings.Contains(string(respBody), "<!DOCTYPE") {
			return nil, fmt.Errorf("Geal Research Assistant unavailable (status %d) - the service may be overloaded or timing out", resp.StatusCode)
		}
		return nil, fmt.Errorf("Geal Research Assistant returned status %d: %s", resp.StatusCode, truncateError(string(respBody), 200))
	}

	// Check Content-Type to ensure we got JSON
	contentType := resp.Header.Get("Content-Type")
	if !strings.Contains(contentType, "application/json") {
		// Check if response looks like HTML (error page)
		bodyStr := string(respBody)
		if strings.Contains(bodyStr, "<!DOCTYPE") || strings.Contains(bodyStr, "<html") || strings.Contains(bodyStr, "cloudflare") {
			return nil, fmt.Errorf("Geal Research Assistant returned an error page instead of JSON - the service may be overloaded or timing out")
		}
	}

	var result ResearchResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		// Check if response looks like HTML (error page)
		bodyStr := string(respBody)
		if strings.Contains(bodyStr, "<!DOCTYPE") || strings.Contains(bodyStr, "<html") {
			return nil, fmt.Errorf("Geal Research Assistant returned HTML instead of JSON - the service may have encountered an error")
		}
		return nil, fmt.Errorf("failed to parse Geal Research Assistant response: %w", err)
	}

	// Debug log the raw response structure
	slog.Debug("Geal Research Assistant raw response",
		"body_length", len(respBody),
		"body_preview", truncateError(string(respBody), 500))

	// Get content from whichever field has it
	content := result.GetContent()

	// Validate we got actual content
	if content == "" && result.Message == "" {
		slog.Error("Geal Research Assistant returned empty response",
			"output", result.Output,
			"report", result.Report,
			"content", result.Content,
			"answer", result.Answer,
			"result", result.Result,
			"message", result.Message,
			"raw_body_preview", truncateError(string(respBody), 300))
		return nil, fmt.Errorf("Geal Research Assistant returned empty response - check server logs for details")
	}

	// Store the content in Output for consistent access
	if result.Output == "" && content != "" {
		result.Output = content
	}

	slog.Info("received research response from Geal Research Assistant",
		"research_id", result.ResearchID,
		"output_length", len(result.Output))

	return &result, nil
}

// truncateError truncates an error message to a maximum length
func truncateError(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// ResearchAsync starts a background research task and returns the research ID
func (c *Client) ResearchAsync(ctx context.Context, query string, reportType ReportType, tone Tone) (string, error) {
	req := ResearchRequest{
		Task:                 query,
		ReportType:           string(reportType),
		ReportSource:         string(SourceWeb),
		Tone:                 string(tone),
		RepoName:             "",   // Not using git features
		BranchName:           "",   // Not using git features
		GenerateInBackground: true,
	}

	body, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/report/", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Geal Research Assistant returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var result ResearchResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("failed to parse response: %w", err)
	}

	return result.ResearchID, nil
}

// GetReport retrieves a report by its research ID
func (c *Client) GetReport(ctx context.Context, researchID string) (*Report, error) {
	url := fmt.Sprintf("%s/api/reports/%s", c.baseURL, researchID)

	httpReq, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("report not found")
	}

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("Geal Research Assistant returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var report Report
	if err := json.NewDecoder(resp.Body).Decode(&report); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	return &report, nil
}

// IsAvailable checks if the Geal Research Assistant service is reachable
func (c *Client) IsAvailable() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", c.baseURL+"/", nil)
	if err != nil {
		return false
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}

// ProgressUpdate represents a progress update from the research process
type ProgressUpdate struct {
	Type    string `json:"type"`              // logs, path, report, error
	Content string `json:"content,omitempty"` // Human-readable progress message
	Output  string `json:"output,omitempty"`  // Detailed output
	Report  string `json:"report,omitempty"`  // Final report content
}

// ProgressCallback is called with progress updates during research
type ProgressCallback func(update ProgressUpdate)

// ResearchWithProgress performs research using WebSocket for real-time progress updates
func (c *Client) ResearchWithProgress(ctx context.Context, query string, reportType ReportType, tone Tone, onProgress ProgressCallback) (*ResearchResponse, error) {
	// Convert HTTP URL to WebSocket URL
	wsURL := c.baseURL
	wsURL = strings.Replace(wsURL, "https://", "wss://", 1)
	wsURL = strings.Replace(wsURL, "http://", "ws://", 1)
	wsURL = wsURL + "/ws"

	slog.Info("connecting to research service via WebSocket",
		"url", wsURL,
		"query", query,
		"report_type", reportType,
		"tone", tone)

	// Parse the URL
	u, err := url.Parse(wsURL)
	if err != nil {
		return nil, fmt.Errorf("invalid WebSocket URL: %w", err)
	}

	// Connect with timeout
	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}

	conn, _, err := dialer.DialContext(ctx, u.String(), nil)
	if err != nil {
		slog.Warn("WebSocket connection failed, falling back to HTTP", "error", err, "ws_url", u.String())
		// Fall back to regular HTTP request
		result, err := c.Research(ctx, query, reportType, tone)
		if err != nil {
			return nil, err
		}
		slog.Info("HTTP fallback completed", "output_length", len(result.Output))
		return result, nil
	}
	defer conn.Close()

	slog.Info("WebSocket connected successfully", "url", u.String())

	// Send start command
	startCmd := struct {
		Task         string `json:"task"`
		ReportType   string `json:"report_type"`
		ReportSource string `json:"report_source"`
		Tone         string `json:"tone"`
	}{
		Task:         query,
		ReportType:   string(reportType),
		ReportSource: string(SourceWeb),
		Tone:         string(tone),
	}

	startJSON, err := json.Marshal(startCmd)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal start command: %w", err)
	}

	// Send "start {json}" command
	if err := conn.WriteMessage(websocket.TextMessage, []byte("start "+string(startJSON))); err != nil {
		return nil, fmt.Errorf("failed to send start command: %w", err)
	}

	if onProgress != nil {
		onProgress(ProgressUpdate{
			Type:    "logs",
			Content: "Research started...",
		})
	}

	// Read messages until we get the final report or an error
	var reportChunks []string // Accumulate report chunks
	var sources []string
	var reportComplete bool

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		// Set read deadline
		conn.SetReadDeadline(time.Now().Add(5 * time.Minute))

		_, message, err := conn.ReadMessage()
		if err != nil {
			// Normal close or any close after report is complete is OK
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				slog.Debug("WebSocket closed normally", "chunks", len(reportChunks), "report_complete", reportComplete)
				break
			}
			// If we already have report chunks or got a report_complete message, connection close is expected
			if len(reportChunks) > 0 || reportComplete {
				slog.Debug("WebSocket closed after completion signal", "chunks", len(reportChunks), "report_complete", reportComplete)
				break
			}
			// Check for EOF or timeout which happens on normal close
			errStr := err.Error()
			if strings.Contains(errStr, "EOF") || strings.Contains(errStr, "close") || strings.Contains(errStr, "timeout") {
				if len(reportChunks) > 0 || reportComplete {
					slog.Debug("WebSocket read ended", "chunks", len(reportChunks), "report_complete", reportComplete, "error", errStr)
					break
				}
			}
			return nil, fmt.Errorf("WebSocket read error: %w", err)
		}

		// Parse the message
		var msg map[string]interface{}
		if err := json.Unmarshal(message, &msg); err != nil {
			slog.Debug("received non-JSON message", "message", string(message))
			continue
		}

		msgType, _ := msg["type"].(string)
		content, _ := msg["content"].(string)
		output, _ := msg["output"].(string)

		// Log all message fields for debugging
		var fields []string
		for k, v := range msg {
			if str, ok := v.(string); ok {
				fields = append(fields, fmt.Sprintf("%s(%d)", k, len(str)))
			} else {
				fields = append(fields, k)
			}
		}
		slog.Debug("WebSocket message received",
			"type", msgType,
			"fields", strings.Join(fields, ", "),
			"content_len", len(content),
			"output_len", len(output))

		// Handle different message types
		switch msgType {
		case "logs":
			if onProgress != nil {
				progressMsg := content
				if progressMsg == "" {
					progressMsg = output
				}
				// Clean up the message for display
				progressMsg = cleanProgressMessage(progressMsg)
				if progressMsg != "" {
					onProgress(ProgressUpdate{
						Type:    "logs",
						Content: progressMsg,
						Output:  output,
					})
				}
				// Check if this is a completion message
				lowerContent := strings.ToLower(content)
				if strings.Contains(lowerContent, "report_written") ||
					strings.Contains(lowerContent, "report_complete") ||
					strings.Contains(lowerContent, "research_complete") {
					reportComplete = true
					slog.Info("received completion signal", "content", content, "chunks_collected", len(reportChunks))
				}
			}

		case "report":
			// Report chunks are streamed - accumulate them
			if output != "" {
				reportChunks = append(reportChunks, output)
			} else if report, ok := msg["report"].(string); ok && report != "" {
				reportChunks = append(reportChunks, report)
			}
			// Extract sources if present
			if srcList, ok := msg["sources"].([]interface{}); ok {
				for _, s := range srcList {
					if src, ok := s.(string); ok {
						sources = append(sources, src)
					}
				}
			}

		case "path":
			// Report paths (PDF, DOCX, etc) - we can ignore these

		case "error":
			errMsg := content
			if errMsg == "" {
				errMsg = output
			}
			return nil, fmt.Errorf("research error: %s", errMsg)
		}

		// Extract sources if present in any message type
		if srcList, ok := msg["sources"].([]interface{}); ok && len(sources) == 0 {
			for _, s := range srcList {
				if src, ok := s.(string); ok {
					sources = append(sources, src)
				}
			}
		}

		// Break when we've received the completion signal AND have accumulated report chunks
		if reportComplete && len(reportChunks) > 0 {
			slog.Info("breaking loop - report complete", "chunks", len(reportChunks))
			break
		}
	}

	// Assemble the final report from chunks
	finalReport := strings.Join(reportChunks, "")

	slog.Info("WebSocket loop ended",
		"chunks_count", len(reportChunks),
		"final_report_length", len(finalReport),
		"report_complete", reportComplete,
		"sources_count", len(sources))

	if finalReport == "" {
		if reportComplete {
			slog.Warn("research signaled complete but no report chunks received")
			return nil, fmt.Errorf("research completed but report content was not received - please try again")
		}
		return nil, fmt.Errorf("no report received from research service")
	}

	slog.Info("research WebSocket completed successfully",
		"report_length", len(finalReport),
		"report_preview", truncateError(finalReport, 300),
		"sources_count", len(sources))

	if onProgress != nil {
		onProgress(ProgressUpdate{
			Type:    "logs",
			Content: "Research complete! Processing results...",
		})
	}

	return &ResearchResponse{
		Output:  finalReport,
		Sources: sources,
	}, nil
}

// isProgressMessage checks if a string looks like a status/progress message rather than report content
func isProgressMessage(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return true
	}

	// Check for emoji at the start (common in progress messages)
	// Emojis are multi-byte, so check first few bytes
	if len(s) >= 4 {
		firstRune, _ := utf8.DecodeRuneInString(s)
		// Emojis are typically in ranges above basic ASCII
		if firstRune > 0x1F00 {
			return true
		}
	}

	// Check for common progress message patterns
	lowerS := strings.ToLower(s)
	progressPatterns := []string{
		"starting",
		"searching",
		"browsing",
		"scraping",
		"analyzing",
		"processing",
		"generating",
		"writing",
		"finalizing",
		"running agent",
		"research task for",
		"🔍", "📝", "✅", "⏳", "🔄", "📊", "🌐",
	}

	for _, pattern := range progressPatterns {
		if strings.Contains(lowerS, pattern) {
			return true
		}
	}

	return false
}

// progressMessageMap maps machine-readable progress messages to user-friendly ones
var progressMessageMap = map[string]string{
	// Research phases
	"starting_research":         "Starting research...",
	"research_started":          "Research started...",
	"generating_questions":      "Generating research questions...",
	"questions_generated":       "Research questions generated",
	"searching":                 "Searching the web...",
	"searching_web":             "Searching the web...",
	"web_search":                "Searching the web...",
	"browsing":                  "Browsing sources...",
	"browsing_sources":          "Browsing sources...",
	"scraping":                  "Gathering information from sources...",
	"scraping_urls":             "Gathering information from sources...",
	"analyzing":                 "Analyzing information...",
	"analyzing_sources":         "Analyzing sources...",
	"analyzing_content":         "Analyzing content...",
	"processing":                "Processing information...",
	"processing_sources":        "Processing sources...",
	"summarizing":               "Summarizing findings...",
	"summarizing_sources":       "Summarizing findings...",
	"writing":                   "Writing report...",
	"writing_report":            "Writing report...",
	"generating_report":         "Generating report...",
	"report_written":            "Report complete!",
	"report_generated":          "Report complete!",
	"finalizing":                "Finalizing report...",
	"finalizing_report":         "Finalizing report...",
	"done":                      "Research complete!",
	"complete":                  "Research complete!",
	"finished":                  "Research complete!",
	// Sub-queries
	"running_subquery":          "Running sub-query...",
	"subquery_complete":         "Sub-query complete",
	// Agent activities
	"agent_thinking":            "Analyzing research approach...",
	"agent_researching":         "Researching topic...",
	"planning":                  "Planning research approach...",
	"planning_research":         "Planning research approach...",
	// Errors and retries
	"retrying":                  "Retrying request...",
	"rate_limited":              "Rate limited, waiting...",
}

// cleanProgressMessage cleans up a progress message for display
func cleanProgressMessage(msg string) string {
	msg = strings.TrimSpace(msg)

	// Skip empty or too-short messages
	if len(msg) < 2 {
		return ""
	}

	// Skip JSON-like messages
	if strings.HasPrefix(msg, "{") || strings.HasPrefix(msg, "[") {
		return ""
	}

	// Check for exact match in our map (case-insensitive)
	lowerMsg := strings.ToLower(msg)
	if friendly, ok := progressMessageMap[lowerMsg]; ok {
		return friendly
	}

	// Check if the message contains any of our known patterns
	for key, friendly := range progressMessageMap {
		if strings.Contains(lowerMsg, key) {
			return friendly
		}
	}

	// Convert snake_case to readable text if it looks like a status message
	if strings.Contains(msg, "_") && !strings.Contains(msg, " ") && len(msg) < 50 {
		// Convert snake_case to Title Case
		words := strings.Split(msg, "_")
		for i, word := range words {
			if len(word) > 0 {
				words[i] = strings.ToUpper(word[:1]) + strings.ToLower(word[1:])
			}
		}
		return strings.Join(words, " ") + "..."
	}

	// Truncate very long messages
	if len(msg) > 200 {
		msg = msg[:200] + "..."
	}

	return msg
}

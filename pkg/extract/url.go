package extract

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	readability "github.com/go-shiori/go-readability"
)

// URLResult contains extracted content from a URL
type URLResult struct {
	Title       string
	Content     string
	Excerpt     string
	SiteName    string
	Image       string
	Favicon     string
	ContentType string
}

// ExtractURL fetches and extracts readable content from a URL
func ExtractURL(ctx context.Context, targetURL string) (*URLResult, error) {
	// Validate URL
	parsedURL, err := url.Parse(targetURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}

	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return nil, fmt.Errorf("URL must use http or https scheme")
	}

	// Create HTTP client with timeout
	client := &http.Client{
		Timeout: 30 * time.Second,
	}

	// Create request with context
	req, err := http.NewRequestWithContext(ctx, "GET", targetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Set user agent to avoid being blocked
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; KnowledgeAdmin/1.0)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP error: %s", resp.Status)
	}

	contentType := resp.Header.Get("Content-Type")

	// Check if it's HTML
	if !strings.Contains(contentType, "text/html") && !strings.Contains(contentType, "application/xhtml") {
		// For non-HTML content, try to read as plain text
		if strings.Contains(contentType, "text/") {
			return extractPlainText(resp.Body, contentType)
		}
		return nil, fmt.Errorf("unsupported content type: %s", contentType)
	}

	// Parse with readability
	article, err := readability.FromReader(resp.Body, parsedURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse article: %w", err)
	}

	if article.Content == "" {
		return nil, fmt.Errorf("no readable content found")
	}

	return &URLResult{
		Title:       article.Title,
		Content:     article.TextContent,
		Excerpt:     article.Excerpt,
		SiteName:    article.SiteName,
		Image:       article.Image,
		Favicon:     article.Favicon,
		ContentType: contentType,
	}, nil
}

// extractPlainText handles non-HTML text content
func extractPlainText(r io.Reader, contentType string) (*URLResult, error) {
	// Limit read size to 1MB
	limited := io.LimitReader(r, 1*1024*1024)
	content, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("failed to read content: %w", err)
	}

	text := strings.TrimSpace(string(content))
	if text == "" {
		return nil, fmt.Errorf("empty content")
	}

	// Generate a title from first line or content type
	title := "Extracted Content"
	if lines := strings.SplitN(text, "\n", 2); len(lines) > 0 {
		firstLine := strings.TrimSpace(lines[0])
		if len(firstLine) > 0 && len(firstLine) < 100 {
			title = firstLine
		}
	}

	return &URLResult{
		Title:       title,
		Content:     text,
		ContentType: contentType,
	}, nil
}

// ExtractURLWithTimeout is a convenience method with a default timeout
func ExtractURLWithTimeout(targetURL string, timeout time.Duration) (*URLResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return ExtractURL(ctx, targetURL)
}

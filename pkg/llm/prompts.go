package llm

import (
	"encoding/json"
	"fmt"
	"strings"
)

// buildDocumentPrompt creates the prompt for processing a document
func buildDocumentPrompt(content, mimeType, kbStructure string) string {
	return fmt.Sprintf(`You are a knowledge base curator. Your task is to organize and structure content into a well-formatted markdown document.

Current knowledge base structure:
%s

Document content (type: %s):
---
%s
---

Analyze this content and create a well-structured markdown document. You must respond with ONLY a valid JSON object (no markdown code blocks, no extra text).

Requirements:
1. path: A file path that fits the existing knowledge base structure (e.g., "topics/security/oauth.md")
   - Use lowercase with hyphens for file/folder names
   - Place under an appropriate existing directory, or suggest a new one if none fits
   - Must end with .md
2. title: A clear, descriptive title for the document
3. content: Well-organized markdown content with:
   - A level-1 heading matching the title
   - Proper sections with level-2/3 headings as needed
   - Bullet points or numbered lists where appropriate
   - Code blocks for any code snippets
   - Clean, readable formatting

Response format (JSON only):
{"path": "path/to/file.md", "title": "Document Title", "content": "# Document Title\n\nContent here..."}`, kbStructure, mimeType, truncateForPrompt(content, 15000))
}

// buildURLPrompt creates the prompt for processing URL content
func buildURLPrompt(title, content, sourceURL, kbStructure string) string {
	return fmt.Sprintf(`You are a knowledge base curator. Your task is to organize web content into a well-formatted markdown document.

Current knowledge base structure:
%s

Source URL: %s
Original Title: %s
Content:
---
%s
---

Transform this web content into a knowledge base article. You must respond with ONLY a valid JSON object (no markdown code blocks, no extra text).

Requirements:
1. path: A file path that fits the existing knowledge base structure (e.g., "topics/api/rest-design.md")
   - Use lowercase with hyphens for file/folder names
   - Place under an appropriate existing directory, or suggest a new one if none fits
   - Must end with .md
2. title: A clear, descriptive title (may differ from original if it's clearer)
3. content: Well-organized markdown content with:
   - A level-1 heading matching the title
   - A "Source" section at the end with the original URL
   - Proper sections and formatting
   - Remove any navigation, ads, or irrelevant content
   - Keep the valuable information and insights

Response format (JSON only):
{"path": "path/to/file.md", "title": "Document Title", "content": "# Document Title\n\nContent here...\n\n## Source\n\n- [Original Article](%s)"}`, kbStructure, sourceURL, title, truncateForPrompt(content, 15000), sourceURL)
}

// buildResearchPrompt creates the prompt for research queries
func buildResearchPrompt(query string, searchResults []SearchResultForPrompt, kbStructure string) string {
	// Format search results
	var resultsText string
	if len(searchResults) > 0 {
		resultsText = "\nWeb search results:\n"
		for i, r := range searchResults {
			resultsText += fmt.Sprintf("\n[%d] %s\nURL: %s\nSnippet: %s\n", i+1, r.Title, r.URL, r.Content)
		}
	} else {
		resultsText = "\n(No web search results available - use your training knowledge)\n"
	}

	return fmt.Sprintf(`You are a knowledge base researcher. Your task is to research a topic and create a comprehensive markdown document.

Current knowledge base structure:
%s

Research query: %s
%s

Create a well-researched knowledge base article on this topic. You must respond with ONLY a valid JSON object (no markdown code blocks, no extra text).

Requirements:
1. path: A file path that fits the existing knowledge base structure (e.g., "topics/devops/kubernetes-basics.md")
   - Use lowercase with hyphens for file/folder names
   - Place under an appropriate existing directory, or suggest a new one if none fits
   - Must end with .md
2. title: A clear, descriptive title for the article
3. content: Comprehensive markdown content with:
   - A level-1 heading matching the title
   - Overview/introduction section
   - Key concepts and explanations
   - Examples where appropriate
   - Best practices if relevant
   - A "References" section at the end citing the web sources used (if any)
   - Well-organized with proper headings and formatting

Response format (JSON only):
{"path": "path/to/file.md", "title": "Document Title", "content": "# Document Title\n\nContent here..."}`, kbStructure, query, resultsText)
}

// buildCommitMessagePrompt creates the prompt for generating commit messages
func buildCommitMessagePrompt(filePath, originalContent, newContent string) string {
	return fmt.Sprintf(`You are a helpful assistant that generates concise commit messages for markdown documentation changes.

Given the following file change, generate a brief, descriptive commit message (1 line, max 72 characters).
Focus on WHAT changed from a content perspective, not technical details.
Use past tense (e.g., "Updated", "Added", "Fixed", "Removed").
Do not include any explanation - just output the commit message itself.

File: %s

Original content:
%s

New content:
%s

Commit message:`, filePath, truncateForPrompt(originalContent, 2000), truncateForPrompt(newContent, 2000))
}

// truncateForPrompt limits content length for prompts
func truncateForPrompt(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "\n\n... (content truncated)"
}

// parseProcessResult parses the JSON response from the LLM
func parseProcessResult(response string) (*ProcessResult, error) {
	// Clean up response - remove markdown code blocks if present
	response = cleanJSONResponse(response)

	var result ProcessResult
	if err := json.Unmarshal([]byte(response), &result); err != nil {
		return nil, fmt.Errorf("failed to parse AI response as JSON: %w\nResponse was: %s", err, response)
	}

	// Validate result
	if result.Path == "" {
		return nil, fmt.Errorf("AI response missing 'path' field")
	}
	if result.Content == "" {
		return nil, fmt.Errorf("AI response missing 'content' field")
	}

	return &result, nil
}

// cleanJSONResponse removes markdown code blocks from JSON response
func cleanJSONResponse(s string) string {
	// Remove ```json prefix
	if strings.HasPrefix(s, "```json") {
		s = s[7:]
	} else if strings.HasPrefix(s, "```") {
		s = s[3:]
	}

	// Remove trailing ```
	if strings.HasSuffix(s, "```") {
		s = s[:len(s)-3]
	}

	return strings.TrimSpace(s)
}

// cleanCommitMessage removes quotes and newlines from commit message
func cleanCommitMessage(msg string) string {
	msg = strings.TrimSpace(msg)

	// Remove surrounding quotes
	if len(msg) > 0 && (msg[0] == '"' || msg[0] == '\'') {
		msg = msg[1:]
	}
	if len(msg) > 0 && (msg[len(msg)-1] == '"' || msg[len(msg)-1] == '\'') {
		msg = msg[:len(msg)-1]
	}

	// Take only first line
	if idx := strings.IndexAny(msg, "\n\r"); idx != -1 {
		msg = msg[:idx]
	}

	// Limit length
	if len(msg) > 72 {
		msg = msg[:72]
	}

	return msg
}

// formatExistingDocs formats existing docs for prompt
func formatExistingDocs(docs []ExistingDoc) string {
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

// buildAdvancedDocumentPrompt creates the prompt for advanced document processing
func buildAdvancedDocumentPrompt(content, mimeType, kbStructure string, existingDocs []ExistingDoc) string {
	return fmt.Sprintf(`You are a knowledge base curator. Your task is to process content and integrate it into an existing knowledge base with proper organization, cross-linking, and metadata.

KNOWLEDGE BASE STRUCTURE:
%s

EXISTING DOCUMENTS (for cross-linking):
%s

CONTENT TO PROCESS (type: %s):
---
%s
---

INSTRUCTIONS:
1. CHUNKING: If the content covers multiple distinct topics, split it into separate focused documents. Each document should cover one coherent topic.

2. PLACEMENT: Place each document in the appropriate location based on the existing structure. Create new directories only if truly needed.

3. CROSS-LINKING: Identify related existing documents and add links to them. Add a "See Also" section with links to related docs.

4. TAGGING: Add relevant tags for categorization. Use existing tag patterns if visible in the knowledge base.

5. FRONTMATTER: Each document should start with YAML frontmatter containing tags and category.

6. INDEX UPDATES: If the knowledge base has README.md or index.md files, suggest entries to add.

Respond with ONLY valid JSON (no markdown code blocks):

{
  "documents": [
    {
      "path": "topics/category/document-name.md",
      "title": "Document Title",
      "content": "---\ntags:\n  - tag1\n  - tag2\ncategory: category-name\n---\n\n# Document Title\n\nContent here...\n\n## See Also\n\n- [Related Doc](../path/to/related.md)",
      "tags": ["tag1", "tag2"],
      "category": "category-name",
      "related_docs": ["path/to/related.md"]
    }
  ],
  "index_updates": [
    {
      "index_path": "README.md",
      "section": "## Topics",
      "entry": "- [Document Title](topics/category/document-name.md)",
      "description": "Brief description of the document"
    }
  ],
  "summary": "Brief summary of what was processed and created"
}`, kbStructure, formatExistingDocs(existingDocs), mimeType, truncateForPrompt(content, 12000))
}

// buildAdvancedURLPrompt creates the prompt for advanced URL processing
func buildAdvancedURLPrompt(title, content, sourceURL, kbStructure string, existingDocs []ExistingDoc) string {
	return fmt.Sprintf(`You are a knowledge base curator. Your task is to process web content and integrate it into an existing knowledge base with proper organization, cross-linking, and metadata.

KNOWLEDGE BASE STRUCTURE:
%s

EXISTING DOCUMENTS (for cross-linking):
%s

SOURCE URL: %s
ORIGINAL TITLE: %s
CONTENT:
---
%s
---

INSTRUCTIONS:
1. CHUNKING: If the content covers multiple distinct topics, split it into separate focused documents.

2. PLACEMENT: Place each document in the appropriate location based on the existing structure.

3. CROSS-LINKING: Identify related existing documents and add links. Include "See Also" section.

4. TAGGING: Add relevant tags. Include a "source: web" tag for imported web content.

5. FRONTMATTER: Include YAML frontmatter with tags, category, and source URL.

6. SOURCE ATTRIBUTION: Include the source URL in the frontmatter and a Source section at the end.

7. INDEX UPDATES: Suggest entries for README.md or index.md if they exist.

Respond with ONLY valid JSON (no markdown code blocks):

{
  "documents": [
    {
      "path": "topics/category/document-name.md",
      "title": "Document Title",
      "content": "---\ntags:\n  - tag1\n  - source:web\ncategory: category-name\nsource: %s\n---\n\n# Document Title\n\nContent here...\n\n## See Also\n\n- [Related Doc](../path/to/related.md)\n\n## Source\n\n- [Original Article](%s)",
      "tags": ["tag1", "source:web"],
      "category": "category-name",
      "related_docs": ["path/to/related.md"]
    }
  ],
  "index_updates": [
    {
      "index_path": "README.md",
      "section": "## Topics",
      "entry": "- [Document Title](topics/category/document-name.md)",
      "description": "Brief description"
    }
  ],
  "summary": "Brief summary of what was processed"
}`, kbStructure, formatExistingDocs(existingDocs), sourceURL, title, truncateForPrompt(content, 12000), sourceURL, sourceURL)
}

// buildAdvancedResearchPrompt creates the prompt for advanced research processing
func buildAdvancedResearchPrompt(query string, searchResults []SearchResultForPrompt, kbStructure string, existingDocs []ExistingDoc) string {
	var resultsText string
	if len(searchResults) > 0 {
		resultsText = "WEB SEARCH RESULTS:\n"
		for i, r := range searchResults {
			resultsText += fmt.Sprintf("[%d] %s\nURL: %s\nSnippet: %s\n\n", i+1, r.Title, r.URL, r.Content)
		}
	} else {
		resultsText = "(No web search results - use your training knowledge)\n"
	}

	return fmt.Sprintf(`You are a knowledge base researcher. Your task is to research a topic and create comprehensive, well-integrated knowledge base articles.

KNOWLEDGE BASE STRUCTURE:
%s

EXISTING DOCUMENTS (for cross-linking):
%s

RESEARCH QUERY: %s

%s

INSTRUCTIONS:
1. CHUNKING: Create focused documents. If the topic is broad, split into:
   - An overview/introduction document
   - Detailed documents for each major subtopic

2. COMPREHENSIVE COVERAGE: Include:
   - Overview/introduction
   - Key concepts explained
   - Practical examples
   - Best practices
   - Common pitfalls

3. CROSS-LINKING: Link to related existing documents. Add "See Also" sections.

4. TAGGING: Add relevant tags including "source:research" for researched content.

5. FRONTMATTER: Include YAML frontmatter with tags, category, and research date.

6. REFERENCES: Cite sources in a References section at the end.

7. INDEX UPDATES: Suggest entries for README.md or index.md if they exist.

Respond with ONLY valid JSON (no markdown code blocks):

{
  "documents": [
    {
      "path": "topics/category/topic-overview.md",
      "title": "Topic Overview",
      "content": "---\ntags:\n  - topic\n  - source:research\ncategory: category-name\nresearched: 2026-02-08\n---\n\n# Topic Overview\n\nContent...\n\n## See Also\n\n- [Related](path/to/related.md)\n\n## References\n\n- [Source](url)",
      "tags": ["topic", "source:research"],
      "category": "category-name",
      "related_docs": ["path/to/related.md"]
    }
  ],
  "index_updates": [
    {
      "index_path": "README.md",
      "section": "## Topics",
      "entry": "- [Topic Overview](topics/category/topic-overview.md)",
      "description": "Brief description"
    }
  ],
  "summary": "Brief summary of research and documents created"
}`, kbStructure, formatExistingDocs(existingDocs), query, resultsText)
}

// parseKBProcessResult parses the advanced JSON response from the LLM
func parseKBProcessResult(response string) (*KBProcessResult, error) {
	response = cleanJSONResponse(response)

	var result KBProcessResult
	if err := json.Unmarshal([]byte(response), &result); err != nil {
		return nil, fmt.Errorf("failed to parse AI response as JSON: %w\nResponse was: %s", err, response)
	}

	// Validate result
	if len(result.Documents) == 0 {
		return nil, fmt.Errorf("AI response has no documents")
	}

	for i, doc := range result.Documents {
		if doc.Path == "" {
			return nil, fmt.Errorf("document %d missing 'path' field", i)
		}
		if doc.Content == "" {
			return nil, fmt.Errorf("document %d missing 'content' field", i)
		}
	}

	return &result, nil
}

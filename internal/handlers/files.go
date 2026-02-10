package handlers

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/geal-ai/knowledge-admin/internal/database"
	"github.com/geal-ai/knowledge-admin/internal/middleware"
	"github.com/geal-ai/knowledge-admin/pkg/config"
	"github.com/geal-ai/knowledge-admin/pkg/gitops"
	"github.com/geal-ai/knowledge-admin/pkg/llm"
	"github.com/go-chi/chi/v5"
)

// expandHomePath expands ~ to the user's home directory
func expandHomePath(path string) string {
	if len(path) > 0 && path[0] == '~' {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		return filepath.Join(homeDir, path[1:])
	}
	return path
}

// FileHandler handles file operations
type FileHandler struct {
	db     *database.DB
	config *config.Config
	llm    *llm.Processor
}

// NewFileHandler creates a new file handler
func NewFileHandler(db *database.DB, cfg *config.Config) *FileHandler {
	// Create LLM processor from config (with lower max tokens for commit messages)
	llmProcessor, err := llm.NewProcessorFromConfig(llm.Config{
		Provider:           cfg.LLMProvider,
		AnthropicAPIKey:    cfg.AnthropicAPIKey,
		AnthropicModel:     cfg.AnthropicModel,
		AnthropicMaxTokens: 256, // Smaller for commit messages
		OllamaBaseURL:      cfg.OllamaBaseURL,
		OllamaModel:        cfg.OllamaModel,
	})
	if err != nil {
		slog.Warn("failed to create LLM processor for file handler", "error", err)
	}

	return &FileHandler{
		db:     db,
		config: cfg,
		llm:    llmProcessor,
	}
}

// FileNode represents a file or directory in the tree
type FileNode struct {
	Name     string      `json:"name"`
	Path     string      `json:"path"`
	Type     string      `json:"type"` // "file" or "directory"
	Children []*FileNode `json:"children,omitempty"`
}

// GetTree returns the file tree for a repository
func (h *FileHandler) GetTree(w http.ResponseWriter, r *http.Request) {
	repo, err := h.getRepoWithAccess(r)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	tree, err := buildFileTree(repo.LocalPath, "")
	if err != nil {
		slog.Error("failed to build file tree", "error", err)
		http.Error(w, "Failed to read repository", http.StatusInternalServerError)
		return
	}

	// Return empty array instead of null
	if tree == nil {
		tree = []*FileNode{}
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(tree); err != nil {
		slog.Error("failed to encode tree response", "error", err)
	}
}

// GetFile returns the contents of a file
func (h *FileHandler) GetFile(w http.ResponseWriter, r *http.Request) {
	repo, err := h.getRepoWithAccess(r)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	filePath := chi.URLParam(r, "*")
	fullPath := filepath.Join(repo.LocalPath, filePath)

	// Security: ensure path is within repo
	if !isPathWithin(fullPath, repo.LocalPath) {
		http.Error(w, "Invalid path", http.StatusForbidden)
		return
	}

	content, err := os.ReadFile(fullPath)
	if err != nil {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{
		"path":    filePath,
		"content": string(content),
	}); err != nil {
		slog.Error("failed to encode file response", "error", err)
	}
}

// WriteFileRequest represents a request to write a file
type WriteFileRequest struct {
	Content       string `json:"content"`
	CommitMessage string `json:"commit_message,omitempty"`
}

// WriteFile creates or updates a file
func (h *FileHandler) WriteFile(w http.ResponseWriter, r *http.Request) {
	repo, err := h.getRepoWithAccess(r)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	filePath := chi.URLParam(r, "*")
	fullPath := filepath.Join(repo.LocalPath, filePath)

	// Security: ensure path is within repo
	if !isPathWithin(fullPath, repo.LocalPath) {
		http.Error(w, "Invalid path", http.StatusForbidden)
		return
	}

	var req WriteFileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Create directory if needed
	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		http.Error(w, "Failed to create directory", http.StatusInternalServerError)
		return
	}

	// Write file
	if err := os.WriteFile(fullPath, []byte(req.Content), 0644); err != nil {
		slog.Error("failed to write file", "path", fullPath, "error", err)
		http.Error(w, "Failed to write file", http.StatusInternalServerError)
		return
	}

	// Commit if message provided
	if req.CommitMessage != "" {
		git := gitops.New(repo.LocalPath, repo.GitHubToken)
		if err := git.AddAndCommit(fullPath, req.CommitMessage); err != nil {
			slog.Warn("failed to commit", "error", err)
			// Don't fail the request - file is saved
		}
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{
		"path":   filePath,
		"status": "ok",
	}); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// CreateFile creates a new file
func (h *FileHandler) CreateFile(w http.ResponseWriter, r *http.Request) {
	repo, err := h.getRepoWithAccess(r)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	var req struct {
		Path          string `json:"path"`
		Content       string `json:"content"`
		CommitMessage string `json:"commit_message,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Path == "" {
		http.Error(w, "path is required", http.StatusBadRequest)
		return
	}

	fullPath := filepath.Join(repo.LocalPath, req.Path)

	// Security: ensure path is within repo
	if !isPathWithin(fullPath, repo.LocalPath) {
		http.Error(w, "Invalid path", http.StatusForbidden)
		return
	}

	// Check file doesn't exist
	if _, err := os.Stat(fullPath); err == nil {
		http.Error(w, "File already exists", http.StatusConflict)
		return
	}

	// Create directory if needed
	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		http.Error(w, "Failed to create directory", http.StatusInternalServerError)
		return
	}

	// Write file
	if err := os.WriteFile(fullPath, []byte(req.Content), 0644); err != nil {
		slog.Error("failed to create file", "path", fullPath, "error", err)
		http.Error(w, "Failed to create file", http.StatusInternalServerError)
		return
	}

	// Commit if message provided
	if req.CommitMessage != "" {
		git := gitops.New(repo.LocalPath, repo.GitHubToken)
		if err := git.AddAndCommit(fullPath, req.CommitMessage); err != nil {
			slog.Warn("failed to commit", "error", err)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(map[string]string{
		"path":   req.Path,
		"status": "ok",
	}); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// DeleteFile removes a file
func (h *FileHandler) DeleteFile(w http.ResponseWriter, r *http.Request) {
	repo, err := h.getRepoWithAccess(r)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	filePath := chi.URLParam(r, "*")
	fullPath := filepath.Join(repo.LocalPath, filePath)

	// Security: ensure path is within repo
	if !isPathWithin(fullPath, repo.LocalPath) {
		http.Error(w, "Invalid path", http.StatusForbidden)
		return
	}

	// Check commit message in query
	commitMessage := r.URL.Query().Get("commit_message")

	// Delete file
	if err := os.Remove(fullPath); err != nil {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}

	// Commit if message provided
	if commitMessage != "" {
		git := gitops.New(repo.LocalPath, repo.GitHubToken)
		if err := git.AddAndCommit(fullPath, commitMessage); err != nil {
			slog.Warn("failed to commit deletion", "error", err)
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

// UploadFile handles file uploads (for images, etc.)
func (h *FileHandler) UploadFile(w http.ResponseWriter, r *http.Request) {
	repo, err := h.getRepoWithAccess(r)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	// Parse multipart form (10MB max)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		http.Error(w, "File too large", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "No file provided", http.StatusBadRequest)
		return
	}
	defer file.Close()

	// Get target path from form
	targetPath := r.FormValue("path")
	if targetPath == "" {
		targetPath = "uploads/" + header.Filename
	}

	fullPath := filepath.Join(repo.LocalPath, targetPath)

	// Security: ensure path is within repo
	if !isPathWithin(fullPath, repo.LocalPath) {
		http.Error(w, "Invalid path", http.StatusForbidden)
		return
	}

	// Create directory if needed
	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		http.Error(w, "Failed to create directory", http.StatusInternalServerError)
		return
	}

	// Save file
	dst, err := os.Create(fullPath)
	if err != nil {
		http.Error(w, "Failed to create file", http.StatusInternalServerError)
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		http.Error(w, "Failed to save file", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(map[string]string{
		"path":   targetPath,
		"status": "ok",
	}); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// GenerateCommitMessageRequest represents a request to generate a commit message
type GenerateCommitMessageRequest struct {
	Path            string `json:"path"`
	OriginalContent string `json:"original_content"`
	NewContent      string `json:"new_content"`
}

// GenerateCommitMessage uses AI to generate a commit message
func (h *FileHandler) GenerateCommitMessage(w http.ResponseWriter, r *http.Request) {
	if h.llm == nil {
		http.Error(w, "AI service not configured", http.StatusServiceUnavailable)
		return
	}

	var req GenerateCommitMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	message, err := h.llm.GenerateCommitMessage(req.Path, req.OriginalContent, req.NewContent)
	if err != nil {
		slog.Error("failed to generate commit message", "error", err)
		// Fall back to a generic message
		message = "Updated " + req.Path
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{
		"message": message,
	}); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// Helper: get repo and verify access
func (h *FileHandler) getRepoWithAccess(r *http.Request) (*database.Repo, error) {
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

	// Expand ~ in local path
	repo.LocalPath = expandHomePath(repo.LocalPath)

	return repo, nil
}

// Helper: build file tree recursively
func buildFileTree(basePath, relativePath string) ([]*FileNode, error) {
	fullPath := filepath.Join(basePath, relativePath)

	entries, err := os.ReadDir(fullPath)
	if err != nil {
		return nil, err
	}

	var nodes []*FileNode
	for _, entry := range entries {
		name := entry.Name()

		// Skip hidden files and .git directory
		if strings.HasPrefix(name, ".") {
			continue
		}

		nodePath := filepath.Join(relativePath, name)
		node := &FileNode{
			Name: name,
			Path: nodePath,
		}

		if entry.IsDir() {
			node.Type = "directory"
			children, err := buildFileTree(basePath, nodePath)
			if err != nil {
				return nil, err
			}
			node.Children = children
		} else {
			node.Type = "file"
		}

		nodes = append(nodes, node)
	}

	return nodes, nil
}

// Helper: check if path is within base directory
func isPathWithin(path, base string) bool {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return false
	}
	// Ensure base ends with separator to prevent matching /repo/data-evil when base is /repo/data
	if !strings.HasSuffix(absBase, string(filepath.Separator)) {
		absBase += string(filepath.Separator)
	}
	// Path is within if it starts with base+separator, or is exactly base (without trailing sep)
	return strings.HasPrefix(absPath+string(filepath.Separator), absBase)
}

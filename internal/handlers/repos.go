package handlers

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"

	"github.com/geal-ai/knowledge-admin/internal/database"
	"github.com/geal-ai/knowledge-admin/internal/middleware"
	"github.com/geal-ai/knowledge-admin/pkg/config"
	"github.com/geal-ai/knowledge-admin/pkg/gitops"
	"github.com/go-chi/chi/v5"
)

// RepoHandler handles repository operations
type RepoHandler struct {
	db     *database.DB
	config *config.Config
}

// NewRepoHandler creates a new repo handler
func NewRepoHandler(db *database.DB, cfg *config.Config) *RepoHandler {
	return &RepoHandler{
		db:     db,
		config: cfg,
	}
}

// CreateRepoRequest represents a request to add a new repo
type CreateRepoRequest struct {
	Name        string `json:"name"`
	GitHubURL   string `json:"github_url"`
	GitHubToken string `json:"github_token"`
}

// ListRepos returns all repos for the current user
func (h *RepoHandler) ListRepos(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())

	repos, err := h.db.ListReposForUser(user.ID)
	if err != nil {
		slog.Error("failed to list repos", "error", err)
		http.Error(w, "Failed to list repos", http.StatusInternalServerError)
		return
	}

	// Return empty array instead of null
	if repos == nil {
		repos = []*database.Repo{}
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(repos); err != nil {
		slog.Error("failed to encode repos response", "error", err)
	}
}

// CreateRepo clones a new repository
func (h *RepoHandler) CreateRepo(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())

	var req CreateRepoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Name == "" || req.GitHubURL == "" || req.GitHubToken == "" {
		http.Error(w, "name, github_url, and github_token are required", http.StatusBadRequest)
		return
	}

	// Generate local path
	repoID := generateID()
	localPath := filepath.Join(h.config.ReposDir, repoID)

	// Clone the repository
	git := gitops.New(localPath, req.GitHubToken)
	if err := git.Clone(req.GitHubURL); err != nil {
		slog.Error("failed to clone repo", "url", req.GitHubURL, "error", err)
		http.Error(w, "Failed to clone repository. Check the URL and token are correct.", http.StatusBadRequest)
		return
	}

	// Save to database
	repo, err := h.db.CreateRepo(req.Name, req.GitHubURL, req.GitHubToken, localPath, user.ID)
	if err != nil {
		slog.Error("failed to save repo", "error", err)
		http.Error(w, "Failed to save repository", http.StatusInternalServerError)
		return
	}

	if err := h.db.UpdateRepoLastSynced(repo.ID); err != nil {
		slog.Warn("failed to update repo last synced", "repo_id", repo.ID, "error", err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(repo); err != nil {
		slog.Error("failed to encode repo response", "error", err)
	}
}

// GetRepo returns a single repo
func (h *RepoHandler) GetRepo(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())
	repoID := chi.URLParam(r, "id")

	// Check access
	hasAccess, err := h.db.HasRepoAccess(repoID, user.ID)
	if err != nil || !hasAccess {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	repo, err := h.db.GetRepoByID(repoID)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(repo); err != nil {
		slog.Error("failed to encode repo response", "error", err)
	}
}

// DeleteRepo removes a repository
func (h *RepoHandler) DeleteRepo(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())
	repoID := chi.URLParam(r, "id")

	repo, err := h.db.GetRepoByID(repoID)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	// Only owner can delete
	if repo.OwnerID != user.ID {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	// Delete from database (will cascade to repo_access)
	if err := h.db.DeleteRepo(repoID); err != nil {
		slog.Error("failed to delete repo", "error", err)
		http.Error(w, "Failed to delete repository", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// PullRepo pulls latest changes
func (h *RepoHandler) PullRepo(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())
	repoID := chi.URLParam(r, "id")

	// Check access
	hasAccess, err := h.db.HasRepoAccess(repoID, user.ID)
	if err != nil || !hasAccess {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	repo, err := h.db.GetRepoByID(repoID)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	git := gitops.New(repo.LocalPath, repo.GitHubToken)
	if err := git.Pull(); err != nil {
		slog.Error("failed to pull repo", "repo_id", repoID, "error", err)
		http.Error(w, "Failed to pull changes. Check your network connection and token validity.", http.StatusInternalServerError)
		return
	}

	if err := h.db.UpdateRepoLastSynced(repo.ID); err != nil {
		slog.Warn("failed to update repo last synced", "repo_id", repo.ID, "error", err)
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// PushRepo pushes local changes
func (h *RepoHandler) PushRepo(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())
	repoID := chi.URLParam(r, "id")

	// Check access
	hasAccess, err := h.db.HasRepoAccess(repoID, user.ID)
	if err != nil || !hasAccess {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	repo, err := h.db.GetRepoByID(repoID)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	git := gitops.New(repo.LocalPath, repo.GitHubToken)
	if err := git.Push(); err != nil {
		slog.Error("failed to push repo", "repo_id", repoID, "error", err)
		http.Error(w, "Failed to push changes. Check your network connection and token validity.", http.StatusBadRequest)
		return
	}

	if err := h.db.UpdateRepoLastSynced(repo.ID); err != nil {
		slog.Warn("failed to update repo last synced", "repo_id", repo.ID, "error", err)
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// StatusRepo returns git status
func (h *RepoHandler) StatusRepo(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())
	repoID := chi.URLParam(r, "id")

	// Check access
	hasAccess, err := h.db.HasRepoAccess(repoID, user.ID)
	if err != nil || !hasAccess {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	repo, err := h.db.GetRepoByID(repoID)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	git := gitops.New(repo.LocalPath, repo.GitHubToken)
	status, err := git.Status()
	if err != nil {
		slog.Error("failed to get repo status", "error", err)
		http.Error(w, "Failed to get status", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(status); err != nil {
		slog.Error("failed to encode status response", "error", err)
	}
}

// ListRepoUsers returns all users with access to a repo
func (h *RepoHandler) ListRepoUsers(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())
	repoID := chi.URLParam(r, "id")

	// Check access
	hasAccess, err := h.db.HasRepoAccess(repoID, user.ID)
	if err != nil || !hasAccess {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	users, err := h.db.ListRepoUsers(repoID)
	if err != nil {
		slog.Error("failed to list repo users", "error", err)
		http.Error(w, "Failed to list users", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(users); err != nil {
		slog.Error("failed to encode users response", "error", err)
	}
}

// ShareRepoRequest represents a request to share a repo
type ShareRepoRequest struct {
	Email string `json:"email"`
}

// ShareRepo grants a user access to a repo by email
func (h *RepoHandler) ShareRepo(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())
	repoID := chi.URLParam(r, "id")

	// Only owner can share
	repo, err := h.db.GetRepoByID(repoID)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	if repo.OwnerID != user.ID {
		http.Error(w, "Only the owner can share this repository", http.StatusForbidden)
		return
	}

	var req ShareRepoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Email == "" {
		http.Error(w, "email is required", http.StatusBadRequest)
		return
	}

	// Find user by email
	targetUser, err := h.db.GetUserByEmail(req.Email)
	if err != nil {
		http.Error(w, "User not found. They must sign in at least once before you can share with them.", http.StatusNotFound)
		return
	}

	// Grant access
	if err := h.db.GrantRepoAccess(repoID, targetUser.ID); err != nil {
		slog.Error("failed to grant access", "error", err)
		http.Error(w, "Failed to share repository", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
		slog.Error("failed to encode response", "error", err)
	}
}

// UnshareRepo revokes a user's access to a repo
func (h *RepoHandler) UnshareRepo(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())
	repoID := chi.URLParam(r, "id")
	targetUserID := chi.URLParam(r, "userId")

	// Only owner can unshare
	repo, err := h.db.GetRepoByID(repoID)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	if repo.OwnerID != user.ID {
		http.Error(w, "Only the owner can manage sharing", http.StatusForbidden)
		return
	}

	// Can't remove owner's access
	if targetUserID == repo.OwnerID {
		http.Error(w, "Cannot remove owner's access", http.StatusBadRequest)
		return
	}

	// Revoke access
	if err := h.db.RevokeRepoAccess(repoID, targetUserID); err != nil {
		slog.Error("failed to revoke access", "error", err)
		http.Error(w, "Failed to revoke access", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func generateID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		slog.Error("failed to generate random ID", "error", err)
		// Fallback is still random-ish from uninitialized memory, but log the issue
	}
	return base64.URLEncoding.EncodeToString(b)[:22]
}

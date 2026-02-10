package database

import "time"

// User represents a user in the system
type User struct {
	ID         string    `json:"id"`
	Provider   string    `json:"provider"`    // "google", "github", or "microsoft"
	ProviderID string    `json:"provider_id"` // ID from the OAuth provider
	Email      string    `json:"email"`
	Name       string    `json:"name"`
	PictureURL string    `json:"picture_url,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Session represents a user session
type Session struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

// Repo represents a git repository
type Repo struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	GitHubURL    string     `json:"github_url"`
	GitHubToken  string     `json:"-"` // Never expose token in JSON
	LocalPath    string     `json:"local_path"`
	OwnerID      string     `json:"owner_id"`
	LastSyncedAt *time.Time `json:"last_synced_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// RepoAccess represents shared access to a repo
type RepoAccess struct {
	RepoID    string    `json:"repo_id"`
	UserID    string    `json:"user_id"`
	GrantedAt time.Time `json:"granted_at"`
}

package database

import (
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

// CreateRepo creates a new repository
func (db *DB) CreateRepo(name, githubURL, githubToken, localPath, ownerID string) (*Repo, error) {
	repo := &Repo{
		ID:          uuid.New().String(),
		Name:        name,
		GitHubURL:   githubURL,
		GitHubToken: githubToken,
		LocalPath:   localPath,
		OwnerID:     ownerID,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	_, err := db.Exec(`
		INSERT INTO repos (id, name, github_url, github_token, local_path, owner_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, repo.ID, repo.Name, repo.GitHubURL, repo.GitHubToken, repo.LocalPath, repo.OwnerID, repo.CreatedAt, repo.UpdatedAt)

	if err != nil {
		return nil, err
	}

	// Owner automatically gets access
	if err := db.GrantRepoAccess(repo.ID, ownerID); err != nil {
		return nil, err
	}

	return repo, nil
}

// GetRepoByID retrieves a repository by ID
func (db *DB) GetRepoByID(id string) (*Repo, error) {
	repo := &Repo{}
	var token sql.NullString
	var lastSynced sql.NullTime

	err := db.QueryRow(`
		SELECT id, name, github_url, github_token, local_path, owner_id, last_synced_at, created_at, updated_at
		FROM repos WHERE id = ?
	`, id).Scan(&repo.ID, &repo.Name, &repo.GitHubURL, &token, &repo.LocalPath, &repo.OwnerID, &lastSynced, &repo.CreatedAt, &repo.UpdatedAt)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	if token.Valid {
		repo.GitHubToken = token.String
	}
	if lastSynced.Valid {
		repo.LastSyncedAt = &lastSynced.Time
	}

	return repo, nil
}

// ListReposForUser returns all repos a user has access to
func (db *DB) ListReposForUser(userID string) ([]*Repo, error) {
	rows, err := db.Query(`
		SELECT r.id, r.name, r.github_url, r.github_token, r.local_path, r.owner_id, r.last_synced_at, r.created_at, r.updated_at
		FROM repos r
		JOIN repo_access ra ON r.id = ra.repo_id
		WHERE ra.user_id = ?
		ORDER BY r.name
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var repos []*Repo
	for rows.Next() {
		repo := &Repo{}
		var token sql.NullString
		var lastSynced sql.NullTime

		if err := rows.Scan(&repo.ID, &repo.Name, &repo.GitHubURL, &token, &repo.LocalPath, &repo.OwnerID, &lastSynced, &repo.CreatedAt, &repo.UpdatedAt); err != nil {
			return nil, err
		}

		if token.Valid {
			repo.GitHubToken = token.String
		}
		if lastSynced.Valid {
			repo.LastSyncedAt = &lastSynced.Time
		}

		repos = append(repos, repo)
	}

	return repos, rows.Err()
}

// UpdateRepoToken updates the GitHub token for a repo
func (db *DB) UpdateRepoToken(id, token string) error {
	_, err := db.Exec(`
		UPDATE repos SET github_token = ?, updated_at = ? WHERE id = ?
	`, token, time.Now(), id)
	return err
}

// UpdateRepoLastSynced updates the last synced timestamp
func (db *DB) UpdateRepoLastSynced(id string) error {
	_, err := db.Exec(`
		UPDATE repos SET last_synced_at = ?, updated_at = ? WHERE id = ?
	`, time.Now(), time.Now(), id)
	return err
}

// DeleteRepo removes a repository
func (db *DB) DeleteRepo(id string) error {
	_, err := db.Exec("DELETE FROM repos WHERE id = ?", id)
	return err
}

// GrantRepoAccess grants a user access to a repo
func (db *DB) GrantRepoAccess(repoID, userID string) error {
	_, err := db.Exec(`
		INSERT OR IGNORE INTO repo_access (repo_id, user_id, granted_at)
		VALUES (?, ?, ?)
	`, repoID, userID, time.Now())
	return err
}

// RevokeRepoAccess revokes a user's access to a repo
func (db *DB) RevokeRepoAccess(repoID, userID string) error {
	_, err := db.Exec("DELETE FROM repo_access WHERE repo_id = ? AND user_id = ?", repoID, userID)
	return err
}

// HasRepoAccess checks if a user has access to a repo
func (db *DB) HasRepoAccess(repoID, userID string) (bool, error) {
	var count int
	err := db.QueryRow(`
		SELECT COUNT(*) FROM repo_access WHERE repo_id = ? AND user_id = ?
	`, repoID, userID).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// ListRepoUsers returns all users with access to a repo
func (db *DB) ListRepoUsers(repoID string) ([]*User, error) {
	rows, err := db.Query(`
		SELECT u.id, u.provider, u.provider_id, u.email, u.name, u.picture_url, u.created_at, u.updated_at
		FROM users u
		JOIN repo_access ra ON u.id = ra.user_id
		WHERE ra.repo_id = ?
		ORDER BY u.name
	`, repoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []*User
	for rows.Next() {
		user := &User{}
		if err := rows.Scan(&user.ID, &user.Provider, &user.ProviderID, &user.Email, &user.Name, &user.PictureURL, &user.CreatedAt, &user.UpdatedAt); err != nil {
			return nil, err
		}
		users = append(users, user)
	}

	if users == nil {
		users = []*User{}
	}

	return users, rows.Err()
}

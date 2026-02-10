package database

import (
	"testing"
	"time"
)

func setupTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("failed to create test database: %v", err)
	}
	return db
}

func TestUserCRUD(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create user
	user, err := db.CreateUser("google-123", "test@example.com", "Test User", "https://example.com/pic.jpg")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	if user.Email != "test@example.com" {
		t.Errorf("Expected email test@example.com, got %s", user.Email)
	}
	if user.Name != "Test User" {
		t.Errorf("Expected name Test User, got %s", user.Name)
	}

	// Get user by ID
	fetched, err := db.GetUserByID(user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	if fetched.Email != user.Email {
		t.Errorf("Expected email %s, got %s", user.Email, fetched.Email)
	}

	// Get user by email
	fetched, err = db.GetUserByEmail("test@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail failed: %v", err)
	}
	if fetched.ID != user.ID {
		t.Errorf("Expected ID %s, got %s", user.ID, fetched.ID)
	}

	// Create duplicate user (should return existing without update)
	existing, err := db.CreateUser("google-123", "test@example.com", "Updated Name", "https://example.com/newpic.jpg")
	if err != nil {
		t.Fatalf("CreateUser (existing) failed: %v", err)
	}
	// CreateUser returns existing user without updating fields
	if existing.ID != user.ID {
		t.Errorf("Expected same user ID %s, got %s", user.ID, existing.ID)
	}
	if existing.Name != "Test User" {
		t.Errorf("Expected original name 'Test User', got %s (CreateUser doesn't update existing users)", existing.Name)
	}
}

func TestSessionCRUD(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create user first
	user, err := db.CreateUser("google-456", "session@example.com", "Session User", "")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Create session
	session, err := db.CreateSession(user.ID, 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if session.UserID != user.ID {
		t.Errorf("Expected user ID %s, got %s", user.ID, session.UserID)
	}
	if session.ExpiresAt.Before(time.Now()) {
		t.Error("Session should not be expired")
	}

	// Get session
	fetched, err := db.GetSession(session.ID)
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if fetched.ID != session.ID {
		t.Errorf("Expected session ID %s, got %s", session.ID, fetched.ID)
	}

	// Delete session
	err = db.DeleteSession(session.ID)
	if err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}

	// Verify deleted
	_, err = db.GetSession(session.ID)
	if err == nil {
		t.Error("Expected error getting deleted session")
	}
}

func TestRepoCRUD(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create user first
	user, err := db.CreateUser("google-789", "repo@example.com", "Repo User", "")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Create repo
	repo, err := db.CreateRepo("test-repo", "https://github.com/test/repo", "ghp_token123", "/tmp/repos/test", user.ID)
	if err != nil {
		t.Fatalf("CreateRepo failed: %v", err)
	}
	if repo.Name != "test-repo" {
		t.Errorf("Expected name test-repo, got %s", repo.Name)
	}
	if repo.OwnerID != user.ID {
		t.Errorf("Expected owner ID %s, got %s", user.ID, repo.OwnerID)
	}

	// Get repo by ID
	fetched, err := db.GetRepoByID(repo.ID)
	if err != nil {
		t.Fatalf("GetRepoByID failed: %v", err)
	}
	if fetched.GitHubURL != repo.GitHubURL {
		t.Errorf("Expected URL %s, got %s", repo.GitHubURL, fetched.GitHubURL)
	}

	// List repos for user
	repos, err := db.ListReposForUser(user.ID)
	if err != nil {
		t.Fatalf("ListReposForUser failed: %v", err)
	}
	if len(repos) != 1 {
		t.Errorf("Expected 1 repo, got %d", len(repos))
	}

	// Check access
	hasAccess, err := db.HasRepoAccess(repo.ID, user.ID)
	if err != nil {
		t.Fatalf("HasRepoAccess failed: %v", err)
	}
	if !hasAccess {
		t.Error("Owner should have access to repo")
	}

	// Update last synced
	err = db.UpdateRepoLastSynced(repo.ID)
	if err != nil {
		t.Fatalf("UpdateRepoLastSynced failed: %v", err)
	}

	// Delete repo
	err = db.DeleteRepo(repo.ID)
	if err != nil {
		t.Fatalf("DeleteRepo failed: %v", err)
	}

	// Verify deleted
	_, err = db.GetRepoByID(repo.ID)
	if err == nil {
		t.Error("Expected error getting deleted repo")
	}
}

func TestRepoSharing(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create owner and shared user
	owner, err := db.CreateUser("google-owner", "owner@example.com", "Owner", "")
	if err != nil {
		t.Fatalf("CreateUser (owner) failed: %v", err)
	}
	sharedUser, err := db.CreateUser("google-shared", "shared@example.com", "Shared User", "")
	if err != nil {
		t.Fatalf("CreateUser (shared) failed: %v", err)
	}

	// Create repo
	repo, err := db.CreateRepo("shared-repo", "https://github.com/test/shared", "ghp_token", "/tmp/repos/shared", owner.ID)
	if err != nil {
		t.Fatalf("CreateRepo failed: %v", err)
	}

	// Shared user should not have access yet
	hasAccess, err := db.HasRepoAccess(repo.ID, sharedUser.ID)
	if err != nil {
		t.Fatalf("HasRepoAccess failed: %v", err)
	}
	if hasAccess {
		t.Error("Shared user should not have access before sharing")
	}

	// Grant access
	err = db.GrantRepoAccess(repo.ID, sharedUser.ID)
	if err != nil {
		t.Fatalf("GrantRepoAccess failed: %v", err)
	}

	// Now should have access
	hasAccess, err = db.HasRepoAccess(repo.ID, sharedUser.ID)
	if err != nil {
		t.Fatalf("HasRepoAccess failed: %v", err)
	}
	if !hasAccess {
		t.Error("Shared user should have access after sharing")
	}

	// List repo users
	users, err := db.ListRepoUsers(repo.ID)
	if err != nil {
		t.Fatalf("ListRepoUsers failed: %v", err)
	}
	if len(users) != 2 {
		t.Errorf("Expected 2 users (owner + shared), got %d", len(users))
	}

	// Revoke access
	err = db.RevokeRepoAccess(repo.ID, sharedUser.ID)
	if err != nil {
		t.Fatalf("RevokeRepoAccess failed: %v", err)
	}

	// Should no longer have access
	hasAccess, err = db.HasRepoAccess(repo.ID, sharedUser.ID)
	if err != nil {
		t.Fatalf("HasRepoAccess failed: %v", err)
	}
	if hasAccess {
		t.Error("Shared user should not have access after revocation")
	}
}

func TestSessionExpiry(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create user
	user, err := db.CreateUser("google-expiry", "expiry@example.com", "Expiry User", "")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Create session with very short duration (already expired)
	session, err := db.CreateSession(user.ID, -1*time.Hour)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	// Session should be expired
	if !session.ExpiresAt.Before(time.Now()) {
		t.Error("Session should be expired")
	}
}

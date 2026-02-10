package database

import (
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrNotFound = errors.New("not found")

// CreateUser creates a new user or returns existing one
func (db *DB) CreateUser(provider, providerID, email, name, pictureURL string) (*User, error) {
	// Check if user exists
	existing, err := db.GetUserByProvider(provider, providerID)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	// Create new user
	user := &User{
		ID:         uuid.New().String(),
		Provider:   provider,
		ProviderID: providerID,
		Email:      email,
		Name:       name,
		PictureURL: pictureURL,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	_, err = db.Exec(`
		INSERT INTO users (id, provider, provider_id, email, name, picture_url, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, user.ID, user.Provider, user.ProviderID, user.Email, user.Name, user.PictureURL, user.CreatedAt, user.UpdatedAt)

	if err != nil {
		return nil, err
	}

	return user, nil
}

// GetUserByID retrieves a user by ID
func (db *DB) GetUserByID(id string) (*User, error) {
	user := &User{}
	err := db.QueryRow(`
		SELECT id, provider, provider_id, email, name, picture_url, created_at, updated_at
		FROM users WHERE id = ?
	`, id).Scan(&user.ID, &user.Provider, &user.ProviderID, &user.Email, &user.Name, &user.PictureURL, &user.CreatedAt, &user.UpdatedAt)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	return user, nil
}

// GetUserByProvider retrieves a user by OAuth provider and provider ID
func (db *DB) GetUserByProvider(provider, providerID string) (*User, error) {
	user := &User{}
	err := db.QueryRow(`
		SELECT id, provider, provider_id, email, name, picture_url, created_at, updated_at
		FROM users WHERE provider = ? AND provider_id = ?
	`, provider, providerID).Scan(&user.ID, &user.Provider, &user.ProviderID, &user.Email, &user.Name, &user.PictureURL, &user.CreatedAt, &user.UpdatedAt)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	return user, nil
}

// GetUserByEmail retrieves a user by email address
func (db *DB) GetUserByEmail(email string) (*User, error) {
	user := &User{}
	err := db.QueryRow(`
		SELECT id, provider, provider_id, email, name, picture_url, created_at, updated_at
		FROM users WHERE email = ?
	`, email).Scan(&user.ID, &user.Provider, &user.ProviderID, &user.Email, &user.Name, &user.PictureURL, &user.CreatedAt, &user.UpdatedAt)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	return user, nil
}

// CreateSession creates a new session for a user
func (db *DB) CreateSession(userID string, duration time.Duration) (*Session, error) {
	session := &Session{
		ID:        uuid.New().String(),
		UserID:    userID,
		ExpiresAt: time.Now().Add(duration),
		CreatedAt: time.Now(),
	}

	_, err := db.Exec(`
		INSERT INTO sessions (id, user_id, expires_at, created_at)
		VALUES (?, ?, ?, ?)
	`, session.ID, session.UserID, session.ExpiresAt, session.CreatedAt)

	if err != nil {
		return nil, err
	}

	return session, nil
}

// GetSession retrieves a valid session by ID
func (db *DB) GetSession(id string) (*Session, error) {
	session := &Session{}
	err := db.QueryRow(`
		SELECT id, user_id, expires_at, created_at
		FROM sessions WHERE id = ? AND expires_at > ?
	`, id, time.Now()).Scan(&session.ID, &session.UserID, &session.ExpiresAt, &session.CreatedAt)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	return session, nil
}

// DeleteSession removes a session
func (db *DB) DeleteSession(id string) error {
	_, err := db.Exec("DELETE FROM sessions WHERE id = ?", id)
	return err
}

// CleanupExpiredSessions removes expired sessions
func (db *DB) CleanupExpiredSessions() error {
	_, err := db.Exec("DELETE FROM sessions WHERE expires_at < ?", time.Now())
	return err
}

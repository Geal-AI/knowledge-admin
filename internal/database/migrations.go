package database

import (
	"database/sql"
	"fmt"
	"log/slog"
)

// Migration represents a database migration
type Migration struct {
	Version int
	Name    string
	Up      string
}

// migrations is the list of all migrations in order
var migrations = []Migration{
	{
		Version: 1,
		Name:    "add_provider_to_users",
		Up: `
-- Migration to add provider and provider_id columns to users table
-- This handles the transition from single OAuth provider to multi-provider support

-- Check if we need to migrate by looking for old schema
-- Old schema: users(id, email, name, picture_url, created_at, updated_at)
-- New schema: users(id, provider, provider_id, email, name, picture_url, created_at, updated_at)

-- Create new users table with provider columns
CREATE TABLE IF NOT EXISTS users_new (
    id TEXT PRIMARY KEY,
    provider TEXT NOT NULL CHECK(provider IN ('google', 'github', 'microsoft')),
    provider_id TEXT NOT NULL,
    email TEXT NOT NULL,
    name TEXT NOT NULL,
    picture_url TEXT,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(provider, provider_id)
);

-- Migrate data from old table if it exists
-- For existing users, default to 'google' provider and use email as provider_id
INSERT OR IGNORE INTO users_new (id, provider, provider_id, email, name, picture_url, created_at, updated_at)
SELECT
    id,
    'google' as provider,
    id as provider_id,  -- Use the UUID as provider_id (will need to re-authenticate)
    email,
    name,
    picture_url,
    created_at,
    updated_at
FROM users
WHERE EXISTS (
    SELECT 1 FROM pragma_table_info('users')
    WHERE name = 'id'
)
AND NOT EXISTS (
    SELECT 1 FROM pragma_table_info('users')
    WHERE name = 'provider'
);

-- Drop old table and rename new one
DROP TABLE IF EXISTS users;
ALTER TABLE users_new RENAME TO users;

-- Recreate sessions table to ensure foreign key constraint is correct
DROP TABLE IF EXISTS sessions;
CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_sessions_user_id ON sessions(user_id);
CREATE INDEX idx_sessions_expires_at ON sessions(expires_at);
`,
	},
	// Migration v2 removed - manual cleanup performed in production
}

// RunMigrations applies all pending migrations
func (db *DB) RunMigrations() error {
	// Create migrations table if it doesn't exist
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)
	`)
	if err != nil {
		return fmt.Errorf("failed to create migrations table: %w", err)
	}

	// Get current version
	var currentVersion int
	err = db.QueryRow("SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&currentVersion)
	if err != nil {
		return fmt.Errorf("failed to get current version: %w", err)
	}

	slog.Info("checking migrations", "current_version", currentVersion, "latest_version", len(migrations))

	// Apply pending migrations
	for _, migration := range migrations {
		if migration.Version <= currentVersion {
			continue
		}

		slog.Info("applying migration", "version", migration.Version, "name", migration.Name)

		// Begin transaction
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("failed to begin transaction for migration %d: %w", migration.Version, err)
		}

		// Execute migration
		_, err = tx.Exec(migration.Up)
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("failed to execute migration %d (%s): %w", migration.Version, migration.Name, err)
		}

		// Record migration
		_, err = tx.Exec("INSERT INTO schema_migrations (version, name) VALUES (?, ?)", migration.Version, migration.Name)
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("failed to record migration %d: %w", migration.Version, err)
		}

		// Commit transaction
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("failed to commit migration %d: %w", migration.Version, err)
		}

		slog.Info("migration applied", "version", migration.Version, "name", migration.Name)
	}

	return nil
}

// checkColumnExists checks if a column exists in a table
func checkColumnExists(db *sql.DB, tableName, columnName string) (bool, error) {
	var count int
	err := db.QueryRow(`
		SELECT COUNT(*)
		FROM pragma_table_info(?)
		WHERE name = ?
	`, tableName, columnName).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

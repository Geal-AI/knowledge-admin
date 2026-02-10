package gitops

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Client handles git operations for a repository
type Client struct {
	repoPath string
	token    string
}

// New creates a new git client
func New(repoPath, token string) *Client {
	// Expand ~ to home directory
	expandedPath := expandHomePath(repoPath)

	return &Client{
		repoPath: expandedPath,
		token:    token,
	}
}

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

// Clone clones a repository
func (c *Client) Clone(url string) error {
	// Ensure parent directory exists
	parentDir := filepath.Dir(c.repoPath)
	if err := os.MkdirAll(parentDir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	// Build authenticated URL
	authURL := c.buildAuthURL(url)

	cmd := exec.Command("git", "clone", authURL, c.repoPath)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("clone failed: %w\n%s", err, string(output))
	}

	return nil
}

// Pull pulls latest changes
func (c *Client) Pull() error {
	// Get the authenticated remote URL
	remoteURL, err := c.getAuthenticatedRemoteURL()
	if err != nil {
		return err
	}

	cmd := exec.Command("git", "pull", remoteURL)
	cmd.Dir = c.repoPath
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("pull failed: %w\n%s", err, string(output))
	}
	return nil
}

// Push pushes local changes
func (c *Client) Push() error {
	// Get the authenticated remote URL
	remoteURL, err := c.getAuthenticatedRemoteURL()
	if err != nil {
		return err
	}

	// Get current branch
	branchCmd := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD")
	branchCmd.Dir = c.repoPath
	branchOutput, err := branchCmd.Output()
	if err != nil {
		return fmt.Errorf("failed to get current branch: %w", err)
	}
	branch := strings.TrimSpace(string(branchOutput))

	cmd := exec.Command("git", "push", remoteURL, branch)
	cmd.Dir = c.repoPath
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("push failed: %w\n%s", err, string(output))
	}

	// Fetch to update tracking info so ahead/behind counts are correct
	fetchCmd := exec.Command("git", "fetch", "origin")
	fetchCmd.Dir = c.repoPath
	fetchCmd.CombinedOutput() // Ignore errors

	return nil
}

// getAuthenticatedRemoteURL gets the origin URL and adds the token
func (c *Client) getAuthenticatedRemoteURL() (string, error) {
	cmd := exec.Command("git", "remote", "get-url", "origin")
	cmd.Dir = c.repoPath
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("failed to get remote URL: %w", err)
	}

	remoteURL := strings.TrimSpace(string(output))

	// Strip any existing credentials from the URL
	remoteURL = c.stripCredentials(remoteURL)

	// Add our token
	return c.buildAuthURL(remoteURL), nil
}

// stripCredentials removes any existing credentials from a URL
func (c *Client) stripCredentials(url string) string {
	// Handle https://token@github.com/... format
	if strings.Contains(url, "@github.com") {
		// Extract the part after @
		atIndex := strings.Index(url, "@github.com")
		if atIndex > 0 {
			return "https://github.com" + url[atIndex+len("@github.com"):]
		}
	}
	return url
}

// Status represents the git status of a repository
type Status struct {
	Branch    string   `json:"branch"`
	Clean     bool     `json:"clean"`
	Ahead     int      `json:"ahead"`
	Behind    int      `json:"behind"`
	Modified  []string `json:"modified,omitempty"`
	Untracked []string `json:"untracked,omitempty"`
	Staged    []string `json:"staged,omitempty"`
}

// Status returns the current git status
func (c *Client) Status() (*Status, error) {
	status := &Status{
		Clean: true,
	}

	// Get current branch
	branchCmd := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD")
	branchCmd.Dir = c.repoPath
	branchOutput, err := branchCmd.Output()
	if err == nil {
		status.Branch = strings.TrimSpace(string(branchOutput))
	}

	// Get status
	statusCmd := exec.Command("git", "status", "--porcelain")
	statusCmd.Dir = c.repoPath
	statusOutput, err := statusCmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to get status: %w", err)
	}

	lines := strings.Split(strings.TrimSpace(string(statusOutput)), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		status.Clean = false

		if len(line) < 3 {
			continue
		}

		indicator := line[:2]
		filename := strings.TrimSpace(line[3:])

		switch {
		case indicator[0] == '?':
			status.Untracked = append(status.Untracked, filename)
		case indicator[0] != ' ':
			status.Staged = append(status.Staged, filename)
		case indicator[1] != ' ':
			status.Modified = append(status.Modified, filename)
		}
	}

	// Get ahead/behind
	revCmd := exec.Command("git", "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	revCmd.Dir = c.repoPath
	revOutput, err := revCmd.Output()
	if err == nil {
		parts := strings.Fields(string(revOutput))
		if len(parts) == 2 {
			fmt.Sscanf(parts[0], "%d", &status.Ahead)
			fmt.Sscanf(parts[1], "%d", &status.Behind)
		}
	}

	return status, nil
}

// Add stages files for commit
func (c *Client) Add(paths ...string) error {
	args := append([]string{"add"}, paths...)
	cmd := exec.Command("git", args...)
	cmd.Dir = c.repoPath
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("add failed: %w\n%s", err, string(output))
	}
	return nil
}

// Commit creates a new commit
func (c *Client) Commit(message string) error {
	cmd := exec.Command("git", "commit", "-m", message)
	cmd.Dir = c.repoPath
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("commit failed: %w\n%s", err, string(output))
	}
	return nil
}

// AddAndCommit is a convenience method to add and commit in one operation
func (c *Client) AddAndCommit(path, message string) error {
	if err := c.Add(path); err != nil {
		return err
	}
	return c.Commit(message)
}

// buildAuthURL inserts the token into a GitHub URL
func (c *Client) buildAuthURL(url string) string {
	if c.token == "" {
		return url
	}

	// Handle HTTPS URLs
	if strings.HasPrefix(url, "https://github.com/") {
		return strings.Replace(url, "https://github.com/", fmt.Sprintf("https://%s@github.com/", c.token), 1)
	}

	// Handle git@ URLs - convert to https
	if strings.HasPrefix(url, "git@github.com:") {
		path := strings.TrimPrefix(url, "git@github.com:")
		return fmt.Sprintf("https://%s@github.com/%s", c.token, path)
	}

	return url
}

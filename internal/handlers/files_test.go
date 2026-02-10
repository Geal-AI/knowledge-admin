package handlers

import (
	"path/filepath"
	"testing"
)

func TestIsPathWithin(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		base     string
		expected bool
	}{
		{
			name:     "valid path within base",
			path:     "/repo/data/file.md",
			base:     "/repo/data",
			expected: true,
		},
		{
			name:     "valid nested path",
			path:     "/repo/data/subdir/file.md",
			base:     "/repo/data",
			expected: true,
		},
		{
			name:     "path traversal attack",
			path:     "/repo/data/../secret/file.md",
			base:     "/repo/data",
			expected: false,
		},
		{
			name:     "path prefix attack - similar directory name",
			path:     "/repo/data-evil/file.md",
			base:     "/repo/data",
			expected: false,
		},
		{
			name:     "path is exactly base",
			path:     "/repo/data",
			base:     "/repo/data",
			expected: true,
		},
		{
			name:     "completely different path",
			path:     "/other/path/file.md",
			base:     "/repo/data",
			expected: false,
		},
		{
			name:     "double traversal",
			path:     "/repo/data/../../etc/passwd",
			base:     "/repo/data",
			expected: false,
		},
		{
			name:     "hidden traversal with dots",
			path:     "/repo/data/.../file.md",
			base:     "/repo/data",
			expected: true, // ... is a valid directory name
		},
		{
			name:     "base with trailing slash",
			path:     "/repo/data/file.md",
			base:     "/repo/data/",
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Convert to absolute paths for the test
			absPath, _ := filepath.Abs(tt.path)
			absBase, _ := filepath.Abs(tt.base)

			result := isPathWithin(absPath, absBase)
			if result != tt.expected {
				t.Errorf("isPathWithin(%q, %q) = %v, expected %v", tt.path, tt.base, result, tt.expected)
			}
		})
	}
}

func TestExpandHomePath(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		expected string
	}{
		{
			name:     "path without tilde",
			path:     "/absolute/path",
			expected: "/absolute/path",
		},
		{
			name:     "relative path",
			path:     "relative/path",
			expected: "relative/path",
		},
		{
			name:     "empty path",
			path:     "",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := expandHomePath(tt.path)
			// For non-tilde paths (including empty), should return unchanged
			if len(tt.path) == 0 || tt.path[0] != '~' {
				if result != tt.expected {
					t.Errorf("expandHomePath(%q) = %q, expected %q", tt.path, result, tt.expected)
				}
			}
		})
	}

	// Test tilde expansion separately since home dir varies
	t.Run("path with tilde", func(t *testing.T) {
		result := expandHomePath("~/test")
		if result == "~/test" {
			t.Error("expandHomePath should expand ~ to home directory")
		}
		if len(result) > 0 && result[0] == '~' {
			t.Error("Result should not start with ~")
		}
	})
}

package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/geal-ai/knowledge-admin/internal/database"
)

func setupTestDB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("failed to create test database: %v", err)
	}
	return db
}

func TestAuth_NoSession(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	authMiddleware := Auth(db)

	// Handler that should not be reached
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("Handler should not be called without session")
	})

	req := httptest.NewRequest("GET", "/api/test", nil)
	rr := httptest.NewRecorder()

	authMiddleware(handler).ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rr.Code)
	}
}

func TestAuth_InvalidSession(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	authMiddleware := Auth(db)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("Handler should not be called with invalid session")
	})

	req := httptest.NewRequest("GET", "/api/test", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "invalid-session-id"})
	rr := httptest.NewRecorder()

	authMiddleware(handler).ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rr.Code)
	}
}

func TestAuth_ValidSession(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create user and session
	user, err := db.CreateUser("google-auth", "auth@example.com", "Auth User", "")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	session, err := db.CreateSession(user.ID, 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	authMiddleware := Auth(db)

	handlerCalled := false
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCalled = true
		// Check that user is in context
		ctxUser := GetUser(r.Context())
		if ctxUser == nil {
			t.Error("User should be in context")
			return
		}
		if ctxUser.Email != "auth@example.com" {
			t.Errorf("Expected email auth@example.com, got %s", ctxUser.Email)
		}
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest("GET", "/api/test", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: session.ID})
	rr := httptest.NewRecorder()

	authMiddleware(handler).ServeHTTP(rr, req)

	if !handlerCalled {
		t.Error("Handler should have been called")
	}
	if rr.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rr.Code)
	}
}

func TestGetUser_NoUser(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/test", nil)
	user := GetUser(req.Context())
	if user != nil {
		t.Error("Expected nil user when not in context")
	}
}

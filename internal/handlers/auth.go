package handlers

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/geal-ai/knowledge-admin/internal/database"
	"github.com/geal-ai/knowledge-admin/internal/middleware"
	"github.com/geal-ai/knowledge-admin/pkg/config"
	"github.com/geal-ai/knowledge-admin/pkg/notifications"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
	"golang.org/x/oauth2/google"
	"golang.org/x/oauth2/microsoft"
)

// AuthHandler handles authentication endpoints
type AuthHandler struct {
	db              *database.DB
	config          *config.Config
	googleConfig    *oauth2.Config
	githubConfig    *oauth2.Config
	microsoftConfig *oauth2.Config
	pushover        *notifications.PushoverClient
}

// NewAuthHandler creates a new auth handler
func NewAuthHandler(db *database.DB, cfg *config.Config) *AuthHandler {
	h := &AuthHandler{
		db:       db,
		config:   cfg,
		pushover: notifications.NewPushoverClient(cfg.PushoverUserKey, cfg.PushoverAPIToken),
	}

	// Setup Google OAuth if configured
	if cfg.GoogleClientID != "" && cfg.GoogleClientSecret != "" {
		h.googleConfig = &oauth2.Config{
			ClientID:     cfg.GoogleClientID,
			ClientSecret: cfg.GoogleClientSecret,
			RedirectURL:  cfg.GoogleRedirectURL,
			Scopes:       []string{"openid", "email", "profile"},
			Endpoint:     google.Endpoint,
		}
	}

	// Setup GitHub OAuth if configured
	if cfg.GitHubClientID != "" && cfg.GitHubClientSecret != "" {
		h.githubConfig = &oauth2.Config{
			ClientID:     cfg.GitHubClientID,
			ClientSecret: cfg.GitHubClientSecret,
			RedirectURL:  cfg.GitHubRedirectURL,
			Scopes:       []string{"user:email", "read:user"},
			Endpoint:     github.Endpoint,
		}
	}

	// Setup Microsoft OAuth if configured
	if cfg.MicrosoftClientID != "" && cfg.MicrosoftClientSecret != "" {
		h.microsoftConfig = &oauth2.Config{
			ClientID:     cfg.MicrosoftClientID,
			ClientSecret: cfg.MicrosoftClientSecret,
			RedirectURL:  cfg.MicrosoftRedirectURL,
			Scopes:       []string{"openid", "email", "profile", "User.Read"},
			Endpoint:     microsoft.AzureADEndpoint("common"),
		}
	}

	return h
}

// GoogleLogin initiates Google OAuth flow
func (h *AuthHandler) GoogleLogin(w http.ResponseWriter, r *http.Request) {
	if h.googleConfig == nil {
		http.Error(w, "Google OAuth not configured", http.StatusNotImplemented)
		return
	}
	h.initiateOAuth(w, r, h.googleConfig, "google")
}

// GitHubLogin initiates GitHub OAuth flow
func (h *AuthHandler) GitHubLogin(w http.ResponseWriter, r *http.Request) {
	if h.githubConfig == nil {
		http.Error(w, "GitHub OAuth not configured", http.StatusNotImplemented)
		return
	}
	h.initiateOAuth(w, r, h.githubConfig, "github")
}

// MicrosoftLogin initiates Microsoft OAuth flow
func (h *AuthHandler) MicrosoftLogin(w http.ResponseWriter, r *http.Request) {
	if h.microsoftConfig == nil {
		http.Error(w, "Microsoft OAuth not configured", http.StatusNotImplemented)
		return
	}
	h.initiateOAuth(w, r, h.microsoftConfig, "microsoft")
}

// initiateOAuth is a generic OAuth initiation handler
func (h *AuthHandler) initiateOAuth(w http.ResponseWriter, r *http.Request, oauthConfig *oauth2.Config, provider string) {
	// Generate state token
	state, err := generateStateToken()
	if err != nil {
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}

	// Store state and provider in cookie (Secure=true in production)
	isSecure := !strings.Contains(oauthConfig.RedirectURL, "localhost")
	// OAuth callbacks are cross-site requests, so we need SameSite=None
	// SameSite=None requires Secure=true
	sameSiteMode := http.SameSiteNoneMode
	if !isSecure {
		// For localhost development, use Lax mode since browsers reject SameSite=None without Secure
		sameSiteMode = http.SameSiteLaxMode
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "oauth_state",
		Value:    state,
		Path:     "/",
		MaxAge:   300, // 5 minutes
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: sameSiteMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "oauth_provider",
		Value:    provider,
		Path:     "/",
		MaxAge:   300, // 5 minutes
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: sameSiteMode,
	})

	// Redirect to OAuth provider
	url := oauthConfig.AuthCodeURL(state)
	http.Redirect(w, r, url, http.StatusTemporaryRedirect)
}

// GoogleCallback handles the Google OAuth callback
func (h *AuthHandler) GoogleCallback(w http.ResponseWriter, r *http.Request) {
	h.handleOAuthCallback(w, r, "google", h.googleConfig, h.getGoogleUserInfo)
}

// GitHubCallback handles the GitHub OAuth callback
func (h *AuthHandler) GitHubCallback(w http.ResponseWriter, r *http.Request) {
	h.handleOAuthCallback(w, r, "github", h.githubConfig, h.getGitHubUserInfo)
}

// MicrosoftCallback handles the Microsoft OAuth callback
func (h *AuthHandler) MicrosoftCallback(w http.ResponseWriter, r *http.Request) {
	h.handleOAuthCallback(w, r, "microsoft", h.microsoftConfig, h.getMicrosoftUserInfo)
}

// UserInfo represents generic user information from OAuth providers
type UserInfo struct {
	ID      string
	Email   string
	Name    string
	Picture string
}

// handleOAuthCallback is a generic OAuth callback handler
func (h *AuthHandler) handleOAuthCallback(
	w http.ResponseWriter,
	r *http.Request,
	expectedProvider string,
	oauthConfig *oauth2.Config,
	getUserInfo func(string) (*UserInfo, error),
) {
	// Verify state
	stateCookie, err := r.Cookie("oauth_state")
	if err != nil || stateCookie.Value != r.URL.Query().Get("state") {
		slog.Error("oauth state verification failed",
			"provider", expectedProvider,
			"error", err,
			"state_match", stateCookie != nil && stateCookie.Value == r.URL.Query().Get("state"))
		http.Error(w, "Invalid state", http.StatusBadRequest)
		return
	}

	// Verify provider
	providerCookie, err := r.Cookie("oauth_provider")
	if err != nil || providerCookie.Value != expectedProvider {
		slog.Error("oauth provider verification failed",
			"expected_provider", expectedProvider,
			"cookie_provider", func() string {
				if providerCookie != nil {
					return providerCookie.Value
				}
				return "none"
			}(),
			"error", err)
		http.Error(w, "Invalid provider", http.StatusBadRequest)
		return
	}

	// Clear cookies
	clearCookie := func(name string) {
		http.SetCookie(w, &http.Cookie{
			Name:   name,
			Value:  "",
			Path:   "/",
			MaxAge: -1,
		})
	}
	clearCookie("oauth_state")
	clearCookie("oauth_provider")

	// Exchange code for token
	code := r.URL.Query().Get("code")
	token, err := oauthConfig.Exchange(context.Background(), code)
	if err != nil {
		slog.Error("oauth token exchange failed",
			"provider", expectedProvider,
			"error", err)
		http.Error(w, "Failed to exchange token", http.StatusBadRequest)
		return
	}

	// Get user info from provider
	userInfo, err := getUserInfo(token.AccessToken)
	if err != nil {
		slog.Error("failed to get user info from provider",
			"provider", expectedProvider,
			"error", err)
		http.Error(w, "Failed to get user info", http.StatusInternalServerError)
		return
	}

	// Validate user info
	if userInfo.Email == "" {
		slog.Error("oauth user info missing required email field",
			"provider", expectedProvider,
			"provider_id", userInfo.ID,
			"name", userInfo.Name)
		http.Error(w, "Email address is required. Please ensure your account has a verified email.", http.StatusBadRequest)
		return
	}
	if userInfo.Name == "" {
		slog.Warn("oauth user info missing name, using email as fallback",
			"provider", expectedProvider,
			"provider_id", userInfo.ID,
			"email", userInfo.Email)
		userInfo.Name = userInfo.Email
	}
	if userInfo.ID == "" {
		slog.Error("oauth user info missing required provider_id",
			"provider", expectedProvider,
			"email", userInfo.Email)
		http.Error(w, "Invalid user information from provider", http.StatusInternalServerError)
		return
	}

	// Create or get user
	user, err := h.db.CreateUser(expectedProvider, userInfo.ID, userInfo.Email, userInfo.Name, userInfo.Picture)
	if err != nil {
		slog.Error("failed to create user in database",
			"provider", expectedProvider,
			"provider_id", userInfo.ID,
			"email", userInfo.Email,
			"name", userInfo.Name,
			"error", err)
		http.Error(w, "Failed to create user", http.StatusInternalServerError)
		return
	}

	slog.Info("user authenticated successfully",
		"provider", expectedProvider,
		"user_id", user.ID,
		"email", user.Email)

	// Send notification for new user registration
	// Detect if user was just created (within last 5 seconds)
	if time.Since(user.CreatedAt) < 5*time.Second {
		go func() {
			if err := h.pushover.SendNewUserAlert(expectedProvider, userInfo.Email, userInfo.Name); err != nil {
				slog.Error("failed to send new user notification",
					"provider", expectedProvider,
					"email", userInfo.Email,
					"error", err)
			} else {
				slog.Info("new user notification sent",
					"provider", expectedProvider,
					"email", userInfo.Email)
			}
		}()
	}

	// Create session
	session, err := h.db.CreateSession(user.ID, h.config.SessionDuration)
	if err != nil {
		slog.Error("failed to create session",
			"user_id", user.ID,
			"error", err)
		http.Error(w, "Failed to create session", http.StatusInternalServerError)
		return
	}

	// Set session cookie (Secure=true in production)
	isSecure := !strings.Contains(oauthConfig.RedirectURL, "localhost")
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    session.ID,
		Path:     "/",
		Expires:  session.ExpiresAt,
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: http.SameSiteLaxMode,
	})

	// Redirect to app
	http.Redirect(w, r, "/", http.StatusTemporaryRedirect)
}

// Logout clears the session
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	// Get session cookie
	cookie, err := r.Cookie("session")
	if err == nil {
		h.db.DeleteSession(cookie.Value)
	}

	// Clear session cookie
	http.SetCookie(w, &http.Cookie{
		Name:   "session",
		Value:  "",
		Path:   "/",
		MaxAge: -1,
	})

	http.Redirect(w, r, "/", http.StatusTemporaryRedirect)
}

// Me returns the current user info
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUser(r.Context())
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(user); err != nil {
		slog.Error("failed to encode user response", "error", err)
	}
}

// GetProviders returns which OAuth providers are configured
func (h *AuthHandler) GetProviders(w http.ResponseWriter, r *http.Request) {
	providers := struct {
		Google    bool `json:"google"`
		GitHub    bool `json:"github"`
		Microsoft bool `json:"microsoft"`
	}{
		Google:    h.googleConfig != nil,
		GitHub:    h.githubConfig != nil,
		Microsoft: h.microsoftConfig != nil,
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(providers); err != nil {
		slog.Error("failed to encode providers response", "error", err)
	}
}

// getGoogleUserInfo fetches user info from Google
func (h *AuthHandler) getGoogleUserInfo(accessToken string) (*UserInfo, error) {
	req, err := http.NewRequest("GET", "https://www.googleapis.com/oauth2/v3/userinfo", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var data struct {
		Sub     string `json:"sub"`
		Email   string `json:"email"`
		Name    string `json:"name"`
		Picture string `json:"picture"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}

	return &UserInfo{
		ID:      data.Sub,
		Email:   data.Email,
		Name:    data.Name,
		Picture: data.Picture,
	}, nil
}

// getGitHubUserInfo fetches user info from GitHub
func (h *AuthHandler) getGitHubUserInfo(accessToken string) (*UserInfo, error) {
	// Get user profile
	req, err := http.NewRequest("GET", "https://api.github.com/user", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var data struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		AvatarURL string `json:"avatar_url"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}

	// If email is private, fetch from emails endpoint
	email := data.Email
	if email == "" {
		email, _ = h.getGitHubPrimaryEmail(accessToken)
	}

	name := data.Name
	if name == "" {
		name = data.Login
	}

	return &UserInfo{
		ID:      fmt.Sprintf("%d", data.ID),
		Email:   email,
		Name:    name,
		Picture: data.AvatarURL,
	}, nil
}

// getGitHubPrimaryEmail fetches the primary email from GitHub
func (h *AuthHandler) getGitHubPrimaryEmail(accessToken string) (string, error) {
	req, err := http.NewRequest("GET", "https://api.github.com/user/emails", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var emails []struct {
		Email   string `json:"email"`
		Primary bool   `json:"primary"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&emails); err != nil {
		return "", err
	}

	for _, e := range emails {
		if e.Primary {
			return e.Email, nil
		}
	}

	if len(emails) > 0 {
		return emails[0].Email, nil
	}

	return "", fmt.Errorf("no email found")
}

// getMicrosoftUserInfo fetches user info from Microsoft
func (h *AuthHandler) getMicrosoftUserInfo(accessToken string) (*UserInfo, error) {
	req, err := http.NewRequest("GET", "https://graph.microsoft.com/v1.0/me", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// Check for non-200 status
	if resp.StatusCode != http.StatusOK {
		body := make([]byte, 1024)
		resp.Body.Read(body)
		slog.Error("microsoft graph api error",
			"status", resp.StatusCode,
			"body", string(body))
		return nil, fmt.Errorf("microsoft graph api returned status %d", resp.StatusCode)
	}

	var data struct {
		ID                string `json:"id"`
		DisplayName       string `json:"displayName"`
		Mail              string `json:"mail"`
		UserPrincipalName string `json:"userPrincipalName"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, fmt.Errorf("failed to decode microsoft user info: %w", err)
	}

	// Log what we received for debugging
	slog.Info("microsoft user info received",
		"id", data.ID,
		"displayName", data.DisplayName,
		"mail", data.Mail,
		"userPrincipalName", data.UserPrincipalName)

	// Use mail if available, otherwise userPrincipalName
	email := data.Mail
	if email == "" {
		email = data.UserPrincipalName
	}

	return &UserInfo{
		ID:      data.ID,
		Email:   email,
		Name:    data.DisplayName,
		Picture: "", // Microsoft Graph doesn't provide avatar URL by default
	}, nil
}

func generateStateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate state: %w", err)
	}
	return base64.URLEncoding.EncodeToString(b), nil
}

package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/geal-ai/knowledge-admin/internal/database"
	"github.com/geal-ai/knowledge-admin/internal/handlers"
	"github.com/geal-ai/knowledge-admin/internal/middleware"
	"github.com/geal-ai/knowledge-admin/pkg/config"
	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/joho/godotenv"
)

func main() {
	// Load .env if exists
	_ = godotenv.Load()

	// Setup logger
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// Load config
	cfg, err := config.LoadFromEnv()
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	// Open database
	db, err := database.Open(cfg.DatabasePath)
	if err != nil {
		slog.Error("failed to open database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	// Setup router
	router := setupRouter(db, cfg)

	// Create server
	srv := &http.Server{
		Addr:         cfg.Addr(),
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Start server
	go func() {
		slog.Info("starting server", "addr", cfg.Addr())
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	// Wait for shutdown signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("server forced to shutdown", "error", err)
	}

	slog.Info("server stopped")
}

func setupRouter(db *database.DB, cfg *config.Config) *chi.Mux {
	r := chi.NewRouter()

	// Middleware
	r.Use(chimw.RequestID)
	r.Use(chimw.RealIP)
	r.Use(chimw.Logger)
	r.Use(chimw.Recoverer)
	r.Use(chimw.Timeout(60 * time.Second))

	// CORS
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"http://localhost:5173", "http://localhost:3000"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Initialize task store for async operations
	taskStore := handlers.NewTaskStore()

	// Initialize handlers
	authHandler := handlers.NewAuthHandler(db, cfg)
	repoHandler := handlers.NewRepoHandler(db, cfg)
	fileHandler := handlers.NewFileHandler(db, cfg)
	agentHandler := handlers.NewAgentHandler(db, cfg, taskStore)
	taskHandler := handlers.NewTaskHandler(taskStore)

	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})

	// Auth routes (no auth required)
	r.Get("/auth/providers", authHandler.GetProviders)
	r.Get("/auth/google", authHandler.GoogleLogin)
	r.Get("/auth/google/callback", authHandler.GoogleCallback)
	r.Get("/auth/github", authHandler.GitHubLogin)
	r.Get("/auth/github/callback", authHandler.GitHubCallback)
	r.Get("/auth/microsoft", authHandler.MicrosoftLogin)
	r.Get("/auth/microsoft/callback", authHandler.MicrosoftCallback)
	r.Post("/auth/logout", authHandler.Logout)

	// API routes (auth required)
	r.Route("/api", func(r chi.Router) {
		r.Use(middleware.Auth(db))

		// Current user
		r.Get("/me", authHandler.Me)

		// Repos
		r.Get("/repos", repoHandler.ListRepos)
		r.Post("/repos", repoHandler.CreateRepo)
		r.Get("/repos/{id}", repoHandler.GetRepo)
		r.Delete("/repos/{id}", repoHandler.DeleteRepo)
		r.Post("/repos/{id}/pull", repoHandler.PullRepo)
		r.Post("/repos/{id}/push", repoHandler.PushRepo)
		r.Get("/repos/{id}/status", repoHandler.StatusRepo)

		// Sharing
		r.Get("/repos/{id}/users", repoHandler.ListRepoUsers)
		r.Post("/repos/{id}/share", repoHandler.ShareRepo)
		r.Delete("/repos/{id}/users/{userId}", repoHandler.UnshareRepo)

		// Files
		r.Get("/repos/{id}/tree", fileHandler.GetTree)
		r.Get("/repos/{id}/files/*", fileHandler.GetFile)
		r.Put("/repos/{id}/files/*", fileHandler.WriteFile)
		r.Post("/repos/{id}/files", fileHandler.CreateFile)
		r.Delete("/repos/{id}/files/*", fileHandler.DeleteFile)
		r.Post("/repos/{id}/upload", fileHandler.UploadFile)

		// Agent processing
		r.Post("/repos/{id}/agent/process-file", agentHandler.ProcessFile)
		r.Post("/repos/{id}/agent/process-url", agentHandler.ProcessURL)
		r.Post("/repos/{id}/agent/process-research", agentHandler.ProcessResearch)

		// Async task status
		r.Get("/tasks/{taskId}", taskHandler.GetTask)
		r.Get("/tasks/{taskId}/stream", taskHandler.StreamTask)

		// AI
		r.Post("/generate-commit-message", fileHandler.GenerateCommitMessage)
	})

	// Serve static files (frontend)
	workDir, _ := os.Getwd()
	staticDir := fmt.Sprintf("%s/web/dist", workDir)
	fileServer(r, staticDir)

	return r
}

// fileServer serves static files with SPA fallback
func fileServer(r chi.Router, staticDir string) {
	fs := http.FileServer(http.Dir(staticDir))
	indexPath := staticDir + "/index.html"

	// Serve index.html for root
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, indexPath)
	})

	// Serve static assets
	r.Get("/assets/*", func(w http.ResponseWriter, r *http.Request) {
		fs.ServeHTTP(w, r)
	})

	// Serve favicon
	r.Get("/favicon.svg", func(w http.ResponseWriter, r *http.Request) {
		fs.ServeHTTP(w, r)
	})

	// SPA fallback - serve index.html for any unmatched routes
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, indexPath)
	})
}

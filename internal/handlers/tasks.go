package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// TaskStatus represents the status of an async task
type TaskStatus string

const (
	TaskStatusPending   TaskStatus = "pending"
	TaskStatusRunning   TaskStatus = "running"
	TaskStatusCompleted TaskStatus = "completed"
	TaskStatusFailed    TaskStatus = "failed"
)

// Task represents an async task
type Task struct {
	ID        string      `json:"id"`
	Type      string      `json:"type"`
	Status    TaskStatus  `json:"status"`
	Progress  string      `json:"progress,omitempty"`
	Result    interface{} `json:"result,omitempty"`
	Error     string      `json:"error,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

// TaskUpdate is sent to SSE subscribers
type TaskUpdate struct {
	TaskID   string      `json:"task_id"`
	Status   TaskStatus  `json:"status"`
	Progress string      `json:"progress,omitempty"`
	Result   interface{} `json:"result,omitempty"`
	Error    string      `json:"error,omitempty"`
}

// TaskStore manages async tasks (in-memory for simplicity)
type TaskStore struct {
	mu          sync.RWMutex
	tasks       map[string]*Task
	subscribers map[string][]chan TaskUpdate // taskID -> subscribers
}

// NewTaskStore creates a new task store
func NewTaskStore() *TaskStore {
	store := &TaskStore{
		tasks:       make(map[string]*Task),
		subscribers: make(map[string][]chan TaskUpdate),
	}
	// Start cleanup goroutine
	go store.cleanup()
	return store
}

// Subscribe creates a channel to receive updates for a task
func (s *TaskStore) Subscribe(taskID string) chan TaskUpdate {
	s.mu.Lock()
	defer s.mu.Unlock()

	ch := make(chan TaskUpdate, 10)
	s.subscribers[taskID] = append(s.subscribers[taskID], ch)
	return ch
}

// Unsubscribe removes a subscriber channel
func (s *TaskStore) Unsubscribe(taskID string, ch chan TaskUpdate) {
	s.mu.Lock()
	defer s.mu.Unlock()

	subs := s.subscribers[taskID]
	for i, sub := range subs {
		if sub == ch {
			s.subscribers[taskID] = append(subs[:i], subs[i+1:]...)
			close(ch)
			break
		}
	}
}

// notify sends an update to all subscribers
func (s *TaskStore) notify(taskID string, update TaskUpdate) {
	subs := s.subscribers[taskID]
	for _, ch := range subs {
		select {
		case ch <- update:
		default:
			// Channel full, skip
		}
	}
}

// Create creates a new task
func (s *TaskStore) Create(taskType string) *Task {
	s.mu.Lock()
	defer s.mu.Unlock()

	task := &Task{
		ID:        uuid.New().String(),
		Type:      taskType,
		Status:    TaskStatusPending,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	s.tasks[task.ID] = task
	return task
}

// Get retrieves a task by ID
func (s *TaskStore) Get(id string) *Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tasks[id]
}

// UpdateStatus updates the status of a task
func (s *TaskStore) UpdateStatus(id string, status TaskStatus, progress string) {
	s.mu.Lock()
	if task, ok := s.tasks[id]; ok {
		task.Status = status
		task.Progress = progress
		task.UpdatedAt = time.Now()
	}
	s.notify(id, TaskUpdate{
		TaskID:   id,
		Status:   status,
		Progress: progress,
	})
	s.mu.Unlock()
}

// Complete marks a task as completed with result
func (s *TaskStore) Complete(id string, result interface{}) {
	s.mu.Lock()
	if task, ok := s.tasks[id]; ok {
		task.Status = TaskStatusCompleted
		task.Result = result
		task.UpdatedAt = time.Now()
	}
	s.notify(id, TaskUpdate{
		TaskID: id,
		Status: TaskStatusCompleted,
		Result: result,
	})
	s.mu.Unlock()
}

// Fail marks a task as failed with error
func (s *TaskStore) Fail(id string, err string) {
	s.mu.Lock()
	if task, ok := s.tasks[id]; ok {
		task.Status = TaskStatusFailed
		task.Error = err
		task.UpdatedAt = time.Now()
	}
	s.notify(id, TaskUpdate{
		TaskID: id,
		Status: TaskStatusFailed,
		Error:  err,
	})
	s.mu.Unlock()
}

// cleanup removes old completed/failed tasks (runs every 5 minutes)
func (s *TaskStore) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	for range ticker.C {
		s.mu.Lock()
		cutoff := time.Now().Add(-30 * time.Minute)
		for id, task := range s.tasks {
			if (task.Status == TaskStatusCompleted || task.Status == TaskStatusFailed) &&
				task.UpdatedAt.Before(cutoff) {
				delete(s.tasks, id)
			}
		}
		s.mu.Unlock()
	}
}

// TaskHandler handles task status requests
type TaskHandler struct {
	store *TaskStore
}

// NewTaskHandler creates a new task handler
func NewTaskHandler(store *TaskStore) *TaskHandler {
	return &TaskHandler{store: store}
}

// GetTask returns the status of a task
func (h *TaskHandler) GetTask(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "taskId")
	if taskID == "" {
		http.Error(w, "Task ID required", http.StatusBadRequest)
		return
	}

	task := h.store.Get(taskID)
	if task == nil {
		http.Error(w, "Task not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(task)
}

// StreamTask streams task updates via Server-Sent Events
func (h *TaskHandler) StreamTask(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "taskId")
	if taskID == "" {
		http.Error(w, "Task ID required", http.StatusBadRequest)
		return
	}

	task := h.store.Get(taskID)
	if task == nil {
		http.Error(w, "Task not found", http.StatusNotFound)
		return
	}

	// Set SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // Disable nginx buffering

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}

	// Send initial state
	initialData, _ := json.Marshal(TaskUpdate{
		TaskID:   task.ID,
		Status:   task.Status,
		Progress: task.Progress,
		Result:   task.Result,
		Error:    task.Error,
	})
	fmt.Fprintf(w, "data: %s\n\n", initialData)
	flusher.Flush()

	// If already completed/failed, we're done
	if task.Status == TaskStatusCompleted || task.Status == TaskStatusFailed {
		return
	}

	// Subscribe to updates
	ch := h.store.Subscribe(taskID)
	defer h.store.Unsubscribe(taskID, ch)

	slog.Info("SSE client connected for task", "task_id", taskID)

	// Heartbeat to keep connection alive during long operations
	// Use 5 seconds to be more aggressive about keeping proxies happy
	heartbeat := time.NewTicker(5 * time.Second)
	defer heartbeat.Stop()

	// Stream updates
	for {
		select {
		case <-r.Context().Done():
			slog.Info("SSE client disconnected", "task_id", taskID)
			return
		case <-heartbeat.C:
			// Send heartbeat comment (SSE comments start with :)
			fmt.Fprintf(w, ": heartbeat\n\n")
			flusher.Flush()
		case update, ok := <-ch:
			if !ok {
				return
			}
			data, _ := json.Marshal(update)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()

			// Close after completion
			if update.Status == TaskStatusCompleted || update.Status == TaskStatusFailed {
				return
			}
		}
	}
}

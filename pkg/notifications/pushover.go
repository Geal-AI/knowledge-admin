package notifications

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// PushoverClient sends notifications via Pushover
type PushoverClient struct {
	UserKey  string
	APIToken string
	Enabled  bool
}

// NewPushoverClient creates a new Pushover client
func NewPushoverClient(userKey, apiToken string) *PushoverClient {
	enabled := userKey != "" && apiToken != ""
	return &PushoverClient{
		UserKey:  userKey,
		APIToken: apiToken,
		Enabled:  enabled,
	}
}

// Message represents a Pushover message
type Message struct {
	Token    string `json:"token"`
	User     string `json:"user"`
	Message  string `json:"message"`
	Title    string `json:"title,omitempty"`
	Priority int    `json:"priority,omitempty"` // -2 to 2
	Sound    string `json:"sound,omitempty"`
	URL      string `json:"url,omitempty"`
	URLTitle string `json:"url_title,omitempty"`
}

// Send sends a notification via Pushover
func (p *PushoverClient) Send(title, message string) error {
	if !p.Enabled {
		return nil // Silently skip if not configured
	}

	msg := Message{
		Token:    p.APIToken,
		User:     p.UserKey,
		Title:    title,
		Message:  message,
		Priority: 0,
	}

	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("failed to marshal pushover message: %w", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(
		"https://api.pushover.net/1/messages.json",
		"application/json",
		bytes.NewBuffer(payload),
	)
	if err != nil {
		return fmt.Errorf("failed to send pushover notification: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("pushover API returned status %d", resp.StatusCode)
	}

	return nil
}

// SendNewUserAlert sends a notification when a new user registers
func (p *PushoverClient) SendNewUserAlert(provider, email, name string) error {
	title := "🆕 New User Registration"
	message := fmt.Sprintf(
		"Provider: %s\nEmail: %s\nName: %s",
		provider,
		email,
		name,
	)
	return p.Send(title, message)
}

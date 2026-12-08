package ai

import "context"

type ChatMessage struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

type ChatRequest struct {
	SystemPrompt string
	Messages     []ChatMessage
	Temperature  float64
}

// Provider streams AI assistant completions token by token.
type Provider interface {
	Name() string
	StreamChat(ctx context.Context, req ChatRequest, onToken func(string)) error
}

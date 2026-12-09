package ai

import (
	"context"
	"time"
)

// DefaultRequestTimeout bounds one AI call. Without it a stalled server or a
// hung CLI left the review spinner running forever and leaked a goroutine.
const DefaultRequestTimeout = 120 * time.Second

const maxAIResponseBytes = 4 << 20

type ChatMessage struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

type ChatRequest struct {
	SystemPrompt string
	Messages     []ChatMessage
	Temperature  float64
	// Timeout overrides DefaultRequestTimeout for this request.
	Timeout time.Duration
}

// EffectiveTimeout returns the timeout to apply, falling back to the default.
func (r ChatRequest) EffectiveTimeout() time.Duration {
	if r.Timeout > 0 {
		return r.Timeout
	}
	return DefaultRequestTimeout
}

// Provider streams AI assistant completions token by token.
type Provider interface {
	Name() string
	StreamChat(ctx context.Context, req ChatRequest, onToken func(string)) error
}

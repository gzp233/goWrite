package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gzp233/goWrite/internal/netpolicy"
)

// DeepSeekProvider streams completions from an OpenAI-compatible HTTP SSE endpoint.
type DeepSeekProvider struct {
	BaseURL string
	APIKey  string
	Model   string
	Client  *http.Client
}

func NewDeepSeekProvider(baseURL, apiKey, model string) *DeepSeekProvider {
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}
	if model == "" {
		model = "deepseek-chat"
	}
	return &DeepSeekProvider{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		Model:   model,
		// No client timeout: StreamChat owns the deadline through context so a
		// caller can also cancel it.
		Client: &http.Client{},
	}
}

func (p *DeepSeekProvider) Name() string { return "DeepSeek SSE" }

func (p *DeepSeekProvider) StreamChat(ctx context.Context, req ChatRequest, onToken func(string)) error {
	if p.APIKey == "" {
		return errors.New("DeepSeek API Key 未配置，请在应用内「系统配置」填写 ai.deepseek.api_key")
	}
	// Always bound the call: a stalled SSE stream would otherwise hang the
	// review panel and leak this goroutine for the life of the process.
	ctx, cancel := context.WithTimeout(ctx, req.EffectiveTimeout())
	defer cancel()

	msgs := make([]ChatMessage, 0, len(req.Messages)+1)
	if req.SystemPrompt != "" {
		msgs = append(msgs, ChatMessage{Role: "system", Content: req.SystemPrompt})
	}
	msgs = append(msgs, req.Messages...)

	temp := req.Temperature
	if temp <= 0 {
		temp = 0.4
	}
	payload := map[string]any{
		"model":       p.Model,
		"messages":    msgs,
		"stream":      true,
		"temperature": temp,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	base, err := netpolicy.ParseURL(p.BaseURL)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(base.Path, "/v1") {
		base = base.JoinPath("v1")
	}
	endpoint := base.JoinPath("chat/completions")
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Authorization", "Bearer "+p.APIKey)

	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := safeClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("deepseek status %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}

	limited := &io.LimitedReader{R: resp.Body, N: maxAIResponseBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if limited.N == 0 {
			return errors.New("AI 响应超过大小限制")
		}
		if data == "[DONE]" {
			return nil
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Content != "" && onToken != nil {
				onToken(ch.Delta.Content)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("AI 请求已超时或取消：%w", ctx.Err())
		}
		return err
	}
	if ctx.Err() != nil {
		return fmt.Errorf("AI 请求已超时或取消：%w", ctx.Err())
	}
	if limited.N == 0 {
		return errors.New("AI 响应超过大小限制")
	}
	return errors.New("AI 响应在完成前中断")
}

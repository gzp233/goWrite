package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// AgyCLIProvider bridges local `agy` CLI using `--input-format stream-json`
// and `--output-format stream-json` over stdin/stdout NDJSON so large novel
// contexts never hit OS command-line argument length limits.
type AgyCLIProvider struct {
	BinaryPath string
	ExtraArgs  []string
}

func NewAgyCLIProvider(binaryPath string, extraArgs []string) *AgyCLIProvider {
	if binaryPath == "" {
		binaryPath = "agy"
	}
	return &AgyCLIProvider{BinaryPath: binaryPath, ExtraArgs: extraArgs}
}

func (p *AgyCLIProvider) Name() string { return "Agy CLI (stream-json)" }

func (p *AgyCLIProvider) StreamChat(ctx context.Context, req ChatRequest, onToken func(string)) error {
	// exec.CommandContext kills the process when the deadline passes, so a
	// hung CLI cannot pin a goroutine and the review spinner forever.
	ctx, cancel := context.WithTimeout(ctx, req.EffectiveTimeout())
	defer cancel()

	args := []string{
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--disable-slash-commands",
	}
	args = append(args, p.ExtraArgs...)

	cmd := exec.CommandContext(ctx, p.BinaryPath, args...)
	configureCmdPlatform(cmd)

	var promptBuf strings.Builder
	if req.SystemPrompt != "" {
		promptBuf.WriteString("[System]\n")
		promptBuf.WriteString(req.SystemPrompt)
		promptBuf.WriteString("\n\n")
	}
	for _, m := range req.Messages {
		fmt.Fprintf(&promptBuf, "[%s]\n%s\n\n", m.Role, m.Content)
	}
	promptBuf.WriteString("请直接输出文本分析或修改建议，不要修改工作区文件。")

	inMsg := map[string]any{
		"event": "user",
		"message": map[string]any{
			"content": promptBuf.String(),
		},
	}
	inBytes, err := json.Marshal(inMsg)
	if err != nil {
		return err
	}
	inBytes = append(inBytes, '\n')
	cmd.Stdin = bytes.NewReader(inBytes)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", p.BinaryPath, err)
	}

	stopReading := context.AfterFunc(ctx, func() {
		_ = stdout.Close()
		_ = stderr.Close()
	})
	defer stopReading()
	var errBuf strings.Builder
	errDone := make(chan struct{})
	go func() {
		defer close(errDone)
		_, _ = io.Copy(&errBuf, io.LimitReader(stderr, 4096))
		_, _ = io.Copy(io.Discard, stderr)
	}()

	var streamed bool
	var resultErr error
	limited := &io.LimitedReader{R: stdout, N: maxAIResponseBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		ev := parseAgyStreamLine(line)
		if ev.errMsg != "" {
			resultErr = errors.New(ev.errMsg)
			continue
		}
		if ev.delta != "" {
			streamed = true
			if onToken != nil {
				onToken(ev.delta)
			}
			continue
		}
		if ev.fallback != "" && !streamed && onToken != nil {
			onToken(ev.fallback)
		}
	}
	scanErr := scanner.Err()
	if limited.N == 0 || scanErr != nil {
		cancel()
	}
	<-errDone
	if limited.N == 0 {
		_ = cmd.Wait()
		return errors.New("AI 响应超过大小限制")
	}
	if scanErr != nil {
		_ = cmd.Wait()
		return scanErr
	}

	if waitErr := cmd.Wait(); waitErr != nil {
		if resultErr != nil {
			return resultErr
		}
		if errBuf.Len() > 0 {
			return fmt.Errorf("agy exited: %w (%s)", waitErr, strings.TrimSpace(errBuf.String()))
		}
		return waitErr
	}
	if resultErr != nil {
		return resultErr
	}
	return scanner.Err()
}

type agyStreamEvent struct {
	delta    string
	fallback string
	errMsg   string
}

func parseAgyStreamLine(line string) agyStreamEvent {
	if !strings.HasPrefix(line, "{") {
		return agyStreamEvent{delta: line}
	}
	var env struct {
		Event      string `json:"event"`
		Delta      string `json:"delta"`
		Text       string `json:"text"`
		StepUpdate struct {
			StepType  string `json:"step_type"`
			TextDelta string `json:"text_delta"`
		} `json:"step_update"`
		Result struct {
			Status   string `json:"status"`
			Response string `json:"response"`
			Error    string `json:"error"`
		} `json:"result"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(line), &env); err != nil {
		return agyStreamEvent{}
	}
	switch env.Event {
	case "step_update":
		if env.StepUpdate.StepType == "agent_response" && env.StepUpdate.TextDelta != "" {
			return agyStreamEvent{delta: env.StepUpdate.TextDelta}
		}
	case "result":
		if env.Result.Status == "ERROR" {
			msg := env.Result.Error
			if msg == "" {
				msg = "agy returned ERROR status"
			}
			return agyStreamEvent{errMsg: msg}
		}
		if env.Result.Response != "" {
			return agyStreamEvent{fallback: env.Result.Response}
		}
	}
	if env.Delta != "" {
		return agyStreamEvent{delta: env.Delta}
	}
	if env.Text != "" {
		return agyStreamEvent{delta: env.Text}
	}
	if env.Message.Content != "" {
		return agyStreamEvent{delta: env.Message.Content}
	}
	return agyStreamEvent{}
}

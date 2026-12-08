package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gzp233/goWrite/internal/model"
)

func TestDeepSeekProviderSSEStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			`data: {"choices":[{"delta":{"content":"左手"}}]}`,
			`data: {"choices":[{"delta":{"content":"缺食指"}}]}`,
			`data: [DONE]`,
		}
		for _, c := range chunks {
			fmt.Fprintf(w, "%s\n\n", c)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer srv.Close()

	p := NewDeepSeekProvider(srv.URL, "sk-test", "deepseek-chat")
	var out strings.Builder
	err := p.StreamChat(context.Background(), ChatRequest{
		Messages: []ChatMessage{{Role: "user", Content: "check"}},
	}, func(tok string) {
		out.WriteString(tok)
	})
	if err != nil {
		t.Fatalf("StreamChat failed: %v", err)
	}
	if out.String() != "左手缺食指" {
		t.Fatalf("unexpected stream output: %q", out.String())
	}
}

func TestProviderCallTimesOut(t *testing.T) {
	// A server that accepts the request and then never answers: without the
	// context deadline this blocks for the lifetime of the process.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	p := NewDeepSeekProvider(srv.URL, "sk-test", "deepseek-chat")
	start := time.Now()
	err := p.StreamChat(context.Background(), ChatRequest{
		Messages: []ChatMessage{{Role: "user", Content: "hi"}},
		Timeout:  150 * time.Millisecond,
	}, func(string) {})
	if err == nil {
		t.Fatalf("expected a timeout error")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("call took %s, the deadline did not apply", elapsed)
	}
}

func TestProviderCallCancellable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	p := NewDeepSeekProvider(srv.URL, "sk-test", "deepseek-chat")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- p.StreamChat(ctx, ChatRequest{
			Messages: []ChatMessage{{Role: "user", Content: "hi"}},
			Timeout:  30 * time.Second,
		}, func(string) {})
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("expected cancellation error")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("cancelled call did not return")
	}
}

func TestParseAgyStreamLine(t *testing.T) {
	ev1 := parseAgyStreamLine(`{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"断铁剑"}}`)
	if ev1.delta != "断铁剑" {
		t.Fatalf("unexpected step_update delta: %+v", ev1)
	}
	ev2 := parseAgyStreamLine(`{"event":"result","result":{"status":"SUCCESS","response":"完整回复"}}`)
	if ev2.fallback != "完整回复" || ev2.errMsg != "" {
		t.Fatalf("unexpected result fallback: %+v", ev2)
	}
	ev3 := parseAgyStreamLine(`{"event":"result","result":{"status":"ERROR","error":"bad input"}}`)
	if ev3.errMsg != "bad input" {
		t.Fatalf("expected error message, got %+v", ev3)
	}
	ev4 := parseAgyStreamLine(`{"message":{"content":"整段输出"}}`)
	if ev4.delta != "整段输出" {
		t.Fatalf("unexpected message parse: %+v", ev4)
	}
}

func TestAssembleContextRespectsChapterOrderAndMentions(t *testing.T) {
	book := &model.Book{
		ID: "b1",
		Volumes: []model.Volume{
			{ID: "v1", Name: "V1", ChapterIDs: []string{"ch_012", "ch_040", "ch_085", "ch_092"}},
		},
	}
	chapters := []*model.Chapter{
		{ID: "ch_012", Title: "第12章", Summary: "拾得断铁剑"},
		{ID: "ch_040", Title: "第40章", Summary: "黑风崖断指"},
		{ID: "ch_085", Title: "第85章", Summary: "山顶试探", Characters: []string{"linyuan"}, Body: "正文"},
		{ID: "ch_092", Title: "第92章", Summary: "未来章重塑肉身"},
	}
	chars := []*model.Character{
		{
			ID: "linyuan", Name: "林渊", Realm: "筑基",
			StateLog: []model.StateLogEntry{
				{ChapterID: "ch_012", Label: "得剑"},
				{ChapterID: "ch_040", Label: "左手缺食指"},
				{ChapterID: "ch_092", Label: "重塑肉身"},
			},
		},
	}
	worlds := []*model.WorldEntry{
		{ID: "w1", Title: "天元魔力体系", Content: "屏蔽窥灵术"},
	}
	fs := []model.Foreshadowing{
		{ID: "fs_001", Title: "断铁剑", Status: model.ForeshadowProgressing, Rule: "屏蔽神识"},
		{ID: "fs_002", Title: "已回收旧案", Status: model.ForeshadowResolved, Rule: "不应自动注入"},
	}

	b := AssembleContext(book, chapters, chapters[2], chars, worlds, fs, "结合 @天元魔力体系 检查 @林渊")
	if strings.Contains(b.PromptText, "重塑肉身") {
		t.Fatalf("future ch_092 state leaked into ch_085 context:\n%s", b.PromptText)
	}
	if !strings.Contains(b.PromptText, "左手缺食指") {
		t.Fatalf("expected ch_040 state in ch_085 context:\n%s", b.PromptText)
	}
	if !strings.Contains(b.PromptText, "屏蔽窥灵术") {
		t.Fatalf("expected mentioned world entry in context")
	}
	if strings.Contains(b.PromptText, "已回收旧案") {
		t.Fatalf("resolved foreshadowing should not be auto-injected unless mentioned")
	}
}

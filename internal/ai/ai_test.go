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

func TestAssembleContextWithTimelineAndChapterMentions(t *testing.T) {
	book := &model.Book{
		ID: "b1",
		Volumes: []model.Volume{
			{ID: "v1", Name: "V1", ChapterIDs: []string{"ch_012", "ch_040"}},
		},
	}
	chapters := []*model.Chapter{
		{ID: "ch_012", Title: "第12章：破庙残剑", Summary: "破庙拾得断铁剑"},
		{ID: "ch_040", Title: "第40章：断崖血战", Summary: "黑风崖激战"},
	}
	extras := ContextExtras{
		Timeline: []model.TimelineEvent{
			{ID: "tl_1", Anchor: "天元历三九一年冬", Event: "林渊于破庙拾得断铁剑", ChapterID: "ch_012"},
		},
	}
	b := AssembleContextWithExtras(book, chapters, chapters[1], nil, nil, nil, "请对照 @天元历三九一年冬 和 @第12章：破庙残剑 检查细节", extras)
	if !strings.Contains(b.PromptText, "引用时间线 [天元历三九一年冬]") {
		t.Fatalf("expected timeline mention injected:\n%s", b.PromptText)
	}
	if !strings.Contains(b.PromptText, "破庙拾得断铁剑") {
		t.Fatalf("expected mentioned chapter summary injected:\n%s", b.PromptText)
	}
}

func TestSummaryAndReviewAndGenerationParsers(t *testing.T) {
	sumRaw := "### 剧情摘要\n林渊在天元山顶遭遇探查，凭借**断铁剑**成功瞒天过海。\n### 角色状态变化\n- 林渊：成功隐匿修为并引起大法师怀疑\n- 陈长老：暗中转移"
	sumRes := ParseChapterSummaryResult(sumRaw)
	if !strings.Contains(sumRes.Summary, "断铁剑") || len(sumRes.StateChanges) != 2 || sumRes.StateChanges[0].CharacterName != "林渊" {
		t.Fatalf("unexpected summary parse: %+v", sumRes)
	}

	revRaw := "### 问题清单\n- 【战力毒点】主角跨两阶秒杀反派缺乏铺垫。\n### 优化改写\n林渊借阵法余威才勉强击退强敌。"
	issues, proposed := ParseReviewResponse(revRaw)
	if len(issues) != 1 || issues[0].Evidence != "战力毒点" || proposed != "林渊借阵法余威才勉强击退强敌。" {
		t.Fatalf("unexpected review parse: issues=%+v proposed=%q", issues, proposed)
	}

	charRaw := "```json\n{\"name\":\"苏玄\",\"realm\":\"元婴初期\",\"tags\":[\"反派\",\"大法师\"],\"weapons\":[\"窥灵镜\"],\"current_state\":\"起疑追踪\",\"bio\":\"天元宗护法长老\"}\n```"
	charObj, err := ParseGeneratedCharacter(charRaw)
	if err != nil || charObj.Name != "苏玄" || len(charObj.Weapons) != 1 {
		t.Fatalf("unexpected generated character: %+v err=%v", charObj, err)
	}

	worldRaw := `{"title":"窥灵禁制","category":"法则禁器","content":"阻断神识探查的上古秘术。"}`
	worldObj, err := ParseGeneratedWorldEntry(worldRaw)
	if err != nil || worldObj.Title != "窥灵禁制" {
		t.Fatalf("unexpected generated world entry: %+v err=%v", worldObj, err)
	}

	rulesRaw := "```json\n[{\"title\":\"三段内出冲突\",\"scope\":\"chapter\",\"category\":\"开篇节奏\",\"severity\":\"warn\",\"description\":\"前300字必须出现矛盾\"},{\"title\":\"战力体系前后一致\",\"scope\":\"cross_chapter\",\"category\":\"跨章逻辑\",\"severity\":\"high\",\"description\":\"跨大境界不得无铺垫碾压\"}]\n```"
	rules, err := ParseExtractedRules(rulesRaw)
	if err != nil || len(rules) != 2 || rules[0].EffectiveScope() != model.RuleScopeChapter || rules[1].EffectiveScope() != model.RuleScopeCrossChapter {
		t.Fatalf("unexpected extracted rules: %+v err=%v", rules, err)
	}

	reqSingle := BuildUnifiedCheckPrompt(ContextBundle{}, &model.Chapter{ID: "c1", Title: "T", Body: "正文"}, "", model.RuleScopeChapter, rules, "重点检查主角语气")
	if !strings.Contains(reqSingle.Messages[0].Content, "三段内出冲突") ||
		strings.Contains(reqSingle.Messages[0].Content, "战力体系前后一致") ||
		!strings.Contains(reqSingle.Messages[0].Content, "重点检查主角语气") {
		t.Fatalf("unexpected single-chapter check prompt:\n%s", reqSingle.Messages[0].Content)
	}
	if strings.Contains(reqSingle.SystemPrompt, "### 优化改写") || !strings.Contains(reqSingle.SystemPrompt, "### 检查结果") {
		t.Fatalf("expected rule-by-rule check prompt without full rewrite:\n%s", reqSingle.SystemPrompt)
	}

	reqMulti := BuildUnifiedCheckPrompt(ContextBundle{}, &model.Chapter{ID: "c1", Title: "T", Body: "正文"}, "", model.RuleScopeCrossChapter, rules, "")
	if !strings.Contains(reqMulti.Messages[0].Content, "战力体系前后一致") ||
		strings.Contains(reqMulti.Messages[0].Content, "三段内出冲突") {
		t.Fatalf("unexpected cross-chapter check prompt:\n%s", reqMulti.Messages[0].Content)
	}
	if strings.Contains(reqMulti.SystemPrompt, "### 优化改写") || !strings.Contains(reqMulti.SystemPrompt, "### 检查结果") {
		t.Fatalf("expected multi-chapter prompt without full rewrite:\n%s", reqMulti.SystemPrompt)
	}

	parsedIssues := ParseCheckIssues("### 检查结果\n- 【三段内出冲突｜通过】开头已直接交代悬念。\n2. 【战力体系｜需修改】建议补充灵力反噬代价。")
	if len(parsedIssues) != 2 || parsedIssues[0].Evidence != "三段内出冲突｜通过" || parsedIssues[1].Evidence != "战力体系｜需修改" {
		t.Fatalf("unexpected ParseCheckIssues output: %+v", parsedIssues)
	}
}

func TestMultiChapterContextIncludesWorldTimelineWithoutFutureLeak(t *testing.T) {
	book := &model.Book{
		ID: "b1",
		Volumes: []model.Volume{
			{ID: "v1", Name: "V1", ChapterIDs: []string{"ch_1", "ch_2", "ch_3"}},
		},
	}
	chapters := []*model.Chapter{
		{ID: "ch_1", Title: "第1章", Summary: "第一章摘要", Characters: []string{"c_prev"}},
		{ID: "ch_2", Title: "第2章", Body: "当前章正文"},
		{ID: "ch_3", Title: "第3章", Summary: "未来章摘要"},
	}
	chars := []*model.Character{
		{
			ID: "c_prev", Name: "前文角色",
			StateLog: []model.StateLogEntry{
				{ChapterID: "ch_1", ChapterSeq: 1, Label: "重伤垂危"},
				{ChapterID: "ch_3", ChapterSeq: 3, Label: "未来恢复巅峰"},
			},
		},
	}
	worlds := []*model.WorldEntry{
		{ID: "w1", Category: "修炼体系", Title: "灵力规则", Content: "不可跨阶施法"},
	}
	extras := ContextExtras{
		PrecedingCount:  5,
		IncludeAllWorld: true,
		Timeline: []model.TimelineEvent{
			{ID: "tl_1", Anchor: "初春", Event: "过去事件", ChapterID: "ch_1"},
			{ID: "tl_3", Anchor: "盛夏", Event: "未来事件", ChapterID: "ch_3"},
		},
	}
	b := AssembleContextWithExtras(book, chapters, chapters[1], chars, worlds, nil, "", extras)
	if !strings.Contains(b.PromptText, "第一章摘要") ||
		!strings.Contains(b.PromptText, "重伤垂危") ||
		!strings.Contains(b.PromptText, "灵力规则") ||
		!strings.Contains(b.PromptText, "过去事件") {
		t.Fatalf("expected multi-chapter context fields present:\n%s", b.PromptText)
	}
	if strings.Contains(b.PromptText, "未来恢复巅峰") || strings.Contains(b.PromptText, "未来事件") {
		t.Fatalf("future chapter state or timeline leaked into multi-chapter context:\n%s", b.PromptText)
	}
}

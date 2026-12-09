package ai

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/gzp233/goWrite/internal/model"
)

var mentionRe = regexp.MustCompile(`@([\p{Han}A-Za-z0-9_]+)`)

// ContextBundle represents deterministic, non-RAG context assembled for AI calls.
type ContextBundle struct {
	Pills         []string
	PromptText    string
	MentionedTags []string
}

// ContextExtras carries optional non-core book artifacts (timeline, rules, style guides, taboos)
// and context window options for single-chapter vs multi-chapter checks.
type ContextExtras struct {
	Timeline        []model.TimelineEvent
	Rules           []model.Rule
	StyleGuides     []model.StyleGuide
	Taboos          []model.TabooRule
	PrecedingCount  int  // <=0 defaults to 3; multi-chapter check passes N (default 5)
	IncludeAllWorld bool // true in multi-chapter mode to include related characters, world entries, and timeline <= current chapter
}

// AssembleContext builds structured context for currentChapter:
//   - up to 3 preceding chapters' summaries (in book.yaml order)
//   - active chapter characters' state_log filtered strictly to <= currentChapter
//   - all unresolved foreshadowing rules (status != resolved && status != abandoned)
//   - explicit @mentions in userPrompt (characters, foreshadowing, chapters, world entries)
func AssembleContext(
	book *model.Book,
	chapters []*model.Chapter,
	current *model.Chapter,
	chars []*model.Character,
	worlds []*model.WorldEntry,
	foreshadows []model.Foreshadowing,
	userPrompt string,
) ContextBundle {
	return AssembleContextWithExtras(book, chapters, current, chars, worlds, foreshadows, userPrompt, ContextExtras{})
}

// AssembleContextWithExtras extends AssembleContext with timeline @mention resolution.
func AssembleContextWithExtras(
	book *model.Book,
	chapters []*model.Chapter,
	current *model.Chapter,
	chars []*model.Character,
	worlds []*model.WorldEntry,
	foreshadows []model.Foreshadowing,
	userPrompt string,
	extras ContextExtras,
) ContextBundle {
	var pills []string
	var sb strings.Builder

	chapByID := make(map[string]*model.Chapter, len(chapters))
	for _, c := range chapters {
		chapByID[c.ID] = c
	}
	orderMap := map[string]int{}
	var prevIDs []string
	prevCount := extras.PrecedingCount
	if prevCount <= 0 {
		prevCount = 3
	}
	if book != nil && current != nil {
		orderMap = book.ChapterOrderMap()
		prevIDs = book.PrecedingChapterIDs(current.ID, prevCount)
	}

	// 1. Preceding N chapter summaries
	if len(prevIDs) > 0 {
		pills = append(pills, fmt.Sprintf("前%d章摘要", len(prevIDs)))
		sb.WriteString("## 前文章节摘要\n")
		for _, pid := range prevIDs {
			if pc, ok := chapByID[pid]; ok {
				summary := strings.TrimSpace(pc.Summary)
				if summary == "" && strings.TrimSpace(pc.Body) != "" {
					summary = "（暂无摘要，正文节选）" + singleLinePreview(pc.Body, 160)
				}
				fmt.Fprintf(&sb, "- [%s] %s: %s\n", pc.ID, pc.Title, summary)
			}
		}
		sb.WriteByte('\n')
	}

	// 2. Explicit @mentions (regex tokens + exact entity names containing spaces/punctuation)
	mentions := ExtractMentions(userPrompt)
	mentionedSet := make(map[string]bool, len(mentions))
	for _, m := range mentions {
		mentionedSet[m] = true
	}
	var knownNames []string
	for _, c := range chars {
		knownNames = append(knownNames, c.ID, c.Name)
	}
	for _, w := range worlds {
		knownNames = append(knownNames, w.ID, w.Title)
	}
	for _, f := range foreshadows {
		knownNames = append(knownNames, f.ID, f.Title)
	}
	for _, ch := range chapters {
		knownNames = append(knownNames, ch.ID, ch.Title)
		if seq := orderMap[ch.ID]; seq > 0 {
			knownNames = append(knownNames, fmt.Sprintf("第%d章", seq))
		}
	}
	for _, tl := range extras.Timeline {
		knownNames = append(knownNames, tl.ID, tl.Anchor, tl.Event)
	}
	slices.SortFunc(knownNames, func(a, b string) int {
		return len([]rune(b)) - len([]rune(a))
	})
	for _, name := range knownNames {
		if name == "" || mentionedSet[name] {
			continue
		}
		if containsMention(userPrompt, name) {
			mentionedSet[name] = true
			mentions = append(mentions, name)
		}
	}

	// 3. Characters (linked to current chapter, explicitly @mentioned, or related in multi-chapter window), time-filtered <= current.ID
	sb.WriteString("## 角色状态（严格按当前章及之前过滤）\n")
	seenChar := make(map[string]bool)
	if current != nil {
		for _, chID := range current.Characters {
			seenChar[chID] = true
		}
	}
	curID := ""
	curOrd := 0
	hasCurOrd := false
	if current != nil {
		curID = current.ID
		curOrd, hasCurOrd = orderMap[curID]
	}
	if extras.IncludeAllWorld {
		for _, pid := range prevIDs {
			if pc, ok := chapByID[pid]; ok {
				for _, chID := range pc.Characters {
					seenChar[chID] = true
				}
			}
		}
		for _, tl := range extras.Timeline {
			if !timelineUpToCurrent(orderMap, curOrd, hasCurOrd, curID, tl) {
				continue
			}
			for _, chID := range tl.Characters {
				seenChar[chID] = true
			}
		}
	}
	for _, c := range chars {
		if !seenChar[c.ID] && !mentionedSet[c.ID] && !mentionedSet[c.Name] {
			continue
		}
		states := c.StatesUpTo(orderMap, curID)
		pills = append(pills, fmt.Sprintf("@%s state_log≤%s", c.Name, curID))
		fmt.Fprintf(&sb, "### %s (%s) · %s\n", c.Name, c.ID, c.Realm)
		if len(c.Weapons) > 0 {
			fmt.Fprintf(&sb, "- 随身器物: %s\n", strings.Join(c.Weapons, "、"))
		}
		if c.Bio != "" && (mentionedSet[c.Name] || extras.IncludeAllWorld) {
			fmt.Fprintf(&sb, "- 角色小传: %s\n", c.Bio)
		}
		if len(states) > 0 {
			sb.WriteString("- 截止本章状态节点:\n")
			for _, st := range states {
				fmt.Fprintf(&sb, "  - [%s] %s\n", st.ChapterID, st.Label)
			}
		} else if c.CurrentState != "" {
			fmt.Fprintf(&sb, "- 当前状态: %s\n", c.CurrentState)
		}
	}
	sb.WriteByte('\n')

	// 4. Unresolved foreshadowing hooks
	var activeFS []model.Foreshadowing
	for _, f := range foreshadows {
		if f.IsActive() || mentionedSet[f.ID] || mentionedSet[f.Title] {
			activeFS = append(activeFS, f)
		}
	}
	if len(activeFS) > 0 {
		pills = append(pills, fmt.Sprintf("未回收伏笔 %d 条", len(activeFS)))
		sb.WriteString("## 伏笔规则约束\n")
		for _, f := range activeFS {
			fmt.Fprintf(&sb, "- [%s|%s] %s: %s\n", f.ID, f.Status, f.Title, f.Rule)
		}
		sb.WriteByte('\n')
	}

	// 5. Explicit @mentioned world entries, chapters & timeline events (plus full multi-chapter world/timeline up to current chapter)
	injectedWorld := make(map[string]bool)
	for _, w := range worlds {
		if mentionedSet[w.ID] || mentionedSet[w.Title] {
			injectedWorld[w.ID] = true
			pills = append(pills, "@"+w.Title)
			fmt.Fprintf(&sb, "## 设定 [%s]\n%s\n\n", w.Title, w.Content)
		}
	}
	if extras.IncludeAllWorld && len(worlds) > 0 {
		var extraWorlds []*model.WorldEntry
		for _, w := range worlds {
			if !injectedWorld[w.ID] {
				extraWorlds = append(extraWorlds, w)
			}
		}
		if len(extraWorlds) > 0 {
			pills = append(pills, fmt.Sprintf("世界观设定 %d 条", len(extraWorlds)))
			sb.WriteString("## 世界观设定\n")
			for i, w := range extraWorlds {
				if i >= 20 {
					break
				}
				fmt.Fprintf(&sb, "- [%s] %s: %s\n", w.Category, w.Title, singleLinePreview(w.Content, 240))
			}
			sb.WriteByte('\n')
		}
	}
	for _, c := range chapters {
		seqLabel := ""
		if seq := orderMap[c.ID]; seq > 0 {
			seqLabel = fmt.Sprintf("第%d章", seq)
		}
		if c.ID != curID && (mentionedSet[c.ID] || mentionedSet[c.Title] || (seqLabel != "" && mentionedSet[seqLabel])) {
			pills = append(pills, "@"+c.Title)
			fmt.Fprintf(&sb, "## 引用章节 [%s] %s\n摘要: %s\n\n", c.ID, c.Title, c.Summary)
		}
	}
	injectedTL := make(map[string]bool)
	for _, tl := range extras.Timeline {
		if mentionedSet[tl.ID] || mentionedSet[tl.Anchor] || mentionedSet[tl.Event] {
			injectedTL[tl.ID] = true
			label := tl.Anchor
			if label == "" {
				label = tl.Event
			}
			pills = append(pills, "@时间线:"+label)
			fmt.Fprintf(&sb, "## 引用时间线 [%s]\n- 事件: %s\n- 关联章节: %s\n", tl.Anchor, tl.Event, tl.ChapterID)
			if ch, ok := chapByID[tl.ChapterID]; ok && ch.Summary != "" {
				fmt.Fprintf(&sb, "- 章节摘要: %s\n", ch.Summary)
			}
			sb.WriteByte('\n')
		}
	}
	if extras.IncludeAllWorld && len(extras.Timeline) > 0 {
		var multiTL []model.TimelineEvent
		for _, tl := range extras.Timeline {
			if injectedTL[tl.ID] {
				continue
			}
			if timelineUpToCurrent(orderMap, curOrd, hasCurOrd, curID, tl) {
				multiTL = append(multiTL, tl)
			}
		}
		if len(multiTL) > 0 {
			pills = append(pills, fmt.Sprintf("时间线 %d 条", len(multiTL)))
			sb.WriteString("## 截止本章时间线\n")
			for _, tl := range multiTL {
				fmt.Fprintf(&sb, "- [%s] %s（关联章节: %s）\n", tl.Anchor, tl.Event, tl.ChapterID)
			}
			sb.WriteByte('\n')
		}
	}

	return ContextBundle{
		Pills:         pills,
		PromptText:    sb.String(),
		MentionedTags: mentions,
	}
}

func timelineUpToCurrent(orderMap map[string]int, curOrd int, hasCurOrd bool, curID string, tl model.TimelineEvent) bool {
	if tl.ChapterID == "" || tl.ChapterID == curID {
		return true
	}
	if !hasCurOrd {
		return false
	}
	tlOrd, ok := orderMap[tl.ChapterID]
	if !ok {
		return true
	}
	return tlOrd <= curOrd
}

func containsMention(prompt, name string) bool {
	if prompt == "" || name == "" {
		return false
	}
	needle := "@" + name
	idx := 0
	for {
		pos := strings.Index(prompt[idx:], needle)
		if pos < 0 {
			return false
		}
		end := idx + pos + len(needle)
		if end == len(prompt) {
			return true
		}
		next := prompt[end]
		if next == ' ' || next == '\t' || next == '\n' || next == '\r' ||
			strings.ContainsRune(",.;:!?()[]{}，。；：！？（）【】、", rune(firstRune(prompt[end:]))) {
			return true
		}
		idx = end
	}
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func ExtractMentions(prompt string) []string {
	matches := mentionRe.FindAllStringSubmatch(prompt, -1)
	seen := make(map[string]bool)
	var out []string
	for _, m := range matches {
		if len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// BuildConflictCheckPrompt builds the prompt for manual selection or full-chapter logic review.
func BuildConflictCheckPrompt(bundle ContextBundle, ch *model.Chapter, selection string) ChatRequest {
	target := selection
	scope := "选中段落"
	if strings.TrimSpace(target) == "" {
		target = ch.Body
		scope = "全章正文"
	}
	sys := `你是严谨的中文长篇小说编辑。仅依据给定的角色 state_log、伏笔规则与前文摘要检查设定/时间线/物品矛盾。
请严格按以下 Markdown 格式回复：
### 问题清单
- 【依据来源】问题描述（若无冲突写“- 无明显设定冲突”）
### 优化改写
（直接给出修改后的完整可用正文；若无需修改，也请输出原样正文或微调润色版）`
	user := fmt.Sprintf(
		"%s\n## 当前章节\n- ID: %s\n- 标题: %s\n- 时间锚点: %s\n\n## 待检查%s\n%s",
		bundle.PromptText, ch.ID, ch.Title, ch.TimelineAnchor, scope, target,
	)
	return ChatRequest{
		SystemPrompt: sys,
		Messages:     []ChatMessage{{Role: "user", Content: user}},
		Temperature:  0.2,
	}
}

// BuildChapterSummaryPrompt builds the prompt for end-of-chapter summary & state change extraction.
func BuildChapterSummaryPrompt(bundle ContextBundle, ch *model.Chapter) ChatRequest {
	sys := `你是小说连载架构师。请为本章输出结构化的剧情摘要与角色状态变化，严格按以下 Markdown 格式：
### 剧情摘要
（用 60~120 字精炼概括本章核心冲突、行动与结果，支持适当重点加粗，不要包含状态日志列表）
### 角色状态变化
- 角色名：本章发生的关键境界、伤势、物品或立场变化（若无变化写“- 无”）`
	user := fmt.Sprintf("%s\n## 本章正文 (%s %s)\n%s", bundle.PromptText, ch.ID, ch.Title, ch.Body)
	return ChatRequest{
		SystemPrompt: sys,
		Messages:     []ChatMessage{{Role: "user", Content: user}},
		Temperature:  0.3,
	}
}

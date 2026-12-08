package ai

import (
	"fmt"
	"regexp"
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
	var pills []string
	var sb strings.Builder

	chapByID := make(map[string]*model.Chapter, len(chapters))
	for _, c := range chapters {
		chapByID[c.ID] = c
	}
	orderMap := book.ChapterOrderMap()

	// 1. Preceding 3 chapter summaries
	prevIDs := book.PrecedingChapterIDs(current.ID, 3)
	if len(prevIDs) > 0 {
		pills = append(pills, fmt.Sprintf("前%d章摘要", len(prevIDs)))
		sb.WriteString("## 前文章节摘要\n")
		for _, pid := range prevIDs {
			if pc, ok := chapByID[pid]; ok {
				fmt.Fprintf(&sb, "- [%s] %s: %s\n", pc.ID, pc.Title, pc.Summary)
			}
		}
		sb.WriteByte('\n')
	}

	// 2. Explicit @mentions
	mentions := ExtractMentions(userPrompt)
	mentionedSet := make(map[string]bool)
	for _, m := range mentions {
		mentionedSet[m] = true
	}

	// 3. Characters (linked to current chapter OR explicitly @mentioned), time-filtered <= current.ID
	sb.WriteString("## 角色状态（严格按当前章及之前过滤）\n")
	seenChar := make(map[string]bool)
	for _, chID := range current.Characters {
		seenChar[chID] = true
	}
	for _, c := range chars {
		if !seenChar[c.ID] && !mentionedSet[c.ID] && !mentionedSet[c.Name] {
			continue
		}
		states := c.StatesUpTo(orderMap, current.ID)
		pills = append(pills, fmt.Sprintf("@%s state_log≤%s", c.Name, current.ID))
		fmt.Fprintf(&sb, "### %s (%s) · %s\n", c.Name, c.ID, c.Realm)
		if len(c.Weapons) > 0 {
			fmt.Fprintf(&sb, "- 随身器物: %s\n", strings.Join(c.Weapons, "、"))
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

	// 5. Explicit @mentioned chapters & world entries
	for _, w := range worlds {
		if mentionedSet[w.ID] || mentionedSet[w.Title] {
			pills = append(pills, "@"+w.Title)
			fmt.Fprintf(&sb, "## 设定 [%s]\n%s\n\n", w.Title, w.Content)
		}
	}
	for _, c := range chapters {
		if c.ID != current.ID && (mentionedSet[c.ID] || mentionedSet[c.Title]) {
			pills = append(pills, "@"+c.ID)
			fmt.Fprintf(&sb, "## 引用章节 [%s] %s\n摘要: %s\n\n", c.ID, c.Title, c.Summary)
		}
	}

	return ContextBundle{
		Pills:         pills,
		PromptText:    sb.String(),
		MentionedTags: mentions,
	}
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
	sys := "你是严谨的中文长篇小说编辑。仅依据给定的角色 state_log、伏笔规则与前文摘要检查设定/时间线/物品矛盾。若存在冲突，请明确指出依据章节并给出可直接替换的改写文本。"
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
	sys := "你是小说连载架构师。请为本章提炼 60 字以内剧情摘要，并列出本章中发生关键状态变化的角色条目（用于追加 state_log）。"
	user := fmt.Sprintf("%s\n## 本章正文 (%s %s)\n%s", bundle.PromptText, ch.ID, ch.Title, ch.Body)
	return ChatRequest{
		SystemPrompt: sys,
		Messages:     []ChatMessage{{Role: "user", Content: user}},
		Temperature:  0.3,
	}
}

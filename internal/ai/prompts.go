package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/gzp233/goWrite/internal/model"
)

// ReviewIssue is a structured diagnostic item parsed from an AI review response.
type ReviewIssue struct {
	Evidence string
	Message  string
}

// SuggestedStateChange represents a character state update extracted from chapter summary generation.
type SuggestedStateChange struct {
	CharacterName string
	Label         string
}

// ChapterSummaryResult separates the prose summary from suggested character state_log updates.
type ChapterSummaryResult struct {
	Summary      string
	StateChanges []SuggestedStateChange
}

// BuildTabooCheckPrompt builds the prompt for taboo / poison-point inspection.
func BuildTabooCheckPrompt(bundle ContextBundle, ch *model.Chapter, selection string, taboos []model.TabooRule) ChatRequest {
	target := selection
	scope := "选中段落"
	if strings.TrimSpace(target) == "" {
		target = ch.Body
		scope = "全章正文"
	}
	var rulesBuf strings.Builder
	activeCount := 0
	for _, r := range taboos {
		if !r.Enabled {
			continue
		}
		activeCount++
		sev := "提醒"
		if r.Severity == "high" {
			sev = "高危"
		}
		fmt.Fprintf(&rulesBuf, "- [%s|%s] %s: %s\n", sev, r.Category, r.Title, r.Description)
	}
	if activeCount == 0 {
		rulesBuf.WriteString("- 当前未配置启用中的自定义雷点，请依据常见网文雷点（主角降智圣母、无故吃瘪、战力崩坏、大段设定说教灌水）进行排查。\n")
	}

	sys := `你是资深网文主编，负责对小说正文做「雷点体检」。请对照作者配置的规避雷点清单检查正文是否存在触雷风险。
请严格按以下 Markdown 格式输出：
### 问题清单
- 【命中雷点或类别】具体触雷段落原因与修改方向（若未触雷写“- 未发现明显雷点”）
### 优化改写
（直接输出规避雷点后的完整可用正文；若无需改动，输出原样正文）`
	user := fmt.Sprintf(
		"## 需规避的雷点清单\n%s\n%s\n## 当前章节\n- ID: %s\n- 标题: %s\n\n## 待体检%s\n%s",
		rulesBuf.String(), bundle.PromptText, ch.ID, ch.Title, scope, target,
	)
	return ChatRequest{
		SystemPrompt: sys,
		Messages:     []ChatMessage{{Role: "user", Content: user}},
		Temperature:  0.25,
	}
}

// BuildStyleCheckPrompt builds the prompt for writing-style inspection.
func BuildStyleCheckPrompt(bundle ContextBundle, ch *model.Chapter, selection string, guides []model.StyleGuide) ChatRequest {
	target := selection
	scope := "选中段落"
	if strings.TrimSpace(target) == "" {
		target = ch.Body
		scope = "全章正文"
	}
	var guideBuf strings.Builder
	activeCount := 0
	for _, g := range guides {
		if !g.Enabled {
			continue
		}
		activeCount++
		fmt.Fprintf(&guideBuf, "### %s (%s)\n%s\n\n", g.Title, g.Category, g.Content)
	}
	if activeCount == 0 {
		guideBuf.WriteString("当前未启用自定义文风参考，请依据节奏紧凑、动作画面感、对话贴合人物、章末钩子清晰的标准体检。\n")
	}

	sys := `你是资深中文网文文风编辑，负责「文风体检」。请对照作者的文风参考规范检查文本的节奏、画面感、对话与叙事张力。
请严格按以下 Markdown 格式输出：
### 问题清单
- 【对照规范】具体偏离表现与提升建议（若已符合规范写“- 整体贴合目标文风”）
### 优化改写
（保持原剧情事实不变，按目标文风润色后的完整可用正文）`
	user := fmt.Sprintf(
		"## 目标文风参考规范\n%s\n%s\n## 当前章节\n- ID: %s\n- 标题: %s\n\n## 待体检%s\n%s",
		guideBuf.String(), bundle.PromptText, ch.ID, ch.Title, scope, target,
	)
	return ChatRequest{
		SystemPrompt: sys,
		Messages:     []ChatMessage{{Role: "user", Content: user}},
		Temperature:  0.35,
	}
}

// ParseReviewResponse splits a structured review reply into diagnostic issues and proposed prose.
// If the model did not emit section headings, the whole trimmed response is treated as proposed text.
func ParseReviewResponse(raw string) ([]ReviewIssue, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, ""
	}
	issuesSec, hasIssues := extractSection(trimmed, "### 问题清单", "### 优化改写")
	proposedSec, hasProposed := extractSection(trimmed, "### 优化改写", "")

	if !hasIssues && !hasProposed {
		return nil, trimmed
	}

	var issues []ReviewIssue
	if hasIssues {
		for _, line := range strings.Split(issuesSec, "\n") {
			l := strings.TrimSpace(line)
			l = strings.TrimLeft(l, "-*• ")
			l = strings.TrimSpace(l)
			if l == "" || l == "无" || strings.HasPrefix(l, "无明显") || strings.HasPrefix(l, "未发现明显") || strings.HasPrefix(l, "整体贴合") {
				continue
			}
			ev := "体检提示"
			msg := l
			if strings.HasPrefix(l, "【") {
				if end := strings.Index(l, "】"); end > len("【") {
					ev = strings.TrimSpace(l[len("【"):end])
					msg = strings.TrimSpace(l[end+len("】"):])
				}
			} else if colon := strings.IndexAny(l, "：:"); colon > 0 && colon < 48 {
				ev = strings.TrimSpace(l[:colon])
				msg = strings.TrimSpace(l[colon+1:])
			}
			if msg == "" {
				msg = l
			}
			issues = append(issues, ReviewIssue{Evidence: ev, Message: msg})
		}
	}

	proposed := strings.TrimSpace(proposedSec)
	proposed = stripWrappingCodeFence(proposed)
	return issues, proposed
}

// ParseChapterSummaryResult separates summary text and suggested character state changes.
func ParseChapterSummaryResult(raw string) ChapterSummaryResult {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ChapterSummaryResult{}
	}
	sumSec, hasSum := extractSection(trimmed, "### 剧情摘要", "### 角色状态变化")
	stateSec, hasStates := extractSection(trimmed, "### 角色状态变化", "")
	if !hasSum && !hasStates {
		return ChapterSummaryResult{Summary: trimmed}
	}
	var changes []SuggestedStateChange
	if hasStates {
		for _, line := range strings.Split(stateSec, "\n") {
			l := strings.TrimSpace(line)
			l = strings.TrimLeft(l, "-*• ")
			l = strings.TrimSpace(l)
			if l == "" || l == "无" || l == "暂无" || l == "无变化" {
				continue
			}
			name, label := splitNameAndValue(l)
			if label != "" {
				changes = append(changes, SuggestedStateChange{CharacterName: name, Label: label})
			}
		}
	}
	summary := strings.TrimSpace(sumSec)
	if summary == "" && !hasSum {
		summary = trimmed
	}
	return ChapterSummaryResult{
		Summary:      summary,
		StateChanges: changes,
	}
}

// BuildCharacterGenPrompt builds the prompt to create or expand a character card as JSON.
func BuildCharacterGenPrompt(book *model.Book, existingChars []*model.Character, worlds []*model.WorldEntry, current *model.Character, instruction string) ChatRequest {
	var ctxBuf strings.Builder
	if book != nil {
		fmt.Fprintf(&ctxBuf, "小说：《%s》\n简介：%s\n\n", book.Title, book.Description)
	}
	if len(worlds) > 0 {
		ctxBuf.WriteString("已有世界观摘要：\n")
		for i, w := range worlds {
			if i >= 8 {
				break
			}
			fmt.Fprintf(&ctxBuf, "- %s（%s）：%s\n", w.Title, w.Category, singleLinePreview(w.Content, 80))
		}
		ctxBuf.WriteByte('\n')
	}
	if len(existingChars) > 0 {
		ctxBuf.WriteString("已有角色（避免重名）：")
		names := make([]string, 0, len(existingChars))
		for _, c := range existingChars {
			names = append(names, c.Name)
		}
		ctxBuf.WriteString(strings.Join(names, "、"))
		ctxBuf.WriteString("\n\n")
	}
	if current != nil {
		fmt.Fprintf(&ctxBuf, "当前待扩写角色：\n姓名：%s\n境界/定位：%s\n标签：%s\n随身器物：%s\n当前状态：%s\n小传：%s\n\n",
			current.Name, current.Realm, strings.Join(current.Tags, "、"), strings.Join(current.Weapons, "、"), current.CurrentState, current.Bio)
	}

	sys := `你是长篇小说人设策划。请根据作品背景与作者要求生成或完善角色档案。
请仅返回一个合法 JSON 对象（可用 ` + "```json" + ` 包裹），字段如下：
{
  "name": "角色姓名",
  "realm": "境界或身份定位",
  "tags": ["标签1", "标签2"],
  "weapons": ["随身器物1"],
  "current_state": "初始或当前状态",
  "bio": "支持 Markdown 分段的人物小传、性格、动机与核心秘密"
}`
	user := ctxBuf.String() + "作者要求：\n" + strings.TrimSpace(instruction)
	return ChatRequest{
		SystemPrompt: sys,
		Messages:     []ChatMessage{{Role: "user", Content: user}},
		Temperature:  0.65,
	}
}

// ParseGeneratedCharacter parses a Character JSON payload from AI output.
func ParseGeneratedCharacter(raw string) (*model.Character, error) {
	jsonStr := extractJSONObject(raw)
	if jsonStr == "" {
		return nil, errors.New("未识别到结构化角色 JSON 输出")
	}
	var dto struct {
		Name         string   `json:"name"`
		Realm        string   `json:"realm"`
		Tags         []string `json:"tags"`
		Weapons      []string `json:"weapons"`
		CurrentState string   `json:"current_state"`
		Bio          string   `json:"bio"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &dto); err != nil {
		return nil, fmt.Errorf("解析角色数据失败: %w", err)
	}
	if strings.TrimSpace(dto.Name) == "" {
		return nil, errors.New("生成的角色缺少姓名")
	}
	return &model.Character{
		Name:         strings.TrimSpace(dto.Name),
		Realm:        strings.TrimSpace(dto.Realm),
		Tags:         cleanSlice(dto.Tags),
		Weapons:      cleanSlice(dto.Weapons),
		CurrentState: strings.TrimSpace(dto.CurrentState),
		Bio:          strings.TrimSpace(dto.Bio),
	}, nil
}

// BuildWorldGenPrompt builds the prompt to create or expand a worldbuilding entry as JSON.
func BuildWorldGenPrompt(book *model.Book, existingWorlds []*model.WorldEntry, current *model.WorldEntry, instruction string) ChatRequest {
	var ctxBuf strings.Builder
	if book != nil {
		fmt.Fprintf(&ctxBuf, "小说：《%s》\n简介：%s\n\n", book.Title, book.Description)
	}
	if len(existingWorlds) > 0 {
		ctxBuf.WriteString("已有世界观词条（保持体系自洽）：\n")
		for i, w := range existingWorlds {
			if i >= 12 {
				break
			}
			fmt.Fprintf(&ctxBuf, "- %s（%s）：%s\n", w.Title, w.Category, singleLinePreview(w.Content, 100))
		}
		ctxBuf.WriteByte('\n')
	}
	if current != nil {
		fmt.Fprintf(&ctxBuf, "当前待扩写词条：\n标题：%s\n分类：%s\n内容：%s\n\n", current.Title, current.Category, current.Content)
	}

	sys := `你是长篇小说世界观架构师。请生成或扩写与作品体系兼容的世界观/设定词条。
请仅返回一个合法 JSON 对象（可用 ` + "```json" + ` 包裹），字段如下：
{
  "title": "词条标题",
  "category": "分类（如：修炼体系/势力地理/法则禁器/历史背景）",
  "content": "支持 Markdown 分条的设定细则、边界约束与代价限制"
}`
	user := ctxBuf.String() + "作者要求：\n" + strings.TrimSpace(instruction)
	return ChatRequest{
		SystemPrompt: sys,
		Messages:     []ChatMessage{{Role: "user", Content: user}},
		Temperature:  0.6,
	}
}

// ParseGeneratedWorldEntry parses a WorldEntry JSON payload from AI output.
func ParseGeneratedWorldEntry(raw string) (*model.WorldEntry, error) {
	jsonStr := extractJSONObject(raw)
	if jsonStr == "" {
		return nil, errors.New("未识别到结构化世界观 JSON 输出")
	}
	var dto struct {
		Title    string `json:"title"`
		Category string `json:"category"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &dto); err != nil {
		return nil, fmt.Errorf("解析世界观数据失败: %w", err)
	}
	if strings.TrimSpace(dto.Title) == "" {
		return nil, errors.New("生成的设定缺少标题")
	}
	if strings.TrimSpace(dto.Category) == "" {
		dto.Category = "补充设定"
	}
	return &model.WorldEntry{
		Title:    strings.TrimSpace(dto.Title),
		Category: strings.TrimSpace(dto.Category),
		Content:  strings.TrimSpace(dto.Content),
	}, nil
}

// BuildExtractStylePrompt extracts actionable style rules from raw notes/articles/video summaries.
func BuildExtractStylePrompt(book *model.Book, sourceText, sourceNote string) ChatRequest {
	bookLine := ""
	if book != nil {
		bookLine = fmt.Sprintf("目标小说：《%s》（%s）\n", book.Title, book.Description)
	}
	sys := `你是网文创作方法论提炼专家。用户会给你一段外部素材（例如编辑讲座总结、大神经验、读者评论或样章分析）。
请从中提炼出 1~6 条可直接指导写作和文风体检的可执行「文风参考规范」。
请仅返回一个合法 JSON 数组（可用 ` + "```json" + ` 包裹），每项字段如下：
[
  {
    "title": "简明规范标题（15字以内）",
    "category": "分类（如：开篇节奏/对话描写/人物塑造/爽点推进）",
    "content": "可执行的规范细则、正反示例或检查标准"
  }
]`
	user := fmt.Sprintf("%s素材来源备注：%s\n\n原始素材文本：\n%s", bookLine, strings.TrimSpace(sourceNote), strings.TrimSpace(sourceText))
	return ChatRequest{
		SystemPrompt: sys,
		Messages:     []ChatMessage{{Role: "user", Content: user}},
		Temperature:  0.3,
	}
}

// ParseExtractedStyleGuides parses a JSON array of StyleGuide items from AI output.
func ParseExtractedStyleGuides(raw string) ([]model.StyleGuide, error) {
	jsonStr := extractJSONArray(raw)
	if jsonStr == "" {
		return nil, errors.New("未识别到文风规范 JSON 数组")
	}
	var items []struct {
		Title    string `json:"title"`
		Category string `json:"category"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &items); err != nil {
		return nil, fmt.Errorf("解析提炼文风规范失败: %w", err)
	}
	out := make([]model.StyleGuide, 0, len(items))
	for _, it := range items {
		t := strings.TrimSpace(it.Title)
		c := strings.TrimSpace(it.Content)
		if t == "" || c == "" {
			continue
		}
		cat := strings.TrimSpace(it.Category)
		if cat == "" {
			cat = "提炼规范"
		}
		out = append(out, model.StyleGuide{
			Title:    t,
			Category: cat,
			Enabled:  true,
			Content:  c,
		})
	}
	if len(out) == 0 {
		return nil, errors.New("未提炼出有效的文风规范条目")
	}
	return out, nil
}

// BuildExtractTabooPrompt extracts taboo rules to avoid from raw notes/summaries.
func BuildExtractTabooPrompt(book *model.Book, sourceText, sourceNote string) ChatRequest {
	bookLine := ""
	if book != nil {
		bookLine = fmt.Sprintf("目标小说：《%s》（%s）\n", book.Title, book.Description)
	}
	sys := `你是资深网文避坑审稿专家。用户会给你一段外部素材（例如编辑视频总结、读者吐槽、避坑指南等）。
请从中提炼出 1~8 条明确需要规避的「创作雷点/毒点规则」。
请仅返回一个合法 JSON 数组（可用 ` + "```json" + ` 包裹），每项字段如下：
[
  {
    "title": "雷点标题（15字以内）",
    "category": "分类（如：人设毒点/节奏毒点/逻辑毒点/情绪毒点）",
    "severity": "high 或 warn",
    "description": "具体什么写法会触发该雷点，以及应如何规避"
  }
]`
	user := fmt.Sprintf("%s素材来源备注：%s\n\n原始素材文本：\n%s", bookLine, strings.TrimSpace(sourceNote), strings.TrimSpace(sourceText))
	return ChatRequest{
		SystemPrompt: sys,
		Messages:     []ChatMessage{{Role: "user", Content: user}},
		Temperature:  0.3,
	}
}

// ParseExtractedTabooRules parses a JSON array of TabooRule items from AI output.
func ParseExtractedTabooRules(raw string) ([]model.TabooRule, error) {
	jsonStr := extractJSONArray(raw)
	if jsonStr == "" {
		return nil, errors.New("未识别到雷点规则 JSON 数组")
	}
	var items []struct {
		Title       string `json:"title"`
		Category    string `json:"category"`
		Severity    string `json:"severity"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &items); err != nil {
		return nil, fmt.Errorf("解析提炼雷点规则失败: %w", err)
	}
	out := make([]model.TabooRule, 0, len(items))
	for _, it := range items {
		t := strings.TrimSpace(it.Title)
		d := strings.TrimSpace(it.Description)
		if t == "" || d == "" {
			continue
		}
		cat := strings.TrimSpace(it.Category)
		if cat == "" {
			cat = "避坑规范"
		}
		sev := strings.ToLower(strings.TrimSpace(it.Severity))
		if sev != "high" {
			sev = "warn"
		}
		out = append(out, model.TabooRule{
			Title:       t,
			Category:    cat,
			Severity:    sev,
			Enabled:     true,
			Description: d,
		})
	}
	if len(out) == 0 {
		return nil, errors.New("未提炼出有效的雷点规避条目")
	}
	return out, nil
}

func extractSection(text, startHeading, endHeading string) (string, bool) {
	idx := strings.Index(text, startHeading)
	if idx < 0 {
		return "", false
	}
	rest := strings.TrimSpace(text[idx+len(startHeading):])
	if endHeading != "" {
		if end := strings.Index(rest, endHeading); end >= 0 {
			return strings.TrimSpace(rest[:end]), true
		}
	}
	return rest, true
}

func splitNameAndValue(line string) (string, string) {
	for _, sep := range []string{"：", ":"} {
		if pos := strings.Index(line, sep); pos > 0 {
			return strings.TrimSpace(line[:pos]), strings.TrimSpace(line[pos+len(sep):])
		}
	}
	return "", ""
}

func stripWrappingCodeFence(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	nl := strings.IndexByte(s, '\n')
	if nl < 0 {
		return s
	}
	body := s[nl+1:]
	if end := strings.LastIndex(body, "```"); end >= 0 {
		body = body[:end]
	}
	return strings.TrimSpace(body)
}

func extractJSONObject(raw string) string {
	return extractJSONDelimited(raw, '{', '}')
}

func extractJSONArray(raw string) string {
	return extractJSONDelimited(raw, '[', ']')
}

func extractJSONDelimited(raw string, open, close byte) string {
	s := stripWrappingCodeFence(strings.TrimSpace(raw))
	start := strings.IndexByte(s, open)
	end := strings.LastIndexByte(s, close)
	if start < 0 || end <= start {
		return ""
	}
	return s[start : end+1]
}

func cleanSlice(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if t := strings.TrimSpace(v); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func singleLinePreview(s string, maxRunes int) string {
	clean := strings.Join(strings.Fields(s), " ")
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return string(runes[:maxRunes]) + "…"
}

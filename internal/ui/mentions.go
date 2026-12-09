package ui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"
)

// MentionCandidate is an autocomplete entry triggered by `@` in the AI prompt box.
type MentionCandidate struct {
	Kind      string // "character" | "world" | "timeline" | "chapter"
	KindLabel string
	Name      string
	Subtitle  string
	EntityID  string
}

func (a *App) allMentionCandidates() []MentionCandidate {
	var out []MentionCandidate
	seen := make(map[string]bool)
	add := func(c MentionCandidate) {
		if c.Name == "" || seen[c.Kind+":"+c.Name] {
			return
		}
		seen[c.Kind+":"+c.Name] = true
		out = append(out, c)
	}

	for _, ch := range a.Characters.Peek() {
		sub := ch.Realm
		if sub == "" {
			sub = ch.CurrentState
		}
		add(MentionCandidate{
			Kind:      "character",
			KindLabel: "角色",
			Name:      ch.Name,
			Subtitle:  sub,
			EntityID:  ch.ID,
		})
	}
	for _, w := range a.WorldEntries.Peek() {
		add(MentionCandidate{
			Kind:      "world",
			KindLabel: "设定",
			Name:      w.Title,
			Subtitle:  w.Category,
			EntityID:  w.ID,
		})
	}
	for _, tl := range a.Timeline.Peek() {
		name := tl.Anchor
		sub := tl.Event
		if name == "" {
			name = tl.Event
			sub = a.chapterDisplayNum(tl.ChapterID)
		}
		add(MentionCandidate{
			Kind:      "timeline",
			KindLabel: "时间线",
			Name:      name,
			Subtitle:  sub,
			EntityID:  tl.ID,
		})
	}
	book := a.currentBook()
	order := map[string]int{}
	if book != nil {
		order = book.ChapterOrderMap()
	}
	for _, ch := range a.Chapters.Peek() {
		sub := ""
		if seq := order[ch.ID]; seq > 0 {
			sub = fmt.Sprintf("第%d章", seq)
		}
		add(MentionCandidate{
			Kind:      "chapter",
			KindLabel: "章节",
			Name:      ch.Title,
			Subtitle:  sub,
			EntityID:  ch.ID,
		})
	}
	return out
}

// detectActiveMention finds an active `@query` immediately preceding caretRune.
func detectActiveMention(text string, caretRune int) (atRune int, query string, ok bool) {
	runes := []rune(text)
	if caretRune < 0 || caretRune > len(runes) {
		caretRune = len(runes)
	}
	for i := caretRune - 1; i >= 0; i-- {
		r := runes[i]
		if r == '@' {
			// Require start of text or whitespace/punctuation before '@' so emails don't trigger.
			if i > 0 && !unicode.IsSpace(runes[i-1]) && !strings.ContainsRune(",.;:!?()[]{}，。；：！？（）【】、", runes[i-1]) {
				return 0, "", false
			}
			return i, string(runes[i+1 : caretRune]), true
		}
		if unicode.IsSpace(r) {
			return 0, "", false
		}
	}
	return 0, "", false
}

func filterMentionCandidates(all []MentionCandidate, query string, limit int) []MentionCandidate {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []MentionCandidate
	for _, c := range all {
		if q == "" ||
			strings.Contains(strings.ToLower(c.Name), q) ||
			strings.Contains(strings.ToLower(c.KindLabel), q) ||
			strings.Contains(strings.ToLower(c.Subtitle), q) {
			out = append(out, c)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out
}

// computeMentionRanges highlights confirmed `@EntityName` occurrences in blue using rune offsets.
func computeMentionRanges(text string, candidates []MentionCandidate, fg, bg s.Color) []m.TextRange {
	if text == "" || len(candidates) == 0 {
		return nil
	}
	names := make([]string, 0, len(candidates))
	seen := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		if c.Name != "" && !seen[c.Name] {
			seen[c.Name] = true
			names = append(names, c.Name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		return len([]rune(b)) - len([]rune(a))
	})

	runes := []rune(text)
	occupied := make([]bool, len(runes))
	var ranges []m.TextRange

	for _, name := range names {
		token := []rune("@" + name)
		tLen := len(token)
		if tLen == 0 || tLen > len(runes) {
			continue
		}
		for i := 0; i <= len(runes)-tLen; i++ {
			if !runesEqual(runes[i:i+tLen], token) {
				continue
			}
			if i > 0 && !unicode.IsSpace(runes[i-1]) && !strings.ContainsRune(",.;:!?()[]{}，。；：！？（）【】、", runes[i-1]) {
				continue
			}
			end := i + tLen
			if end < len(runes) && !unicode.IsSpace(runes[end]) && !strings.ContainsRune(",.;:!?()[]{}，。；：！？（）【】、", runes[end]) {
				continue
			}
			overlap := false
			for k := i; k < end; k++ {
				if occupied[k] {
					overlap = true
					break
				}
			}
			if overlap {
				continue
			}
			for k := i; k < end; k++ {
				occupied[k] = true
			}
			ranges = append(ranges, m.TextRange{
				Start:       i,
				End:         end,
				Color:       fg,
				Weight:      s.Semibold,
				Background:  bg,
				Radius:      4,
				PaddingX:    2,
			})
		}
	}
	slices.SortFunc(ranges, func(a, b m.TextRange) int {
		return a.Start - b.Start
	})
	return ranges
}

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (a *App) aiPromptMentionRanges() []m.TextRange {
	// Read reactive entity signals so highlights refresh when characters/world/timeline/chapters change.
	_ = a.Characters.Get()
	_ = a.WorldEntries.Get()
	_ = a.Timeline.Get()
	_ = a.Chapters.Get()
	prompt := a.AIQuickPrompt.Get()
	return computeMentionRanges(prompt, a.allMentionCandidates(), a.colors.MentionFg, a.colors.MentionBg)
}

func (a *App) updateMentionPopup(ta *m.TextAreaElement) {
	if ta == nil {
		return
	}
	text := a.AIQuickPrompt.Peek()
	start, end := ta.TextSelection()
	if start != end {
		a.MentionOpen.Set(false)
		return
	}
	atRune, query, ok := detectActiveMention(text, end)
	if !ok {
		a.MentionOpen.Set(false)
		return
	}
	items := filterMentionCandidates(a.allMentionCandidates(), query, 8)
	if len(items) == 0 {
		a.MentionOpen.Set(false)
		return
	}
	a.MentionAtRune.Set(atRune)
	a.MentionCursorRune.Set(end)
	a.MentionQuery.Set(query)
	a.MentionItems.Set(items)
	if sel := a.MentionSelected.Peek(); sel >= len(items) || sel < 0 {
		a.MentionSelected.Set(0)
	}
	a.MentionOpen.Set(true)
}

func (a *App) acceptMentionCandidate(ta *m.TextAreaElement, cand MentionCandidate) {
	if cand.Name == "" {
		a.MentionOpen.Set(false)
		return
	}
	insertion := "@" + cand.Name + " "
	at := a.MentionAtRune.Peek()
	cur := a.MentionCursorRune.Peek()
	if ta != nil {
		if _, end := ta.TextSelection(); end >= at {
			cur = end
		}
		textRunes := []rune(a.AIQuickPrompt.Peek())
		if at >= 0 && cur >= at && cur <= len(textRunes) {
			ta.ReplaceText(at, cur, insertion)
			ta.Focus()
			a.MentionOpen.Set(false)
			return
		}
	}
	a.AIQuickPrompt.Update(func(v string) string {
		if strings.TrimSpace(v) == "" {
			return insertion
		}
		return strings.TrimRight(v, " ") + " " + insertion
	})
	a.MentionOpen.Set(false)
}

func (a *App) handleMentionKey(ta *m.TextAreaElement, k m.TextKey) bool {
	if !a.MentionOpen.Peek() {
		return false
	}
	items := a.MentionItems.Peek()
	if len(items) == 0 {
		a.MentionOpen.Set(false)
		return false
	}
	switch k.Key {
	case m.KeyDown:
		a.MentionSelected.Update(func(idx int) int {
			return (idx + 1) % len(items)
		})
		return true
	case m.KeyUp:
		a.MentionSelected.Update(func(idx int) int {
			return (idx - 1 + len(items)) % len(items)
		})
		return true
	case m.KeyEnter, m.KeyTab:
		idx := a.MentionSelected.Peek()
		if idx < 0 || idx >= len(items) {
			idx = 0
		}
		a.acceptMentionCandidate(ta, items[idx])
		return true
	case m.KeyEscape:
		a.MentionOpen.Set(false)
		return true
	default:
		return false
	}
}

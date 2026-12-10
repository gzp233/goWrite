package model

import (
	"slices"
	"strings"
	"unicode"
)

type ChapterStatus string

const (
	ChapterDrafting  ChapterStatus = "drafting"
	ChapterCompleted ChapterStatus = "completed"
)

type ForeshadowingStatus string

const (
	ForeshadowPlanted     ForeshadowingStatus = "planted"
	ForeshadowProgressing ForeshadowingStatus = "progressing"
	ForeshadowResolved    ForeshadowingStatus = "resolved"
	ForeshadowAbandoned   ForeshadowingStatus = "abandoned"
)

// Book represents a novel project stored in its own folder, with book.yaml as
// the single source of truth for volume and chapter ordering.
type Book struct {
	ID          string   `yaml:"id"`
	DirName     string   `yaml:"-"`
	Title       string   `yaml:"title"`
	Description string   `yaml:"description"`
	DailyGoal   int      `yaml:"daily_goal"`
	Volumes     []Volume `yaml:"volumes"`
}

type Volume struct {
	ID         string   `yaml:"id"`
	Name       string   `yaml:"name"`
	ChapterIDs []string `yaml:"chapters"`
}

// Chapter represents a chapter Markdown file with YAML frontmatter.
// FileName and ID remain stable across volume/chapter reordering.
type Chapter struct {
	ID             string        `yaml:"id"`
	FileName       string        `yaml:"-"`
	DiskRevision   string        `yaml:"-"`
	Title          string        `yaml:"title"`
	Status         ChapterStatus `yaml:"status"`
	WordCount      int           `yaml:"word_count"`
	Summary        string        `yaml:"summary"`
	Characters     []string      `yaml:"characters"`
	TimelineAnchor string        `yaml:"timeline_anchor"`
	UpdatedAt      string        `yaml:"updated_at"`
	Body           string        `yaml:"-"`
}

// StateLogEntry records a character state change anchored to a specific chapter.
type StateLogEntry struct {
	ChapterID  string `yaml:"chapter_id"`
	ChapterSeq int    `yaml:"chapter_seq,omitempty"`
	Label      string `yaml:"label"`
	UpdatedAt  string `yaml:"updated_at,omitempty"`
}

// Character represents a character card in wiki/characters/<id>.md.
type Character struct {
	ID           string          `yaml:"id"`
	FileName     string          `yaml:"-"`
	Name         string          `yaml:"name"`
	Tags         []string        `yaml:"tags"`
	Realm        string          `yaml:"realm"`
	Weapons      []string        `yaml:"weapons"`
	CurrentState string          `yaml:"current_state"`
	StateLog     []StateLogEntry `yaml:"state_log"`
	Bio          string          `yaml:"-"`
}

// WorldEntry represents a worldbuilding setting file in wiki/world/<id>.md.
type WorldEntry struct {
	ID       string `yaml:"id"`
	FileName string `yaml:"-"`
	Category string `yaml:"category"`
	Title    string `yaml:"title"`
	Content  string `yaml:"-"`
}

// Foreshadowing represents a tracked plot hook in wiki/foreshadowing.yaml.
type Foreshadowing struct {
	ID              string              `yaml:"id"`
	Title           string              `yaml:"title"`
	Status          ForeshadowingStatus `yaml:"status"`
	PlantedChapter  string              `yaml:"planted_chapter"`
	RelatedChapters []string            `yaml:"related_chapters"`
	Rule            string              `yaml:"rule"`
}

// TimelineEvent represents an event in timeline.yaml.
type TimelineEvent struct {
	ID         string   `yaml:"id"`
	Anchor     string   `yaml:"anchor"`
	Event      string   `yaml:"event"`
	ChapterID  string   `yaml:"chapter_id"`
	Characters []string `yaml:"characters,omitempty"`
}

// RuleScope indicates whether a rule applies within a single chapter or across chapters.
type RuleScope string

const (
	RuleScopeChapter      RuleScope = "chapter"
	RuleScopeCrossChapter RuleScope = "cross_chapter"
)

// Rule represents a unified writing/taboo rule stored in wiki/rules.yaml.
type Rule struct {
	ID          string    `yaml:"id" json:"id"`
	Title       string    `yaml:"title" json:"title"`
	Scope       RuleScope `yaml:"scope" json:"scope"`
	Category    string    `yaml:"category,omitempty" json:"category,omitempty"`
	Severity    string    `yaml:"severity,omitempty" json:"severity,omitempty"` // "high" | "warn"
	Enabled     bool      `yaml:"enabled" json:"enabled"`
	SourceNote  string    `yaml:"source_note,omitempty" json:"source_note,omitempty"`
	Description string    `yaml:"description" json:"description"`
}

// EffectiveScope returns RuleScopeCrossChapter when explicitly configured, defaulting to RuleScopeChapter.
func (r Rule) EffectiveScope() RuleScope {
	if r.Scope == RuleScopeCrossChapter {
		return RuleScopeCrossChapter
	}
	return RuleScopeChapter
}

// StyleGuide represents a legacy writing style reference rule stored in wiki/style_guide.yaml.
type StyleGuide struct {
	ID         string `yaml:"id" json:"id"`
	Title      string `yaml:"title" json:"title"`
	Category   string `yaml:"category,omitempty" json:"category,omitempty"`
	Enabled    bool   `yaml:"enabled" json:"enabled"`
	SourceNote string `yaml:"source_note,omitempty" json:"source_note,omitempty"`
	Content    string `yaml:"content" json:"content"`
}

// TabooRule represents a legacy plot/style taboo to avoid, stored in wiki/taboos.yaml.
type TabooRule struct {
	ID          string `yaml:"id" json:"id"`
	Title       string `yaml:"title" json:"title"`
	Category    string `yaml:"category,omitempty" json:"category,omitempty"`
	Severity    string `yaml:"severity,omitempty" json:"severity,omitempty"` // "high" | "warn"
	Enabled     bool   `yaml:"enabled" json:"enabled"`
	Description string `yaml:"description" json:"description"`
	SourceNote  string `yaml:"source_note,omitempty" json:"source_note,omitempty"`
}

// Snapshot represents a per-chapter history copy stored under <book>/history/<chapter>.json.gz.
type Snapshot struct {
	ID        string `json:"id"`
	ChapterID string `json:"chapter_id"`
	CreatedAt string `json:"created_at"`
	Reason    string `json:"reason"`
	SHA256    string `json:"sha256"`
	Content   string `json:"content"`
}

// ChapterOrderMap builds a 1-based chapter order map from book.yaml volumes.
func (b *Book) ChapterOrderMap() map[string]int {
	order := make(map[string]int)
	seq := 0
	for _, v := range b.Volumes {
		for _, cid := range v.ChapterIDs {
			seq++
			order[cid] = seq
		}
	}
	return order
}

// OrderedChapterIDs returns chapter IDs in book.yaml order.
func (b *Book) OrderedChapterIDs() []string {
	var ids []string
	for _, v := range b.Volumes {
		ids = append(ids, v.ChapterIDs...)
	}
	return ids
}

// PrecedingChapterIDs returns up to n chapter IDs immediately before currentChapterID.
func (b *Book) PrecedingChapterIDs(currentChapterID string, n int) []string {
	if n <= 0 {
		return nil
	}
	all := b.OrderedChapterIDs()
	idx := slices.Index(all, currentChapterID)
	if idx <= 0 {
		return nil
	}
	start := max(0, idx-n)
	return slices.Clone(all[start:idx])
}

// StatesUpTo returns only the state_log entries at or before currentChapterID
// according to chapterOrder (or falling back to ChapterSeq when absent).
// This prevents future chapters from causing false-positive conflict alerts when editing earlier chapters.
func (c *Character) StatesUpTo(chapterOrder map[string]int, currentChapterID string) []StateLogEntry {
	if c == nil || len(c.StateLog) == 0 {
		return nil
	}
	curOrd, hasCur := chapterOrder[currentChapterID]
	type item struct {
		entry StateLogEntry
		ord   int
		idx   int
	}
	var filtered []item
	for i, e := range c.StateLog {
		ord, ok := chapterOrder[e.ChapterID]
		if !ok {
			if e.ChapterSeq > 0 {
				ord = e.ChapterSeq
			} else {
				ord = 0
			}
		}
		if hasCur {
			if ord <= curOrd {
				filtered = append(filtered, item{entry: e, ord: ord, idx: i})
			}
		} else if e.ChapterID == currentChapterID || e.ChapterSeq == 0 {
			filtered = append(filtered, item{entry: e, ord: ord, idx: i})
		}
	}
	slices.SortStableFunc(filtered, func(a, b item) int {
		if a.ord != b.ord {
			return a.ord - b.ord
		}
		return a.idx - b.idx
	})
	out := make([]StateLogEntry, len(filtered))
	for i, it := range filtered {
		out[i] = it.entry
	}
	return out
}

// LatestStateUpTo returns the most recent state label at or before currentChapterID.
func (c *Character) LatestStateUpTo(chapterOrder map[string]int, currentChapterID string) string {
	entries := c.StatesUpTo(chapterOrder, currentChapterID)
	if len(entries) == 0 {
		return c.CurrentState
	}
	return entries[len(entries)-1].Label
}

// IsActive reports whether a foreshadowing hook is still unresolved.
func (f Foreshadowing) IsActive() bool {
	return f.Status != ForeshadowResolved && f.Status != ForeshadowAbandoned
}

// CountWords counts words in prose using either Han-character-only mode
// or non-whitespace character count (standard Chinese web-novel count with punctuation).
func CountWords(text string, hanOnly bool) int {
	if text == "" {
		return 0
	}
	if hanOnly {
		count := 0
		for _, r := range text {
			if unicode.Is(unicode.Han, r) {
				count++
			}
		}
		return count
	}
	count := 0
	for _, r := range strings.TrimSpace(text) {
		if !unicode.IsSpace(r) {
			count++
		}
	}
	return count
}

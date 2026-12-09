package editor

import (
	"strings"

	"github.com/egoist/mygo/ui/richtext"
	"github.com/gzp233/goWrite/internal/theme"
)

// Bridge wraps a mygo/ui/richtext Document for WYSIWYG chapter editing,
// Markdown round-tripping, and adaptive Warm Stone / Dark Layered styling.
type Bridge struct {
	Doc         *richtext.Document
	CNIndent    bool
	FontSize    float32
	LastSavedMD string
	Dirty       bool
}

func NewBridge(markdownBody string, cnIndent bool, fontSize float32) *Bridge {
	if fontSize <= 0 {
		fontSize = theme.DefaultFontPx
	}
	txt := richtext.ParseMarkdown(markdownBody)
	doc := richtext.NewDocument(txt)
	return &Bridge{
		Doc:         doc,
		CNIndent:    cnIndent,
		FontSize:    fontSize,
		LastSavedMD: normalizeMarkdown(doc.Text().Markdown()),
	}
}

// LoadMarkdown replaces the document text cleanly without recording an undo step.
func (b *Bridge) LoadMarkdown(markdownBody string) {
	txt := richtext.ParseMarkdown(markdownBody)
	b.Doc.SetText(txt)
	b.LastSavedMD = normalizeMarkdown(b.Doc.Text().Markdown())
	b.Dirty = false
}

// Markdown returns the current document serialized as CommonMark Markdown.
func (b *Bridge) Markdown() string {
	return normalizeMarkdown(b.Doc.Text().Markdown())
}

// PlainText returns unformatted prose for word counting and AI conflict checks.
func (b *Bridge) PlainText() string {
	return b.Doc.Text().PlainText()
}

// SelectedText returns the selected substring and its rune offsets.
func (b *Bridge) SelectedText() (text string, start int, end int) {
	anchor, caret := b.Doc.Selection()
	if anchor == caret {
		return "", anchor, caret
	}
	if anchor > caret {
		anchor, caret = caret, anchor
	}
	slice := b.Doc.Text().Slice(anchor, caret)
	return slice.PlainText(), anchor, caret
}

// RuneRange represents a half-open [Start, End) rune offset interval in PlainText.
type RuneRange struct {
	Start int
	End   int
}

// FindAll returns all non-overlapping rune intervals matching query in PlainText.
func (b *Bridge) FindAll(query string) []RuneRange {
	if query == "" {
		return nil
	}
	textRunes := []rune(b.PlainText())
	qRunes := []rune(query)
	if len(qRunes) == 0 || len(textRunes) < len(qRunes) {
		return nil
	}
	var out []RuneRange
	for i := 0; i <= len(textRunes)-len(qRunes); {
		matched := true
		for j := 0; j < len(qRunes); j++ {
			if textRunes[i+j] != qRunes[j] {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, RuneRange{Start: i, End: i + len(qRunes)})
			i += len(qRunes)
		} else {
			i++
		}
	}
	return out
}

// SelectRange updates the editor selection to [start, end) in rune offsets.
func (b *Bridge) SelectRange(start, end int) bool {
	n := b.Doc.Text().Len()
	if start < 0 || end < start || end > n {
		return false
	}
	b.Doc.SetSelection(start, end)
	return true
}

// ReplaceAllMatches replaces all non-overlapping occurrences of query with replacement
// in a single reverse-order edit transaction so earlier offsets stay valid and Undo reverts all.
func (b *Bridge) ReplaceAllMatches(query, replacement string) int {
	matches := b.FindAll(query)
	if len(matches) == 0 {
		return 0
	}
	n := b.Doc.Text().Len()
	count := 0
	b.Doc.Edit(func(e *richtext.Edit) {
		for i := len(matches) - 1; i >= 0; i-- {
			r := matches[i]
			if r.Start < 0 || r.End < r.Start || r.End > n {
				continue
			}
			e.ReplaceString(r.Start, r.End, replacement, b.Doc.TypingAttributes())
			count++
		}
	})
	if count > 0 {
		b.Dirty = b.MarkChanged()
	}
	return count
}

// ReplaceRuneRange replaces the document's runes [start,end) with text, keeping
// the surrounding formatting intact and recording one undo step. The AI review
// path uses it so accepting a proposal never has to guess Markdown offsets.
func (b *Bridge) ReplaceRuneRange(start, end int, text string) bool {
	n := b.Doc.Text().Len()
	if start < 0 || end < start || end > n {
		return false
	}
	replaced := false
	b.Doc.Edit(func(e *richtext.Edit) {
		e.ReplaceString(start, end, text, b.Doc.TypingAttributes())
		replaced = true
	})
	if replaced {
		b.Dirty = b.MarkChanged()
	}
	return replaced
}

// MarkChanged updates Dirty based on comparison against LastSavedMD.
func (b *Bridge) MarkChanged() bool {
	b.Dirty = b.Markdown() != b.LastSavedMD
	return b.Dirty
}

// MarkSaved records the current Markdown as saved and breaks undo coalescing.
func (b *Bridge) MarkSaved() {
	b.LastSavedMD = b.Markdown()
	b.Dirty = false
	b.Doc.BreakUndoCoalescing()
}

// RichTextTheme builds a richtext.Theme matching Warm Stone / Dark Layered tokens
// and optional 2-em Chinese first-line indentation.
func (b *Bridge) RichTextTheme() *richtext.Theme {
	c := theme.Colors()
	t := richtext.DefaultTheme()
	t.Text = c.TextPrimary
	t.Muted = c.TextSecondary
	t.Caret = c.AccentPrimary
	t.Selection = c.HighlightBg
	t.Link = c.AccentPrimary
	t.QuoteBar = c.AccentPrimary
	t.QuoteText = c.TextSecondary
	t.ParagraphSpacing = theme.ParagraphGapEm
	if b.CNIndent {
		t.FirstLineIndent = theme.FirstLineEm
	} else {
		t.FirstLineIndent = 0
	}
	return t
}

func normalizeMarkdown(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

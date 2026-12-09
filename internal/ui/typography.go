package ui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"github.com/gzp233/goWrite/internal/theme"
)

// uiSize returns a reactive font size relative to the configured UI font size.
func (a *App) uiSize(delta float32) func() float32 {
	return func() float32 {
		v := a.UIFontSize.Get() + delta
		if v < 11 {
			return 11
		}
		return v
	}
}

func (a *App) uiSmall() s.Attr {
	return s.FontSize(a.uiSize(-2))
}

func (a *App) uiCaption() s.Attr {
	return s.FontSize(a.uiSize(-1.5))
}

func (a *App) uiBody() s.Attr {
	return s.FontSize(a.UIFontSize.Get)
}

func (a *App) uiHeading() s.Attr {
	return s.Of(s.FontSize(a.uiSize(1.5)), s.FontWeight(s.Bold))
}

func (a *App) uiTitle() s.Attr {
	return s.Of(s.FontSize(a.uiSize(4)), s.FontWeight(s.Bold))
}

func (a *App) editorFontFamily() string {
	return labelToFontFamily(a.EditorFontLabel.Get())
}

// contentFontStyle binds dynamic creative content (prose, AI I/O, summary, etc.)
// to the editor's typography settings.
func (a *App) contentFontStyle() s.Attr {
	return s.Of(s.Font(a.editorFontFamily), s.FontSize(a.FontSize.Get))
}

// inputFontStyle applies the UI (menu) font family at a fixed 16px size to all
// non-prose TextInput and TextArea widgets (including their placeholder text).
func (a *App) inputFontStyle() s.Attr {
	return s.Of(s.Font(a.UIFontFamily.Get), s.FontSize(16))
}

// chapterListFontStyle applies the editor's font family at a fixed 16px size
// to the sidebar chapter directory items.
func (a *App) chapterListFontStyle() s.Attr {
	return s.Of(s.Font(a.editorFontFamily), s.FontSize(16))
}

func (a *App) readOnlyRichTextTheme() *richtext.Theme {
	c := theme.Colors()
	t := richtext.DefaultTheme()
	t.Text = c.TextPrimary
	t.Muted = c.TextSecondary
	t.Caret = c.AccentPrimary
	t.Selection = c.HighlightBg
	t.Link = c.AccentPrimary
	t.QuoteBar = c.AccentPrimary
	t.QuoteText = c.TextSecondary
	t.FirstLineIndent = 0
	t.ParagraphSpacing = 0.45
	t.Padding = [2]float32{2, 2}
	return t
}

// markdownViewer renders formatted Markdown using a read-only, selectable richtext
// document styled with the user's editor font and size.
func (a *App) markdownViewer(getText func() string, placeholder string) {
	m.Dynamic(func() {
		raw := strings.TrimSpace(getText())
		if raw == "" {
			if placeholder != "" {
				m.Text(placeholder).Style(a.contentFontStyle(), s.TextColor(a.colors.TextSecondary)).Selectable()
			}
			return
		}
		doc := richtext.NewDocument(richtext.ParseMarkdown(raw))
		richtext.EditorBase(doc, richtext.EditorOptions{
			Label:       "格式化内容",
			Font:        a.editorFontFamily(),
			FontSize:    a.FontSize.Get(),
			LineHeight:  1.65,
			ReadOnly:    true,
			NoScrollbar: true,
			Theme:       a.readOnlyRichTextTheme(),
		}).Style(s.Width(s.Fill))
	})
}

func (a *App) copyToClipboard(text, label string) {
	if strings.TrimSpace(text) == "" {
		a.toast("没有可复制的内容")
		return
	}
	if uiCtx := a.uiCtx.Load(); uiCtx != nil {
		uiCtx.WriteClipboard(text)
	}
	if label != "" {
		a.toast("已复制" + label)
	} else {
		a.toast("已复制到剪贴板")
	}
}

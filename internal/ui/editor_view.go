package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"github.com/gzp233/goWrite/internal/model"
	"github.com/gzp233/goWrite/internal/theme"
)

func (a *App) editorView() {
	m.Column().Style(
		s.Grow(1),
		s.MinHeight(0),
		s.Width(s.Fill),
		s.Background(a.colors.BgCard),
		s.BorderWidth(1),
		s.BorderColor(a.colors.BorderSubtle),
		s.Radius(theme.RadiusPaper),
	).Children(func() {
		a.editorToolbar()

		m.Show(a.FindOpen.Get, func() {
			a.chapterFindReplaceBar()
		})

		m.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(22, 24)).Children(func() {
			m.Column().Style(
				s.Width(s.Fill),
				s.MaxWidth(theme.MaxProseWidth),
				s.MarginX(s.AutoMargin),
				s.Gap(12),
			).Children(func() {
				m.TextInput(a.ChapterTitle).Placeholder("章节标题").OnChange(func() {
					a.Dirty.Set(true)
				}).Style(
					s.Font(a.editorFontFamily),
					s.FontSize(func() float32 { return a.FontSize.Get() + 5 }),
					s.FontWeight(s.Bold),
					s.Width(s.Fill),
				)

				// Main WYSIWYG richtext.Editor
				m.Dynamic(func() {
					a.Bridge.CNIndent = a.CNIndent.Get()
					a.Bridge.FontSize = a.FontSize.Get()
					fontFam := a.editorFontFamily()
					richtext.EditorBase(a.Bridge.Doc, richtext.EditorOptions{
						Label:       "章节正文",
						Placeholder: "在此开始写作……",
						Font:        fontFam,
						FontSize:    a.FontSize.Get(),
						LineHeight:  theme.LineHeightEm,
						Theme:       a.Bridge.RichTextTheme(),
						NoScrollbar: true,
						SpansVersion: func() int {
							return a.FindHighlightVer.Get()
						},
						Spans: func(_ int, _ richtext.ParagraphStyle, spans []m.Span) []m.Span {
							if !a.FindOpen.Peek() {
								return spans
							}
							query := a.FindQuery.Peek()
							if query == "" {
								return spans
							}
							return highlightSpanQuery(spans, query, a.colors.HighlightBg)
						},
						OnChange: func() {
							if a.Bridge.MarkChanged() {
								a.Dirty.Set(true)
							}
							if a.FindOpen.Peek() {
								a.RefreshChapterFind(false)
							}
							a.recomputeWordCount()
						},
					}).Style(s.Width(s.Fill), s.MinHeight(380))
				})
			})
		})

		a.editorFooter()
	})
}

func highlightSpanQuery(spans []m.Span, query string, bg s.Color) []m.Span {
	if query == "" || len(spans) == 0 {
		return spans
	}
	var out []m.Span
	changed := false
	for _, sp := range spans {
		if sp.ObjectWidth != 0 || sp.Text == "" || !strings.Contains(sp.Text, query) {
			out = append(out, sp)
			continue
		}
		changed = true
		rest := sp.Text
		for rest != "" {
			idx := strings.Index(rest, query)
			if idx < 0 {
				out = append(out, m.Span{Text: rest, Style: sp.Style})
				break
			}
			if idx > 0 {
				out = append(out, m.Span{Text: rest[:idx], Style: sp.Style})
			}
			out = append(out, m.Span{
				Text:  rest[idx : idx+len(query)],
				Style: s.Of(sp.Style, s.Background(bg), s.Radius(3)),
			})
			rest = rest[idx+len(query):]
		}
	}
	if !changed {
		return spans
	}
	return out
}

func (a *App) chapterFindReplaceBar() {
	m.Column().Style(
		s.Width(s.Fill),
		s.Padding(8, 14),
		s.Gap(6),
		s.Background(a.colors.BgBase),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(a.colors.BorderSubtle),
	).Children(func() {
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			m.Text("查找").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Width(36), s.NoShrink(true))
			m.TextInput(a.FindQuery).
				Placeholder("输入章内查找词...").
				OnChange(func() { a.RefreshChapterFind(true) }).
				OnSubmit(func() { a.FindNextMatch() }).
				AutoFocus().
				Style(s.Grow(1), s.MinWidth(160), a.inputFontStyle())

			m.Text(func() string {
				matches := a.FindMatches.Get()
				if len(matches) == 0 {
					if a.FindQuery.Get() == "" {
						return ""
					}
					return "0 处匹配"
				}
				return fmt.Sprintf("%d / %d", a.FindCurrent.Get()+1, len(matches))
			}).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.NoShrink(true))

			m.Button("上一个").OnClick(func() { a.FindPrevMatch() }).Style(a.uiSmall(), s.NoShrink(true))
			m.Button("下一个").OnClick(func() { a.FindNextMatch() }).Style(a.uiSmall(), s.NoShrink(true))
			m.Button("关闭").OnClick(func() { a.CloseChapterFind() }).Style(a.uiSmall(), s.NoShrink(true))
		})

		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			m.Text("替换").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Width(36), s.NoShrink(true))
			m.TextInput(a.ReplaceText).
				Placeholder("替换为...").
				OnSubmit(func() { a.ReplaceCurrentMatch() }).
				Style(s.Grow(1), s.MinWidth(160), a.inputFontStyle())
			m.Button("替换").OnClick(func() { a.ReplaceCurrentMatch() }).Style(a.uiSmall(), s.NoShrink(true))
			m.PrimaryButton("全部替换").OnClick(func() { a.ReplaceAllInChapter() }).Style(a.uiSmall(), s.NoShrink(true))
		})
	})
}

func (a *App) editorToolbar() {
	m.Row().Style(
		s.Width(s.Fill),
		s.Padding(8, 14),
		s.Gap(6),
		s.Wrap(true),
		s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(a.colors.BorderSubtle),
	).Children(func() {
		m.Button(func() string {
			if a.CNIndent.Get() {
				return "✓ 首行缩进"
			}
			return "首行缩进"
		}).OnClick(func() { a.CNIndent.Update(func(v bool) bool { return !v }) }).Style(s.NoShrink(true))

		m.Select(a.EditorFontLabel, fontOptions()).Label("正文字体").OnChange(func() {
			a.applyEditorTypographyFromToolbar()
		}).Style(s.Width(145), s.NoShrink(true))

		m.Select(a.EditorFontSizeLabel, editorFontSizeOptions()).Label("正文字号").OnChange(func() {
			a.applyEditorTypographyFromToolbar()
		}).Style(s.Width(100), s.NoShrink(true))

		m.Button(func() string {
			return chapterStatusToLabel(a.ChapterStatus.Get())
		}).OnClick(func() {
			if a.ChapterStatus.Peek() == string(model.ChapterCompleted) {
				a.ChapterStatus.Set(string(model.ChapterDrafting))
			} else {
				a.ChapterStatus.Set(string(model.ChapterCompleted))
			}
			a.Dirty.Set(true)
		}).Style(s.NoShrink(true))

		m.Button(func() string {
			return fmt.Sprintf("🕒 历史 (%d/%d)", a.SnapshotCount.Get(), a.Cfg.MaxSnapshots)
		}).OnClick(func() {
			a.refreshSnapshotCount()
			if list := a.HistoryList.Peek(); len(list) > 0 {
				a.SelectedSnapID.Set(list[0].ID)
			}
			a.HistoryOpen.Set(true)
		}).Style(s.NoShrink(true))

		m.Button("💾 保存").OnClick(func() { a.SaveCurrentChapter("手动保存") }).Style(s.NoShrink(true))

		m.Button(func() string {
			if a.FindOpen.Get() {
				return "🔍 收起查找"
			}
			return "🔍 查找替换"
		}).Tooltip("章内查找与替换 (⌘F)").OnClick(func() {
			if a.FindOpen.Peek() {
				a.CloseChapterFind()
			} else {
				a.OpenChapterFind()
			}
		}).Style(s.NoShrink(true))
	})
}

func (a *App) editorFooter() {
	m.Row().Style(
		s.Width(s.Fill),
		s.Padding(6, 14),
		s.Gap(12),
		s.Align(s.Center),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(a.colors.BorderSubtle),
	).Children(func() {
		m.Button(func() string {
			mode := "含标点"
			if a.HanOnlyCount.Get() {
				mode = "纯汉字"
			}
			return fmt.Sprintf("字数 %d（%s）", a.WordCount.Get(), mode)
		}).OnClick(func() {
			a.HanOnlyCount.Update(func(v bool) bool { return !v })
			a.recomputeWordCount()
		})

		m.Text(func() string {
			switch a.Cfg.SaveMode {
			case "interval-and-close":
				return fmt.Sprintf("每 %d 秒自动保存 + 关闭时快照", a.Cfg.AutoSaveIntervalSec)
			case "manual-only":
				return SaveLabelManualOnly
			default:
				return SaveLabelManualAndClose
			}
		}).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Grow(1))

		m.Text(func() string {
			if a.Dirty.Get() {
				return "● 未保存修改"
			}
			return "● 已保存"
		}).Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
	})
}

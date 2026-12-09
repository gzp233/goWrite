package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"github.com/gzp233/goWrite/internal/editor"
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

		m.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(22, 24)).Children(func() {
			m.Column().Style(
				s.Width(s.Fill),
				s.MaxWidth(theme.MaxProseWidth),
				s.MarginX(s.AutoMargin),
				s.Gap(12),
			).Children(func() {
				m.Text(func() string {
					return fmt.Sprintf("%s · 状态：%s", a.chapterDisplayNum(a.ActiveChapterID.Get()), chapterStatusToLabel(a.ChapterStatus.Get()))
				}).Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary)).Selectable()

				m.TextInput(a.ChapterTitle).Placeholder("章节标题").OnChange(func() {
					a.Dirty.Set(true)
				}).Style(
					s.Font(a.editorFontFamily),
					s.FontSize(func() float32 { return a.FontSize.Get() + 5 }),
					s.FontWeight(s.Bold),
					s.Width(s.Fill),
				)

				// Formatted & copyable Chapter Summary card
				a.chapterSummaryCard()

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
						OnChange: func() {
							if a.Bridge.MarkChanged() {
								a.Dirty.Set(true)
							}
							a.recomputeWordCount()
						},
					}).Style(s.Width(s.Fill), s.MinHeight(380))
				})

				// Anchored AI Review & Red/Green Diff Card
				m.Show(a.ReviewOpen.Get, func() {
					a.reviewDiffCard()
				})
			})
		})

		a.editorFooter()
	})
}

func (a *App) chapterSummaryCard() {
	m.Column().Style(
		s.Width(s.Fill),
		s.Padding(8, 12),
		s.Gap(8),
		s.Radius(theme.RadiusSmall),
		s.Background(a.colors.BgBase),
		s.BorderWidth(1),
		s.BorderColor(a.colors.BorderSubtle),
	).Children(func() {
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			m.Button(func() string {
				if a.SummaryExpanded.Get() {
					return "▾ 本章摘要"
				}
				return "▸ 本章摘要"
			}).OnClick(func() {
				a.SummaryExpanded.Update(func(v bool) bool { return !v })
			}).Style(
				a.uiCaption(),
				s.FontWeight(s.Bold),
				s.TextColor(a.colors.TextSecondary),
				s.Padding(2, 6),
				s.NoShrink(true),
			)

			m.Show(func() bool { return !a.SummaryExpanded.Get() && !a.SummaryBusy.Get() }, func() {
				m.Button(func() string {
					if p := singleLinePreviewText(a.ChapterSummary.Get(), 36); p != "" {
						return p
					}
					return "点击展开查看或编辑摘要"
				}).OnClick(func() {
					a.SummaryExpanded.Set(true)
				}).Style(
					a.uiSmall(),
					s.TextColor(a.colors.TextSecondary),
					s.Grow(1),
					s.MinWidth(0),
					s.Justify(s.Start),
					s.SingleLine(true),
				)
			})

			m.Show(func() bool { return a.SummaryExpanded.Get() && !a.SummaryBusy.Get() }, func() {
				m.Spacer()
			})

			m.Show(a.SummaryBusy.Get, func() {
				m.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1)).Children(func() {
					m.Spinner()
					m.Text("正在提炼摘要与状态...").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
					m.Button("取消").OnClick(func() {
						a.CancelAICall()
						a.toast("已取消生成摘要")
					}).Style(a.uiSmall())
				})
			})

			m.Show(a.SummaryExpanded.Get, func() {
				m.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
					m.Button("复制").OnClick(func() {
						a.copyToClipboard(a.ChapterSummary.Peek(), "章节摘要")
					}).Style(a.uiSmall())
					m.Button(func() string {
						if a.SummaryEditing.Get() {
							return "完成"
						}
						return "编辑"
					}).OnClick(func() {
						a.SummaryEditing.Update(func(v bool) bool { return !v })
					}).Style(a.uiSmall())
				})
			})
		})

		m.Show(a.SummaryExpanded.Get, func() {
			m.Dynamic(func() {
				if a.SummaryEditing.Get() {
					m.TextArea(a.ChapterSummary).Placeholder("输入本章剧情摘要（支持 Markdown）...").OnChange(func() {
						a.Dirty.Set(true)
					}).Lines(4, 120).Style(s.Width(s.Fill), s.MinHeight(110), a.contentFontStyle())
					return
				}
				a.markdownViewer(a.ChapterSummary.Get, "暂无摘要，可点击上方工具栏「✨ 生成摘要与状态」或「编辑」补充。")
			})

			m.Dynamic(func() {
				changes := a.SummaryStateChanges.Get()
				if len(changes) == 0 {
					return
				}
				m.Column().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					s.Gap(6),
					s.Radius(6),
					s.Background(a.colors.BgCard),
					s.BorderWidth(1),
					s.BorderColor(a.colors.BorderSubtle),
				).Children(func() {
					m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
						m.Text("AI 识别到角色状态变化（可一键追加到角色 state_log）").Style(a.uiSmall(), s.FontWeight(s.Bold), s.TextColor(a.colors.AccentPrimary), s.Grow(1))
						m.Button("忽略全部").OnClick(func() { a.SummaryStateChanges.Set(nil) }).Style(a.uiSmall())
					})
					for i, chg := range changes {
						idx := i
						item := chg
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text(fmt.Sprintf("• %s：%s", item.CharacterName, item.Label)).Style(a.contentFontStyle(), s.Grow(1)).Selectable()
							m.Button("＋ 追加到状态日志").OnClick(func() {
								a.ApplySummaryStateChange(idx)
							}).Style(a.uiSmall(), s.NoShrink(true))
						})
					}
				})
			})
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
		m.Button("加粗").Tooltip("加粗").OnClick(a.Bridge.Doc.ToggleBold).Style(s.NoShrink(true))
		m.Button("斜体").Tooltip("斜体").OnClick(a.Bridge.Doc.ToggleItalic).Style(s.NoShrink(true))
		m.Button("小节").Tooltip("小节标题").OnClick(func() { a.Bridge.Doc.SetHeading(2) }).Style(s.NoShrink(true))
		m.Button("引用").Tooltip("引用").OnClick(a.Bridge.Doc.ToggleQuote).Style(s.NoShrink(true))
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
			return fmt.Sprintf("🕒 历史副本 (%d/%d)", a.SnapshotCount.Get(), a.Cfg.MaxSnapshots)
		}).OnClick(func() {
			a.refreshSnapshotCount()
			if list := a.HistoryList.Peek(); len(list) > 0 {
				a.SelectedSnapID.Set(list[0].ID)
			}
			a.HistoryOpen.Set(true)
		}).Style(s.NoShrink(true))

		m.Button("💾 保存副本").OnClick(func() { a.SaveCurrentChapter("手动保存") }).Style(s.NoShrink(true))

		m.PrimaryButton("✦ 逻辑体检").Tooltip("自动检查当前选区，未选区时检查全章").OnClick(func() {
			a.RunReviewCheck(ReviewKindLogic, "")
		}).Style(s.NoShrink(true))

		m.Button(func() string {
			if a.SummaryBusy.Get() {
				return "✨ 生成摘要中…"
			}
			return "✨ 生成摘要与状态"
		}).Disabled(a.SummaryBusy.Get).OnClick(func() {
			a.GenerateChapterSummary()
		}).Style(s.NoShrink(true))

		m.Button("🚫 雷点体检").Tooltip("自动检查当前选区或全章是否触发规避雷点").OnClick(func() {
			a.RunReviewCheck(ReviewKindTaboo, "")
		}).Style(s.NoShrink(true))

		m.Button("🎨 文风体检").Tooltip("自动对照文风参考规范体检选区或全章").OnClick(func() {
			a.RunReviewCheck(ReviewKindStyle, "")
		}).Style(s.NoShrink(true))
	})
}

func (a *App) reviewDiffCard() {
	m.Column().Style(
		s.Width(s.Fill),
		s.Padding(16),
		s.Gap(10),
		s.Radius(theme.RadiusCard),
		s.Background(a.colors.BgBase),
		s.BorderWidth(1, 1, 1, 4),
		s.BorderColor(a.colors.AccentWarning),
	).Children(func() {
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			m.Text(a.ReviewTitle).Style(a.uiHeading(), s.Grow(1)).Selectable()
			m.Text(a.ReviewProvider).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
			m.Show(func() bool { return a.ReviewProposed.Get() != "" || len(a.ReviewConflicts.Get()) > 0 }, func() {
				m.Button("复制建议").OnClick(func() {
					var sb strings.Builder
					for _, it := range a.ReviewConflicts.Peek() {
						fmt.Fprintf(&sb, "- [%s] %s\n", it.Evidence, it.Message)
					}
					if prop := strings.TrimSpace(a.ReviewProposed.Peek()); prop != "" {
						if sb.Len() > 0 {
							sb.WriteByte('\n')
						}
						sb.WriteString(prop)
					}
					a.copyToClipboard(sb.String(), "体检结果")
				}).Style(a.uiSmall())
			})
		})

		m.Dynamic(func() {
			pills := a.ReviewPills.Get()
			if len(pills) == 0 {
				return
			}
			m.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				for _, p := range pills {
					m.Badge(p)
				}
			})
		})

		m.Show(a.ReviewBusy.Get, func() {
			m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				m.Spinner()
				m.Text(func() string {
					switch a.ReviewKind.Get() {
					case ReviewKindTaboo:
						return "正在对照雷点清单进行体检..."
					case ReviewKindStyle:
						return "正在对照文风参考规范进行体检..."
					default:
						return "正在分析设定与状态日志..."
					}
				}).Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary), s.Grow(1))
				m.Button("取消").OnClick(func() {
					a.CancelAICall()
					a.ReviewBusy.Set(false)
					a.ReviewOpen.Set(false)
					a.toast("已取消本次 AI 体检")
				})
			})
		})

		m.Dynamic(func() {
			items := a.ReviewConflicts.Get()
			if len(items) == 0 {
				return
			}
			m.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
				for _, it := range items {
					m.Column().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Radius(6),
						s.Background(a.colors.BgCard),
						s.BorderWidth(1),
						s.BorderColor(a.colors.BorderSubtle),
						s.Gap(4),
					).Children(func() {
						m.Text("⚠ "+it.Evidence).Style(a.uiSmall(), s.FontWeight(s.Bold), s.TextColor(a.colors.AccentWarning))
						m.Text(it.Message).Style(a.contentFontStyle())
					}).Selectable()
				}
			})
		})

		m.Dynamic(func() {
			segs := a.ReviewSegments.Get()
			if len(segs) == 0 {
				return
			}
			spans := make([]m.Span, 0, len(segs))
			for _, seg := range segs {
				st := s.Attr{}
				switch seg.Op {
				case editor.DiffDelete:
					st = s.Of(s.Background(a.colors.DiffDeleteBg), s.TextColor(a.colors.DiffDeleteFg), s.Strikethrough(true), s.Padding(1, 3), s.Radius(3))
				case editor.DiffInsert:
					st = s.Of(s.Background(a.colors.DiffInsertBg), s.TextColor(a.colors.DiffInsertFg), s.Padding(1, 3), s.Radius(3))
				}
				spans = append(spans, m.Span{Text: seg.Text, Style: st})
			}
			m.Column().Style(
				s.Width(s.Fill),
				s.Padding(10),
				s.Radius(6),
				s.Background(a.colors.BgCard),
				s.BorderWidth(1),
				s.BorderColor(a.colors.BorderSubtle),
			).Children(func() {
				m.RichText(func() { m.Spans(spans) }).Style(a.contentFontStyle(), s.LineHeight(1.7)).Selectable()
			})
		})

		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			m.Text("采纳前将自动备份历史副本").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Grow(1))
			m.Button("忽略提示").OnClick(func() {
				if a.ReviewSession != nil {
					a.ReviewSession.Dismiss()
				}
				a.ReviewOpen.Set(false)
			})
			m.Button("↻ 重新生成").OnClick(func() {
				if a.ReviewSession != nil {
					a.RunReviewCheck(a.ReviewKind.Peek(), a.ReviewSession.OriginalText)
				}
			})
			m.PrimaryButton("✓ 采纳优化").Disabled(func() bool { return a.ReviewProposed.Get() == "" }).OnClick(func() { a.AcceptReviewProposal() })
		})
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

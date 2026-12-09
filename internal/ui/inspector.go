package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/theme"
)

func (a *App) inspectorView() {
	m.ScrollView().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.MinWidth(0),
		s.MinHeight(0),
	).Children(func() {
		m.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			// Card 1: Time-aware Character state_log
			m.Column().Style(a.cardStyle()).Children(func() {
				m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					m.Text("👤 本章关联角色状态").Style(a.uiCaption(), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0))
					m.Badge(func() string { return "截止 " + a.chapterDisplayNum(a.ActiveChapterID.Get()) })
				})
				m.Dynamic(func() {
					book := a.currentBook()
					ch := a.currentChapter()
					if book == nil || ch == nil {
						return
					}
					order := book.ChapterOrderMap()
					linked := make(map[string]bool)
					for _, cid := range ch.Characters {
						linked[cid] = true
					}
					m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
						for _, char := range a.Characters.Get() {
							if !linked[char.ID] {
								continue
							}
							visible := char.StatesUpTo(order, ch.ID)
							hiddenCount := len(char.StateLog) - len(visible)
							m.Column().Style(
								s.Width(s.Fill),
								s.Padding(8, 10),
								s.Radius(6),
								s.Background(a.colors.BgBase),
								s.BorderWidth(1),
								s.BorderColor(a.colors.BorderSubtle),
								s.Gap(4),
							).Children(func() {
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
									m.Text(char.Name).Style(s.FontWeight(s.Semibold), s.Grow(1), s.MinWidth(0))
									m.Text(char.Realm).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								})
								if hiddenCount > 0 {
									m.Text(fmt.Sprintf("已屏蔽 %d 条未来章节状态", hiddenCount)).Style(a.uiSmall(), s.TextColor(a.colors.AccentSuccess))
								}
								for _, st := range visible {
									m.Text(fmt.Sprintf("%s · %s", a.chapterDisplayNum(st.ChapterID), st.Label)).Style(a.uiCaption())
								}
							}).Selectable()
						}
					})
				})
			})

			// Card 2: Unresolved Foreshadowing
			m.Column().Style(a.cardStyle()).Children(func() {
				m.Text("🕸 未回收伏笔").Style(a.uiCaption(), s.FontWeight(s.Bold))
				m.Dynamic(func() {
					m.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
						for _, fs := range a.Foreshadows.Get() {
							if !fs.IsActive() {
								continue
							}
							m.Column().Style(
								s.Width(s.Fill),
								s.Padding(8, 10),
								s.Radius(6),
								s.Background(a.colors.BgBase),
								s.BorderWidth(1),
								s.BorderColor(a.colors.BorderSubtle),
								s.Gap(3),
							).Children(func() {
								m.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
									m.Text(fs.Title).Style(s.FontWeight(s.Semibold), a.uiCaption(), s.Grow(1), s.MinWidth(0))
									m.Badge(foreshadowStatusToLabel(string(fs.Status)))
								})
								m.Text(fs.Rule).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							}).Selectable()
						}
					})
				})
			})

			// Card 3: Quick @ Mention AI Assistant
			m.Column().Style(a.cardStyle()).Children(func() {
				m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					m.Text("✦ AI 助手（精准上下文）").Style(a.uiCaption(), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0))
					m.Select(a.AIProviderChoice, providerOptions()).Label("AI 引擎").Style(s.Width(115), s.NoShrink(true))
				})

				var ta *m.TextAreaElement
				ta = m.TextArea(a.AIQuickPrompt).
					Placeholder("输入创作问题，键入 @ 可引用角色/设定/时间线/章节...").
					Lines(3, 6).
					TextRanges(a.aiPromptMentionRanges).
					OnChange(func() { a.updateMentionPopup(ta) }).
					OnTextKey(func(k m.TextKey) bool { return a.handleMentionKey(ta, k) }).
					OnSubmit(func() { a.RunQuickAI() })
				ta.Style(s.Width(s.Fill), s.MinHeight(82), a.contentFontStyle())

				// @mention autocomplete dropdown right below the input box
				m.Show(a.MentionOpen.Get, func() {
					m.Column().Style(
						s.Width(s.Fill),
						s.MaxHeight(220),
						s.Padding(4),
						s.Gap(2),
						s.Radius(theme.RadiusSmall),
						s.Background(a.colors.BgBase),
						s.BorderWidth(1),
						s.BorderColor(a.colors.AccentPrimary),
					).Children(func() {
						m.Text("选择引用对象（↑↓ 切换，Enter/点击确认，Esc 关闭）").Style(
							a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Padding(2, 6),
						)
						m.ScrollView().Style(s.MaxHeight(180), s.Width(s.Fill)).Children(func() {
							m.Dynamic(func() {
								items := a.MentionItems.Get()
								sel := a.MentionSelected.Get()
								m.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
									for i, cand := range items {
										cRef := cand
										active := i == sel
										m.Button("").OnClick(func() {
											a.acceptMentionCandidate(ta, cRef)
										}).Style(
											s.Width(s.Fill),
											s.Justify(s.Start),
											s.Padding(5, 8),
											s.Radius(5),
											s.When(active, s.Background(a.colors.HighlightBg)),
										).Children(func() {
											m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
												m.Badge(cRef.KindLabel)
												m.Text("@"+cRef.Name).Style(a.uiCaption(), s.FontWeight(s.Semibold), s.TextColor(a.colors.MentionFg))
												if cRef.Subtitle != "" {
													m.Text(cRef.Subtitle).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
												}
											})
										})
									}
								})
							})
						})
					})
				})

				m.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					// Offer the characters actually linked to this chapter
					m.Dynamic(func() {
						ch := a.currentChapter()
						if ch == nil || len(ch.Characters) == 0 {
							return
						}
						byID := make(map[string]string, len(a.Characters.Get()))
						for _, c := range a.Characters.Get() {
							byID[c.ID] = c.Name
						}
						m.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
							for _, cid := range ch.Characters {
								name := byID[cid]
								if name == "" {
									continue
								}
								mention := "@" + name
								m.Button("+"+mention).OnClick(func() {
									a.AIQuickPrompt.Update(func(v string) string {
										if strings.TrimSpace(v) == "" {
											return mention + " "
										}
										return strings.TrimRight(v, " ") + " " + mention + " "
									})
								}).Style(a.uiSmall(), s.TextColor(a.colors.MentionFg))
							}
						})
					})
					m.Spacer()
					m.PrimaryButton(func() string {
						if a.AIQuickBusy.Get() {
							return "生成中…"
						}
						return "发送"
					}).Disabled(a.AIQuickBusy.Get).OnClick(func() { a.RunQuickAI() }).Style(s.NoShrink(true))
				})

				m.Show(a.AIQuickBusy.Get, func() {
					m.Row().Style(
						s.Width(s.Fill),
						s.Padding(6, 8),
						s.Gap(8),
						s.Align(s.Center),
						s.Radius(6),
						s.Background(a.colors.BgBase),
					).Children(func() {
						m.Spinner()
						m.Text("正在思考并生成回复…").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Grow(1))
						m.Button("取消").OnClick(func() {
							a.CancelAICall()
							a.toast("已取消本次 AI 对话")
						}).Style(a.uiSmall())
					})
				})

				m.Show(func() bool { return strings.TrimSpace(a.AIQuickOutput.Get()) != "" }, func() {
					m.Column().Style(
						s.Width(s.Fill),
						s.Padding(10),
						s.Gap(8),
						s.Radius(6),
						s.Background(a.colors.BgBase),
						s.BorderWidth(1),
						s.BorderColor(a.colors.BorderSubtle),
					).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
							m.Text("AI 回复").Style(a.uiSmall(), s.FontWeight(s.Bold), s.TextColor(a.colors.TextSecondary), s.Grow(1))
							m.Button("复制").OnClick(func() {
								a.copyToClipboard(a.AIQuickOutput.Peek(), "AI 回复")
							}).Style(a.uiSmall())
							m.Button("清空").OnClick(func() {
								a.AIQuickOutput.Set("")
							}).Style(a.uiSmall())
						})
						a.markdownViewer(a.AIQuickOutput.Get, "")
					})
				})
			})

			// Card 4: Timeline Anchor
			m.Column().Style(a.cardStyle()).Children(func() {
				m.Text("⏳ 本章时间锚点").Style(a.uiCaption(), s.FontWeight(s.Bold))
				m.Text(func() string {
					ch := a.currentChapter()
					if ch == nil {
						return ""
					}
					return ch.TimelineAnchor
				}).Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary)).Selectable()
			})
		})
	})
}

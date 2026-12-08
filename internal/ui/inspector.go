package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"
)

func (a *App) inspectorView() {
	m.ScrollView().Style(
		s.Width(324),
		s.NoShrink(true),
		s.MinHeight(0),
	).Children(func() {
		m.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			// Card 1: Time-aware Character state_log
			m.Column().Style(a.cardStyle()).Children(func() {
				m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					m.Text("👤 本章关联角色状态").Style(s.FontWeight(s.Bold), s.FontSize(13), s.Grow(1))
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
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
									m.Text(char.Name).Style(s.FontWeight(s.Semibold), s.Grow(1))
									m.Text(char.Realm).Style(s.FontSize(11), s.TextColor(a.colors.TextSecondary))
								})
								if hiddenCount > 0 {
									m.Text(fmt.Sprintf("已屏蔽 %d 条未来章节状态", hiddenCount)).Style(s.FontSize(11), s.TextColor(a.colors.AccentSuccess))
								}
								for _, st := range visible {
									m.Text(fmt.Sprintf("%s · %s", a.chapterDisplayNum(st.ChapterID), st.Label)).Style(s.FontSize(12))
								}
							})
						}
					})
				})
			})

			// Card 2: Unresolved Foreshadowing
			m.Column().Style(a.cardStyle()).Children(func() {
				m.Text("🕸 未回收伏笔").Style(s.FontWeight(s.Bold), s.FontSize(13))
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
								m.Row().Style(s.Width(s.Fill)).Children(func() {
									m.Text(fs.Title).Style(s.FontWeight(s.Semibold), s.FontSize(12), s.Grow(1))
									m.Badge(foreshadowStatusToLabel(string(fs.Status)))
								})
								m.Text(fs.Rule).Style(s.FontSize(11), s.TextColor(a.colors.TextSecondary))
							})
						}
					})
				})
			})

			// Card 3: Quick @ Mention AI Assistant
			m.Column().Style(a.cardStyle()).Children(func() {
				m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					m.Text("✦ AI 助手（精准上下文）").Style(s.FontWeight(s.Bold), s.FontSize(13), s.Grow(1))
					m.Select(a.AIProviderChoice, providerOptions()).Label("AI 引擎").Style(s.Width(115))
				})
				m.TextArea(a.AIQuickPrompt).Style(s.Width(s.Fill), s.Height(72))
				m.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					// Offer the characters actually linked to this chapter, not a
					// name from the bundled sample book.
					m.Dynamic(func() {
						ch := a.currentChapter()
						if ch == nil || len(ch.Characters) == 0 {
							return
						}
						byID := make(map[string]string, len(a.Characters.Get()))
						for _, c := range a.Characters.Get() {
							byID[c.ID] = c.Name
						}
						m.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
							for _, cid := range ch.Characters {
								name := byID[cid]
								if name == "" {
									continue
								}
								mention := "@" + name
								m.Button("+" + mention).OnClick(func() {
									a.AIQuickPrompt.Update(func(v string) string {
										return strings.TrimSpace(v + " " + mention)
									})
								}).Style(s.FontSize(11))
							}
						})
					})
					m.Spacer()
					m.PrimaryButton("发送").Disabled(a.AIQuickBusy.Get).OnClick(func() { a.RunQuickAI() })
				})
				m.Show(func() bool { return a.AIQuickOutput.Get() != "" }, func() {
					m.Text(a.AIQuickOutput).Style(
						s.FontSize(12),
						s.Padding(8),
						s.Radius(6),
						s.Background(a.colors.BgBase),
						s.Width(s.Fill),
					)
				})
			})

			// Card 4: Timeline Anchor
			m.Column().Style(a.cardStyle()).Children(func() {
				m.Text("⏳ 本章时间锚点").Style(s.FontWeight(s.Bold), s.FontSize(13))
				m.Text(func() string {
					ch := a.currentChapter()
					if ch == nil {
						return ""
					}
					return ch.TimelineAnchor
				}).Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
			})
		})
	})
}

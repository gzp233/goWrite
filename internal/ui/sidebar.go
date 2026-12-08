package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"
)

func (a *App) sidebarView() {
	m.Column().Style(
		s.Width(256),
		s.NoShrink(true),
		s.MinHeight(0),
		s.Gap(8),
		s.Padding(4, 2),
	).Children(func() {
		m.Text("工作台视图").Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(a.colors.TextSecondary), s.Padding(0, 8))

		navBtn := func(label string, kind ViewKind) {
			m.Button(label).OnClick(func() { a.ActiveView.Set(kind) }).Style(
				s.Width(s.Fill),
				s.Justify(s.Start),
				s.Padding(6, 10),
				s.Radius(6),
				s.Dynamic(func() s.Attr {
					if a.ActiveView.Get() == kind {
						return s.Of(
							s.Background(a.colors.BgCard),
							s.BorderWidth(1),
							s.BorderColor(a.colors.BorderSubtle),
							s.TextColor(a.colors.AccentPrimary),
							s.FontWeight(s.Semibold),
						)
					}
					return s.Of(s.TextColor(a.colors.TextSecondary))
				}),
			)
		}

		m.Column().Style(s.Gap(2)).Children(func() {
			navBtn("✍ 正文写作", ViewEditor)
			navBtn("👤 角色档案", ViewCharacters)
			navBtn("🌏 世界观设定", ViewWorld)
			navBtn("🕸 伏笔追踪表", ViewForeshadowing)
			navBtn("⏳ 时间线视图", ViewTimeline)
			navBtn("🗂 卷章大纲", ViewOutline)
		})

		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(4, 8, 0, 8)).Children(func() {
			m.Text("卷章目录（右键调序）").Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(a.colors.TextSecondary), s.Grow(1))
			m.Button("＋新章").OnClick(func() { a.AddNewChapter() }).Style(s.FontSize(11), s.Padding(2, 6))
		})

		m.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			m.Dynamic(func() {
				book := a.currentBook()
				chs := a.Chapters.Get()
				if book == nil {
					return
				}
				chapByID := make(map[string]int, len(chs))
				for i, c := range chs {
					chapByID[c.ID] = i
				}

				m.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
					seq := 0
					for _, vol := range book.Volumes {
						volCopy := vol
						m.Text(fmt.Sprintf("▾ %s (%d)", volCopy.Name, len(volCopy.ChapterIDs))).Style(
							s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(a.colors.TextSecondary), s.Padding(2, 8),
						)
						m.Column().Style(s.Gap(1), s.Width(s.Fill)).Children(func() {
							for _, cid := range volCopy.ChapterIDs {
								idx, ok := chapByID[cid]
								if !ok {
									continue
								}
								seq++
								ch := chs[idx]
								chID := ch.ID
								chTitle := ch.Title
								active := a.ActiveChapterID.Get() == chID
								rowStyle := s.Of(
									s.Width(s.Fill),
									s.Justify(s.Start),
									s.Padding(3, 8),
									s.Radius(5),
									s.FontSize(13),
								)
								if active {
									rowStyle = s.Of(
										rowStyle,
										s.Background(a.colors.BgCard),
										s.BorderWidth(1),
										s.BorderColor(a.colors.BorderSubtle),
										s.TextColor(a.colors.AccentPrimary),
										s.FontWeight(s.Semibold),
									)
								}
								m.Button(fmt.Sprintf("%d. %s", seq, chTitle)).OnClick(func() {
									a.selectChapter(chID, true)
									a.ActiveView.Set(ViewEditor)
								}).ContextMenu(func(menu *m.Menu) {
									menu.Item("移动到第 X 章前…").OnClick(func() {
										a.OpenMoveChapterDialog(chID, chTitle, false)
									})
									menu.Item("移动到第 X 章后…").OnClick(func() {
										a.OpenMoveChapterDialog(chID, chTitle, true)
									})
								}).Style(rowStyle)
							}
						})
					}
				})
			})
		})
	})
}

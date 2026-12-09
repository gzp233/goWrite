package ui

import (
	"fmt"
	"maps"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/theme"
)

func (a *App) isVolumeCollapsed(volID string) bool {
	if volID == "" {
		return false
	}
	return a.CollapsedVolumes.Get()[volID]
}

func (a *App) toggleVolumeCollapsed(volID string) {
	if volID == "" {
		return
	}
	a.CollapsedVolumes.Update(func(cur map[string]bool) map[string]bool {
		next := maps.Clone(cur)
		if next == nil {
			next = make(map[string]bool)
		}
		next[volID] = !next[volID]
		return next
	})
}

func (a *App) setAllVolumesCollapsed(collapsed bool) {
	book := a.currentBook()
	if book == nil {
		return
	}
	next := make(map[string]bool, len(book.Volumes))
	for _, v := range book.Volumes {
		next[v.ID] = collapsed
	}
	a.CollapsedVolumes.Set(next)
}

func (a *App) sidebarView() {
	folderHeader := func(icon, title string, open *m.Signal[bool], count func() int, actionLabel, actionTip string, onAction func()) {
		m.Row().Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(4),
			s.Padding(3, 4),
			s.Radius(6),
			s.Background(a.colors.BgBase),
		).Children(func() {
			m.Button(func() string {
				arrow := "▸"
				if open.Get() {
					arrow = "▾"
				}
				return fmt.Sprintf("%s %s %s (%d)", arrow, icon, title, count())
			}).OnClick(func() {
				open.Update(func(v bool) bool { return !v })
			}).Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Justify(s.Start),
				s.Padding(4, 6),
				a.uiCaption(),
				s.FontWeight(s.Bold),
				s.TextColor(a.colors.TextPrimary),
			)
			if onAction != nil {
				m.Button(actionLabel).Tooltip(actionTip).OnClick(onAction).Style(
					a.uiSmall(),
					s.Padding(2, 6),
					s.NoShrink(true),
				)
			}
		})
	}

	treeItemStyle := func(active bool, extra s.Attr) s.Attr {
		base := s.Of(
			s.Width(s.Fill),
			s.Justify(s.Start),
			s.Padding(4, 8),
			s.Radius(5),
			s.SingleLine(true),
			extra,
		)
		if active {
			return s.Of(
				base,
				s.Background(a.colors.HighlightBg),
				s.BorderWidth(1),
				s.BorderColor(a.colors.BorderSubtle),
				s.TextColor(a.colors.AccentPrimary),
				s.FontWeight(s.Semibold),
			)
		}
		return base
	}

	m.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.MinWidth(0),
		s.MinHeight(0),
		s.Padding(8),
		s.Gap(6),
		s.Background(a.colors.BgCard),
		s.BorderWidth(1),
		s.BorderColor(a.colors.BorderSubtle),
		s.Radius(theme.RadiusCard),
	).Children(func() {
		m.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				// Folder 1: Worldbuilding
				folderHeader("🌏", "世界观设定", a.FolderWorldOpen, func() int { return len(a.WorldEntries.Get()) }, "", "", nil)
				m.Show(a.FolderWorldOpen.Get, func() {
					m.Dynamic(func() {
						entries := a.WorldEntries.Get()
						curView := a.ActiveView.Get()
						selID := a.SelectedWorldID.Get()
						m.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 2, 12), s.Gap(2)).Children(func() {
							if len(entries) == 0 {
								m.Text("暂无设定").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Padding(2, 8))
								return
							}
							for _, w := range entries {
								wRef := w
								active := curView == ViewWorld && selID == wRef.ID
								m.Button(wRef.Title).OnClick(func() {
									a.selectWorldByID(wRef.ID)
									a.ActiveView.Set(ViewWorld)
								}).Style(treeItemStyle(active, a.uiCaption()))
							}
						})
					})
				})

				// Folder 2: Characters
				folderHeader("👤", "所有角色", a.FolderCharsOpen, func() int { return len(a.Characters.Get()) }, "", "", nil)
				m.Show(a.FolderCharsOpen.Get, func() {
					m.Dynamic(func() {
						chars := a.Characters.Get()
						curView := a.ActiveView.Get()
						selID := a.SelectedCharID.Get()
						m.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 2, 12), s.Gap(2)).Children(func() {
							if len(chars) == 0 {
								m.Text("暂无角色").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Padding(2, 8))
								return
							}
							for _, c := range chars {
								cRef := c
								active := curView == ViewCharacters && selID == cRef.ID
								m.Button(cRef.Name).OnClick(func() {
									a.selectCharacterByID(cRef.ID)
									a.ActiveView.Set(ViewCharacters)
								}).Style(treeItemStyle(active, a.uiCaption()))
							}
						})
					})
				})

				// Folder 3: Foreshadowing
				folderHeader("🕸", "所有伏笔", a.FolderFSOpen, func() int { return len(a.Foreshadows.Get()) }, "", "", nil)
				m.Show(a.FolderFSOpen.Get, func() {
					m.Dynamic(func() {
						fss := a.Foreshadows.Get()
						curView := a.ActiveView.Get()
						selID := a.SelectedForeshadowID.Get()
						m.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 2, 12), s.Gap(2)).Children(func() {
							if len(fss) == 0 {
								m.Text("暂无伏笔").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Padding(2, 8))
								return
							}
							for _, fs := range fss {
								fsRef := fs
								active := curView == ViewForeshadowing && selID == fsRef.ID
								lbl := fmt.Sprintf("[%s] %s", foreshadowStatusToLabel(string(fsRef.Status)), fsRef.Title)
								m.Button(lbl).OnClick(func() {
									a.selectForeshadowByID(fsRef.ID)
									a.ActiveView.Set(ViewForeshadowing)
								}).Style(treeItemStyle(active, a.uiCaption()))
							}
						})
					})
				})

				// Folder 4: Volumes & Chapters (Expanded by default)
				folderHeader("📚", "卷章目录", a.FolderChaptersOpen, func() int { return len(a.Chapters.Get()) }, "＋新章", "新建章节", func() {
					a.AddNewChapter()
				})
				m.Show(a.FolderChaptersOpen.Get, func() {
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
						activeChapID := a.ActiveChapterID.Get()

						m.Column().Style(s.Gap(4), s.Width(s.Fill), s.Padding(0, 0, 0, 8)).Children(func() {
							seq := 0
							for _, vol := range book.Volumes {
								volCopy := vol
								collapsed := a.isVolumeCollapsed(volCopy.ID)
								volArrow := "▾"
								if collapsed {
									volArrow = "▸"
								}
								m.Button(fmt.Sprintf("%s %s (%d)", volArrow, volCopy.Name, len(volCopy.ChapterIDs))).OnClick(func() {
									a.toggleVolumeCollapsed(volCopy.ID)
								}).Style(
									s.Width(s.Fill),
									s.Justify(s.Start),
									s.Padding(3, 6),
									s.Radius(5),
									s.SingleLine(true),
									a.uiCaption(),
									s.FontWeight(s.Semibold),
									s.TextColor(a.colors.TextSecondary),
								)

								if collapsed {
									seq += len(volCopy.ChapterIDs)
									continue
								}
								m.Column().Style(s.Gap(1), s.Width(s.Fill), s.Padding(0, 0, 0, 10)).Children(func() {
									for _, cid := range volCopy.ChapterIDs {
										idx, ok := chapByID[cid]
										if !ok {
											continue
										}
										seq++
										ch := chs[idx]
										chID := ch.ID
										chTitle := ch.Title
										active := activeChapID == chID
										m.Button(fmt.Sprintf("%d. %s", seq, chTitle)).OnClick(func() {
											a.selectChapter(chID, true)
											a.ActiveView.Set(ViewEditor)
										}).ContextMenu(func(menu *m.Menu) {
											menu.Item("复制章节标题").OnClick(func() {
												a.copyToClipboard(chTitle, "章节标题")
											})
											menu.Separator()
											menu.Item("移动到第 X 章前…").OnClick(func() {
												a.OpenMoveChapterDialog(chID, chTitle, false)
											})
											menu.Item("移动到第 X 章后…").OnClick(func() {
												a.OpenMoveChapterDialog(chID, chTitle, true)
											})
										}).Style(treeItemStyle(active, a.chapterListFontStyle()))
									}
								})
							}
						})
					})
				})
			})
		})
	})
}

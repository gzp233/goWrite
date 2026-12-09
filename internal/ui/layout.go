package ui

import (
	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/store"
	"github.com/gzp233/goWrite/internal/theme"
	"github.com/gzp233/goWrite/internal/updater"
)

// View renders the entire GoWrite layered-cards workspace.
func (a *App) View() {
	ctx := m.Current()
	a.uiCtx.Store(ctx)
	a.syncWindowThemeAndSource()
	a.startupOnce.Do(func() {
		a.StartAutoSaveTimer()
		if status := updater.TakeInstallStatus(); status != "" {
			ctx.Post(func() {
				a.UpdateStatus.Set(status)
				a.toast(status)
			})
		} else if a.Cfg.Updater.AutoCheckOnStartup {
			ctx.Post(func() {
				a.CheckForUpdates(a.Cfg.Updater.AutoDownload)
			})
		}
	})

	m.Shortcut(m.Cmd, m.KeyK, func() {
		a.RunSearch(a.SearchQuery.Peek())
		a.SearchOpen.Set(true)
	})
	m.Shortcut(m.Cmd, m.KeyF, func() {
		if a.ActiveView.Peek() == ViewEditor {
			a.OpenChapterFind()
		}
	})
	m.Shortcut(m.Cmd, m.KeyS, func() {
		a.SaveCurrentChapter("快捷键保存")
	})

	m.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(a.colors.BgBase),
		s.Font(a.UIFontFamily.Get),
		s.FontSize(a.UIFontSize.Get),
	).Children(func() {
		a.topBar()
		m.Row().Style(
			s.Grow(1),
			s.MinHeight(0),
			s.Width(s.Fill),
			s.Padding(theme.CardGap),
			s.Gap(theme.CardGap),
			s.Align(s.Stretch),
		).Children(func() {
			m.Show(func() bool {
				v := a.ActiveView.Get()
				if !a.HasBooks.Get() && !a.Dirty.Get() {
					return false
				}
				return !a.ZenMode.Get() && v != ViewBooks && v != ViewSettings
			}, func() {
				a.activityRail()
			})

			m.Box().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.MinHeight(0),
				s.Height(s.Fill),
			).Children(func() {
				renderCenter := func() {
					m.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
						m.Dynamic(func() {
							switch a.ActiveView.Get() {
							case ViewBooks:
								a.booksView()
							case ViewCharacters:
								a.charactersView()
							case ViewWorld:
								a.worldView()
							case ViewForeshadowing:
								a.foreshadowingView()
							case ViewTimeline:
								a.timelineView()
							case ViewOutline:
								a.outlineView()
							case ViewRules:
								a.rulesView()
							case ViewSettings:
								a.settingsView()
							default:
								if !a.HasBooks.Get() {
									a.booksView()
									return
								}
								a.editorView()
							}
						})
					})
				}

				m.Dynamic(func() {
					v := a.ActiveView.Get()
					hasBooks := a.HasBooks.Get()
					zen := a.ZenMode.Get()
					showSidebar := !zen && v != ViewBooks && v != ViewSettings &&
						(hasBooks || a.Dirty.Get()) && a.SidebarOpen.Get()
					showInspector := hasBooks && !zen && v == ViewEditor

					switch {
					case showSidebar && showInspector:
						m.Split(a.SidebarWidth, func() {
							a.sidebarView()
						}, func() {
							m.Split(a.InspectorWidth, renderCenter, func() {
								a.inspectorView()
							}).Second().
								Gap(theme.CardGap).
								Limits(m.SplitLimits{FirstMin: 360, SecondMin: 260, SecondMax: 560}).
								Reset(340).
								Style(s.Width(s.Fill), s.Height(s.Fill))
						}).
							Gap(theme.CardGap).
							Limits(m.SplitLimits{FirstMin: 180, FirstMax: 420, SecondMin: 520}).
							Reset(256).
							Style(s.Width(s.Fill), s.Height(s.Fill))
					case showSidebar:
						m.Split(a.SidebarWidth, func() {
							a.sidebarView()
						}, renderCenter).
							Gap(theme.CardGap).
							Limits(m.SplitLimits{FirstMin: 180, FirstMax: 420, SecondMin: 420}).
							Reset(256).
							Style(s.Width(s.Fill), s.Height(s.Fill))
					case showInspector:
						m.Split(a.InspectorWidth, renderCenter, func() {
							a.inspectorView()
						}).Second().
							Gap(theme.CardGap).
							Limits(m.SplitLimits{FirstMin: 420, SecondMin: 260, SecondMax: 560}).
							Reset(340).
							Style(s.Width(s.Fill), s.Height(s.Fill))
					default:
						renderCenter()
					}
				})
			})
		})
	})

	a.searchDialog()
	a.historyDialog()
	a.conflictDialog()
	a.moveChapterDialog()
	a.newBookDialog()
	a.editBookDialog()
	a.deleteBookDialog()
	a.unsavedChangesDialog()
	a.updateInstallDialog()
	a.exportDialog()
	a.templateSyncDialog()
	a.characterFormDialog()
	a.worldFormDialog()
	a.foreshadowFormDialog()
}

func (a *App) activityRail() {
	tabs := []struct {
		icon    string
		tooltip string
		kind    ViewKind
	}{
		{"✍", "正文写作", ViewEditor},
		{"👤", "角色档案", ViewCharacters},
		{"🌏", "世界观设定", ViewWorld},
		{"🕸", "伏笔追踪表", ViewForeshadowing},
		{"⏳", "时间线视图", ViewTimeline},
		{"🗂", "卷章大纲", ViewOutline},
		{"📋", "规则管理", ViewRules},
	}

	m.Column().Style(
		s.Width(48),
		s.NoShrink(true),
		s.Height(s.Fill),
		s.Padding(8, 6),
		s.Gap(6),
		s.Align(s.Center),
		s.Background(a.colors.BgCard),
		s.BorderWidth(1),
		s.BorderColor(a.colors.BorderSubtle),
		s.Radius(theme.RadiusCard),
	).Children(func() {
		for _, tab := range tabs {
			t := tab
			m.Button(t.icon).
				Tooltip(t.tooltip).
				OnClick(func() { a.ActiveView.Set(t.kind) }).
				Style(
					s.Width(36),
					s.Height(36),
					s.Padding(0),
					s.Radius(8),
					s.Justify(s.Center),
					s.FontSize(17),
					s.Dynamic(func() s.Attr {
						if a.ActiveView.Get() == t.kind {
							return s.Of(
								s.Background(a.colors.HighlightBg),
								s.BorderWidth(1),
								s.BorderColor(a.colors.AccentPrimary),
								s.TextColor(a.colors.AccentPrimary),
							)
						}
						return s.Of(s.TextColor(a.colors.TextSecondary))
					}),
				)
		}
	})
}

func (a *App) topBar() {
	m.Row().Style(
		s.Width(s.Fill),
		s.Height(50),
		s.NoShrink(true),
		s.Padding(0, 14),
		s.Gap(8),
		s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(a.colors.BorderSubtle),
		s.Background(a.colors.BgBase),
	).Children(func() {
		if a.IconBitmap != nil {
			m.Image(a.IconBitmap).Style(s.Width(22), s.Height(22), s.Radius(5), s.NoShrink(true))
		}
		m.Text("GoWrite").Style(a.uiHeading(), s.TextColor(a.colors.TextPrimary))
		m.Button("📚 小说管理").OnClick(func() { a.ActiveView.Set(ViewBooks) })
		m.Button("☰ 目录").OnClick(func() {
			v := a.ActiveView.Peek()
			if v == ViewBooks || v == ViewSettings {
				a.ActiveView.Set(ViewEditor)
				a.SidebarOpen.Set(true)
				return
			}
			a.SidebarOpen.Update(func(open bool) bool { return !open })
		})

		bookTitles := func() []string {
			var out []string
			for _, b := range a.Books.Get() {
				out = append(out, b.Title)
			}
			return out
		}
		m.Select(a.CurrentBookName, bookTitles).Label("当前小说").Style(s.Width(150)).OnChange(func() {
			a.selectBookByTitle(a.CurrentBookName.Peek())
		})

		m.Button("🔍 搜索 ⌘K").OnClick(func() {
			a.RunSearch(a.SearchQuery.Peek())
			a.SearchOpen.Set(true)
		})

		m.Spacer()

		m.Textf("字数 %d", a.WordCount).Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
		m.Button(a.SyncStatus).OnClick(func() { a.TriggerOSSSync() })
		m.Show(func() bool { return len(a.Conflicts.Get()) > 0 }, func() {
			m.Button("⚠ 冲突副本").OnClick(func() { a.ConflictOpen.Set(true) })
		})

		m.Button("导出").OnClick(func() { a.OpenExport(store.ExportWebNovel) })
		m.Button(func() string {
			if a.ZenMode.Get() {
				return "退出专注"
			}
			return "专注"
		}).OnClick(func() { a.ZenMode.Update(func(v bool) bool { return !v }) })

		m.Button(func() string {
			if a.IsDark.Get() {
				return "☀ 日间暖灰"
			}
			return "🌙 夜间浮卡"
		}).OnClick(func() { a.applyThemeMode(!a.IsDark.Peek()) })

		m.Button("⚙ 系统配置").OnClick(func() { a.ActiveView.Set(ViewSettings) })
	})
}

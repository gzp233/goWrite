package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/editor"
	"github.com/gzp233/goWrite/internal/store"
	"github.com/gzp233/goWrite/internal/theme"
)

func (a *App) dialogPanelStyle(width float32) s.Attr {
	return s.Of(
		s.Width(width),
		s.MaxWidth(s.Percent(92)),
		s.MaxHeight(s.Percent(88)),
		s.Padding(20),
		s.Gap(12),
		s.Radius(theme.RadiusPaper),
		s.Background(a.colors.BgCard),
		s.BorderWidth(1),
		s.BorderColor(a.colors.BorderSubtle),
	)
}

func (a *App) updateInstallDialog() {
	m.Dialog(a.UpdateConfirmOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(560))
		m.Text(func() string {
			if staged := a.ReadyUpdate.Get(); staged != nil {
				return "GoWrite " + staged.Version + " 已下载"
			}
			return "更新已下载"
		}).Style(a.uiHeading())
		m.Text("安装会关闭当前窗口。更新完成后将重新打开 GoWrite。").Style(
			a.uiBody(), s.TextColor(a.colors.TextSecondary),
		)
		m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			m.Button("稍后").OnClick(func() { a.UpdateConfirmOpen.Set(false) })
			m.PrimaryButton("安装并重启").Disabled(a.UpdateBusy.Get).OnClick(a.ConfirmUpdateInstall)
		})
	})
}

func (a *App) searchDialog() {
	m.Dialog(a.SearchOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(780))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			m.Text("全局全文检索").Style(a.uiHeading(), s.Grow(1))
			m.Button("关闭").OnClick(func() { a.SearchOpen.Set(false) })
		})
		m.TextInput(a.SearchQuery).Placeholder("输入中文关键词，如：断铁剑、食指、林渊...").AutoFocus().OnChange(func() {
			a.RunSearch(a.SearchQuery.Peek())
		}).Style(s.Width(s.Fill), a.inputFontStyle())

		m.ScrollView().Style(s.Grow(1), s.MinHeight(340), s.MaxHeight(500), s.Width(s.Fill)).Children(func() {
			m.Dynamic(func() {
				res := a.SearchResults.Get()
				if len(res) == 0 {
					m.Text("未找到匹配内容或等待输入关键词。").Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
					return
				}
				m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
					for _, r := range res {
						item := r
						m.Button("").OnClick(func() {
							a.SearchOpen.Set(false)
							switch item.Kind {
							case store.KindChapter:
								parts := strings.Split(item.DocID, ":")
								a.selectChapter(parts[len(parts)-1], true)
								a.ActiveView.Set(ViewEditor)
							case store.KindCharacter:
								a.ActiveView.Set(ViewCharacters)
							case store.KindWorld:
								a.ActiveView.Set(ViewWorld)
							case store.KindForeshadowing:
								a.ActiveView.Set(ViewForeshadowing)
							}
						}).Style(s.Width(s.Fill), s.Padding(10), s.Background(a.colors.BgBase), s.Radius(6), s.Justify(s.Start)).Children(func() {
							m.Column().Style(s.Gap(3), s.Width(s.Fill)).Children(func() {
								m.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									m.Badge(searchKindToLabel(string(item.Kind)))
									m.Text(item.Title).Style(s.FontWeight(s.Semibold))
								})
								m.Text(item.Snippet).Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
							})
						})
					}
				})
			})
		})
	})
}

func (a *App) historyDialog() {
	m.Dialog(a.HistoryOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(900))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			m.Text(fmt.Sprintf("章节历史副本（仅修改时生成，保留上限 %d 次）", a.Cfg.MaxSnapshots)).Style(a.uiHeading(), s.Grow(1))
			m.Button("关闭").OnClick(func() { a.HistoryOpen.Set(false) })
		})

		m.Row().Style(s.Grow(1), s.MinHeight(420), s.Width(s.Fill), s.Gap(12)).Children(func() {
			m.ScrollView().Style(s.Width(260), s.NoShrink(true), s.MaxHeight(520)).Children(func() {
				m.Dynamic(func() {
					list := a.HistoryList.Get()
					if len(list) == 0 {
						m.Text("当前章节暂无历史副本").Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
						return
					}
					m.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
						for _, snap := range list {
							sn := snap
							m.Button(fmt.Sprintf("%s\n%s", sn.CreatedAt, sn.Reason)).OnClick(func() {
								a.SelectedSnapID.Set(sn.ID)
							}).Style(s.Width(s.Fill), s.Justify(s.Start), s.Padding(8), s.Background(a.colors.BgBase), s.Radius(6))
						}
					})
				})
			})

			m.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Padding(10), s.Background(a.colors.BgBase), s.Radius(6)).Children(func() {
				m.Dynamic(func() {
					sid := a.SelectedSnapID.Get()
					list := a.HistoryList.Get()
					var selected string
					for _, sn := range list {
						if sn.ID == sid {
							selected = sn.Content
							break
						}
					}
					if selected == "" && len(list) > 0 {
						sid = list[0].ID
						selected = list[0].Content
					}
					if selected == "" {
						m.Text("请选择左侧历史副本查看差异").Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
						return
					}
					segs := a.historyDiff(sid, a.Bridge.Markdown(), selected)
					spans := make([]m.Span, 0, len(segs))
					for _, seg := range segs {
						st := s.Attr{}
						switch seg.Op {
						case editor.DiffDelete:
							st = s.Of(s.Background(a.colors.DiffDeleteBg), s.TextColor(a.colors.DiffDeleteFg), s.Strikethrough(true))
						case editor.DiffInsert:
							st = s.Of(s.Background(a.colors.DiffInsertBg), s.TextColor(a.colors.DiffInsertFg))
						}
						spans = append(spans, m.Span{Text: seg.Text, Style: st})
					}
					m.ScrollView().Style(s.Grow(1), s.MaxHeight(460), s.Width(s.Fill)).Children(func() {
						m.RichText(func() { m.Spans(spans) }).Style(a.contentFontStyle(), s.LineHeight(1.6)).Selectable()
					})
					m.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
						m.PrimaryButton("恢复到此副本").OnClick(func() { a.RestoreSnapshot(sid) })
					})
				})
			})
		})
	})
}

func (a *App) conflictDialog() {
	m.Dialog(a.ConflictOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(760))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			m.Text("云端同步冲突副本处理").Style(s.FontWeight(s.Bold), s.FontSize(15), s.Grow(1))
			m.Button("关闭").OnClick(func() { a.ConflictOpen.Set(false) })
		})
		m.Dynamic(func() {
			cs := a.Conflicts.Get()
			if len(cs) == 0 {
				m.Text("当前无未处理的冲突副本。").Style(s.FontSize(13), s.TextColor(a.colors.TextSecondary))
				return
			}
			m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
				for _, c := range cs {
					m.Column().Style(s.Padding(10), s.Background(a.colors.BgBase), s.Radius(6), s.Gap(4)).Children(func() {
						m.Text("原文件：" + c.OriginalPath).Style(s.FontWeight(s.Semibold))
						m.Text("冲突副本："+c.ConflictPath).Style(s.FontSize(12), s.TextColor(a.colors.AccentWarning))
					})
				}
			})
		})
		m.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			m.PrimaryButton("我已确认并手动合并").OnClick(func() {
				a.Conflicts.Set(nil)
				a.SyncStatus.Set("● 云端已同步")
				a.ConflictOpen.Set(false)
			})
		})
	})
}

func (a *App) moveChapterDialog() {
	m.Dialog(a.MoveDialogOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(540))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			m.Text(func() string {
				dir := "前"
				if a.MoveAfter.Get() {
					dir = "后"
				}
				return fmt.Sprintf("移动章节到第 X 章%s", dir)
			}).Style(s.FontWeight(s.Bold), s.FontSize(15), s.Grow(1))
			m.Button("取消").OnClick(func() { a.MoveDialogOpen.Set(false) })
		})

		m.Text(func() string {
			total := 0
			if b := a.currentBook(); b != nil {
				total = len(b.OrderedChapterIDs())
			}
			dir := "前"
			if a.MoveAfter.Get() {
				dir = "后"
			}
			return fmt.Sprintf("当前章节：%s\n请输入目标章节序号 X（有效范围：1 ~ %d），将移动到第 X 章%s：", a.MoveChapterName.Get(), total, dir)
		}).Style(s.FontSize(13), s.TextColor(a.colors.TextSecondary))

		m.TextInput(a.MoveTargetPos).Placeholder("请输入章节序号数字，例如 2").OnSubmit(func() {
			a.ConfirmMoveChapter()
		}).AutoFocus().Style(s.Width(s.Fill), a.inputFontStyle())

		m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			m.Button("取消").OnClick(func() { a.MoveDialogOpen.Set(false) })
			m.PrimaryButton("确认移动").OnClick(func() { a.ConfirmMoveChapter() })
		})
	})
}

func (a *App) newBookDialog() {
	m.Dialog(a.NewBookOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(660))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			m.Text("新建小说").Style(s.FontWeight(s.Bold), s.FontSize(15), s.Grow(1))
			m.Button("取消").OnClick(func() { a.NewBookOpen.Set(false) })
		})
		m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
			m.Text("小说名称").Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
			m.TextInput(a.NewBookTitle).Placeholder("输入小说名称（如：沧澜剑录）").OnSubmit(func() {
				a.CreateNewBook()
			}).AutoFocus().Style(s.Width(s.Fill), a.inputFontStyle())
			m.Text("作品简介").Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
			m.TextInput(a.NewBookDesc).Placeholder("作品简介或核心梗概（可选）").Style(s.Width(s.Fill), a.inputFontStyle())
			m.Text("日更目标（字）").Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
			m.TextInput(a.NewBookGoal).Placeholder("4000").Style(s.Width(160), a.inputFontStyle())
		})
		m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			m.Button("取消").OnClick(func() { a.NewBookOpen.Set(false) })
			m.PrimaryButton("创建小说").OnClick(func() { a.CreateNewBook() })
		})
	})
}

func (a *App) editBookDialog() {
	m.Dialog(a.EditBookOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(660))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			m.Text("编辑小说信息").Style(s.FontWeight(s.Bold), s.FontSize(15), s.Grow(1))
			m.Button("取消").OnClick(func() { a.EditBookOpen.Set(false) })
		})
		m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
			m.Text("小说名称").Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
			m.TextInput(a.EditBookTitle).Style(s.Width(s.Fill), a.inputFontStyle())
			m.Text("作品简介").Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
			m.TextInput(a.EditBookDesc).Style(s.Width(s.Fill), a.inputFontStyle())
			m.Text("日更目标（字）").Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
			m.TextInput(a.EditBookGoal).Style(s.Width(160), a.inputFontStyle())
		})
		m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			m.Button("取消").OnClick(func() { a.EditBookOpen.Set(false) })
			m.PrimaryButton("保存修改").OnClick(func() { a.SaveEditedBook() })
		})
	})
}

func (a *App) deleteBookDialog() {
	m.Dialog(a.DeleteBookOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(600))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			m.Text("删除小说").Style(s.FontWeight(s.Bold), s.FontSize(15), s.TextColor(a.colors.AccentWarning), s.Grow(1))
			m.Button("取消").OnClick(func() { a.DeleteBookOpen.Set(false) })
		})
		m.Text(func() string {
			return fmt.Sprintf("即将删除《%s》，此操作不可撤销。", a.DeleteBookName.Get())
		}).Style(s.FontSize(14), s.FontWeight(s.Semibold))
		m.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(4), s.Background(a.colors.BgBase), s.Radius(6)).Children(func() {
			m.Text("将一并清除：").Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(a.colors.TextSecondary))
			for _, line := range []string{
				"· 全部章节 Markdown 文件与卷章结构（book.yaml）",
				"· 角色档案、世界观设定、伏笔与时间线",
				"· 本章历史副本与全文检索索引中该书的记录",
			} {
				m.Text(line).Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
			}
			m.Text("如需保留，请先改用「归档移除」，稿件会移动到工作区 .trash 目录。").Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
		})
		m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			m.Button("取消").OnClick(func() { a.DeleteBookOpen.Set(false) })
			m.PrimaryButton("确认彻底删除").OnClick(func() { a.DeleteBookPermanently(a.DeleteBookDir.Peek()) })
		})
	})
}

// unsavedChangesDialog lets users resolve unsaved edits before leaving.
func (a *App) unsavedChangesDialog() {
	m.Dialog(a.UnsavedOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(560))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			m.Text("有未保存的修改").Style(s.FontWeight(s.Bold), s.FontSize(15), s.Grow(1))
			m.Button("取消").OnClick(func() { a.ResolveUnsaved("cancel") })
		})
		m.Text(func() string {
			name := "当前章节"
			if ch := a.currentChapter(); ch != nil && ch.Title != "" {
				name = "《" + ch.Title + "》"
			}
			return fmt.Sprintf("%s的正文已修改但尚未保存。切换会丢失这些修改。", name)
		}).Style(s.FontSize(13), s.TextColor(a.colors.TextSecondary))
		m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			m.Button("放弃修改").OnClick(func() { a.ResolveUnsaved("discard") })
			m.Button("另存草稿并继续").OnClick(func() { a.ResolveUnsaved("recover") })
			m.PrimaryButton("保存并继续").OnClick(func() { a.ResolveUnsaved("save") })
		})
	})
}

func (a *App) exportDialog() {
	m.Dialog(a.ExportOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(840))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			m.Text("整书导出").Style(s.FontWeight(s.Bold), s.FontSize(15), s.Grow(1))
			m.Button("纯文本").OnClick(func() { a.OpenExport(store.ExportPlainText) })
			m.Button("Markdown").OnClick(func() { a.OpenExport(store.ExportMarkdown) })
			m.Button("标准网文排版").OnClick(func() { a.OpenExport(store.ExportWebNovel) })
			m.Button("关闭").OnClick(func() { a.ExportOpen.Set(false) })
		})
		m.ScrollView().Style(s.Grow(1), s.MinHeight(360), s.MaxHeight(520), s.Width(s.Fill), s.Padding(10), s.Background(a.colors.BgBase), s.Radius(6)).Children(func() {
			m.Text(a.ExportPreview).Style(a.contentFontStyle(), s.LineHeight(1.65)).Selectable()
		})
		m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			m.Button("导出为 .md 文件").OnClick(func() { a.SaveExportToFile(store.ExportMarkdown) })
			m.PrimaryButton("导出标准网文 .txt").OnClick(func() { a.SaveExportToFile(store.ExportWebNovel) })
		})
	})
}

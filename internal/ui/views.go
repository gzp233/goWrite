package ui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/model"
	"github.com/gzp233/goWrite/internal/theme"
)

func (a *App) standaloneShell(title, subtitle string, action func(), body func()) {
	m.Column().Style(
		s.Grow(1),
		s.MinHeight(0),
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(a.colors.BgCard),
		s.BorderWidth(1),
		s.BorderColor(a.colors.BorderSubtle),
		s.Radius(theme.RadiusPaper),
	).Children(func() {
		m.Row().Style(
			s.Width(s.Fill),
			s.Padding(16, 22),
			s.Align(s.Center),
			s.Gap(10),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(a.colors.BorderSubtle),
		).Children(func() {
			m.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				m.Text(title).Style(a.uiTitle())
				m.Text(subtitle).Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
			})
			if action != nil {
				action()
			}
		})
		m.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(20, 22)).Children(func() {
			m.Column().Style(s.Width(s.Fill), s.MaxWidth(960), s.MarginX(s.AutoMargin), s.Gap(12)).Children(body)
		})
	})
}

func (a *App) masterDetailShell(title, subtitle string, action, listPane, detailPane func()) {
	m.Column().Style(
		s.Grow(1),
		s.MinHeight(0),
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(a.colors.BgCard),
		s.BorderWidth(1),
		s.BorderColor(a.colors.BorderSubtle),
		s.Radius(theme.RadiusPaper),
	).Children(func() {
		m.Row().Style(
			s.Width(s.Fill),
			s.Padding(16, 22),
			s.Align(s.Center),
			s.Gap(10),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(a.colors.BorderSubtle),
		).Children(func() {
			m.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				m.Text(title).Style(a.uiTitle())
				m.Text(subtitle).Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
			})
			if action != nil {
				action()
			}
		})
		m.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(14, 18)).Children(func() {
			m.Split(a.DetailSplitWidth, func() {
				m.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Padding(0, 8, 0, 0)).Children(listPane)
			}, func() {
				m.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Padding(0, 0, 0, 12)).Children(detailPane)
			}).
				Gap(theme.CardGap).
				Limits(m.SplitLimits{FirstMin: 220, FirstMax: 420, SecondMin: 340}).
				Reset(300).
				Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	})
}

// booksView implements Novel Management with existing novels at the top and a modal trigger.
func (a *App) booksView() {
	a.standaloneShell(
		"小说管理",
		"管理本地工作区内的所有小说项目，支持新建小说、修改作品信息、新增分卷、安全归档与彻底删除",
		func() {
			m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				m.Button("← 返回写作").OnClick(func() { a.ActiveView.Set(ViewEditor) })
				m.PrimaryButton("＋ 新建小说").OnClick(func() { a.NewBookOpen.Set(true) })
			})
		},
		func() {
			m.Show(func() bool { return !a.HasBooks.Get() }, func() {
				m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase), s.Gap(8)).Children(func() {
					m.Text("工作区还没有小说").Style(a.uiHeading())
					m.Text("点击右上角「＋ 新建小说」开始创作。也可以把已有的 Markdown 书目录放进工作区，重启后会自动识别。").Style(
						a.uiBody(), s.TextColor(a.colors.TextSecondary),
					)
				})
			})
			m.Dynamic(func() {
				curDir := a.CurrentBookDir.Get()
				m.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
					for _, book := range a.Books.Get() {
						bRef := book
						isCur := bRef.DirName == curDir
						stats := a.bookStat(bRef.DirName)
						totalWords := stats.TotalWords
						chapterCount := stats.Chapters
						m.Column().Style(
							a.cardStyle(),
							s.Background(a.colors.BgBase),
							s.When(isCur, s.BorderColor(a.colors.AccentPrimary)),
						).Children(func() {
							m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								m.Text(bRef.Title).Style(a.uiHeading(), s.Grow(1)).Selectable()
								if isCur {
									m.Badge("当前打开")
								}
								m.Badge(fmt.Sprintf("%d 卷 · %d 章", len(bRef.Volumes), chapterCount))
							})
							if bRef.Description != "" {
								m.Text(bRef.Description).Style(a.uiBody(), s.TextColor(a.colors.TextSecondary)).Selectable()
							}
							m.Text(fmt.Sprintf("总字数：%d 字 · 日更目标：%d 字 · 目录：%s", totalWords, bRef.DailyGoal, bRef.DirName)).Style(
								a.uiCaption(), s.TextColor(a.colors.TextSecondary),
							).Selectable()
							if isCur {
								m.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
									m.TextInput(a.NewVolumeInput).Placeholder("新分卷名称（如：第二卷：北境风云）").Style(s.Grow(1), a.inputFontStyle())
									m.Button("＋ 新增分卷").OnClick(func() { a.AddVolumeToCurrentBook(a.NewVolumeInput.Peek()) })
								})
							}
							m.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
								m.Button("编辑信息").OnClick(func() { a.OpenEditBookDialog(bRef) })
								m.Button("归档移除").OnClick(func() { a.ArchiveBookByDir(bRef.DirName) })
								m.Button("删除").OnClick(func() { a.OpenDeleteBookDialog(bRef) }).Style(
									s.TextColor(a.colors.AccentWarning),
								)
								if !isCur {
									m.PrimaryButton("打开写作").OnClick(func() {
										a.OpenBook(bRef.DirName)
										a.ActiveView.Set(ViewEditor)
									})
								} else {
									m.PrimaryButton("继续写作").OnClick(func() { a.ActiveView.Set(ViewEditor) })
								}
							})
						})
					}
				})
			})
		},
	)
}

func (a *App) selectOutlineChapter(id string) {
	a.SelectedOutlineChapterID.Set(id)
	a.OutlineEditingSummary.Set(false)
	for _, ch := range a.Chapters.Peek() {
		if ch.ID == id {
			a.OutlineSummaryDraft.Set(ch.Summary)
			return
		}
	}
	a.OutlineSummaryDraft.Set("")
}

func (a *App) SaveOutlineChapterSummary() {
	book := a.currentBook()
	id := a.SelectedOutlineChapterID.Peek()
	if book == nil || id == "" {
		return
	}
	var target *model.Chapter
	for _, ch := range a.Chapters.Peek() {
		if ch.ID == id {
			target = ch
			break
		}
	}
	if target == nil {
		return
	}
	summary := strings.TrimSpace(a.OutlineSummaryDraft.Peek())
	target.Summary = summary
	if err := a.Repo.SaveChapter(book.DirName, target); err != nil {
		a.toast("保存章节大纲失败: " + err.Error())
		return
	}
	if a.ActiveChapterID.Peek() == target.ID {
		a.ChapterSummary.Set(summary)
		a.editorRevision = target.DiskRevision
	}
	a.Chapters.Set(slices.Clone(a.Chapters.Peek()))
	a.reindexBook(book.DirName)
	a.OutlineEditingSummary.Set(false)
	a.toast("已保存「" + target.Title + "」的大纲摘要")
}

func (a *App) outlineView() {
	a.masterDetailShell(
		"卷章大纲与顺序编排",
		"左侧按分卷树状浏览章节，右侧展示 Markdown 格式化大纲详情；在「卷章目录」右键可调整章节顺序",
		func() {
			m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				m.Button("全部展开").OnClick(func() { a.setAllVolumesCollapsed(false) })
				m.Button("全部折叠").OnClick(func() { a.setAllVolumesCollapsed(true) })
				m.Button("＋ 新建章节").OnClick(func() { a.AddNewChapter() })
			})
		},
		func() {
			m.Dynamic(func() {
				book := a.currentBook()
				if book == nil {
					return
				}
				chapByID := make(map[string]*model.Chapter, len(a.Chapters.Get()))
				for _, ch := range a.Chapters.Get() {
					chapByID[ch.ID] = ch
				}
				selID := a.SelectedOutlineChapterID.Get()
				if selID == "" {
					selID = a.ActiveChapterID.Get()
				}

				m.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
					seq := 0
					for _, vol := range book.Volumes {
						volCopy := vol
						collapsed := a.isVolumeCollapsed(volCopy.ID)
						arrow := "▾"
						if collapsed {
							arrow = "▸"
						}
						m.Button(fmt.Sprintf("%s %s（%d 章）", arrow, volCopy.Name, len(volCopy.ChapterIDs))).OnClick(func() {
							a.toggleVolumeCollapsed(volCopy.ID)
						}).Style(
							s.Width(s.Fill),
							s.Justify(s.Start),
							s.Padding(6, 8),
							s.Radius(6),
							s.SingleLine(true),
							s.Background(a.colors.BgBase),
							a.uiCaption(),
							s.FontWeight(s.Bold),
						)
						if collapsed {
							seq += len(volCopy.ChapterIDs)
							continue
						}
						m.Column().Style(s.Gap(3), s.Width(s.Fill), s.Padding(0, 0, 4, 12)).Children(func() {
							for _, cid := range volCopy.ChapterIDs {
								ch := chapByID[cid]
								if ch == nil {
									continue
								}
								seq++
								chRef := ch
								active := chRef.ID == selID
								m.Button("").OnClick(func() {
									a.selectOutlineChapter(chRef.ID)
								}).Style(
									s.Width(s.Fill),
									s.Justify(s.Start),
									s.Padding(7, 10),
									s.Radius(6),
									s.Overflow(s.Clip),
									s.Background(a.colors.BgBase),
									s.BorderWidth(1),
									s.BorderColor(a.colors.BorderSubtle),
									s.When(active, s.BorderColor(a.colors.AccentPrimary), s.Background(a.colors.HighlightBg)),
								).Children(func() {
									m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
										m.Text(fmt.Sprintf("%d. %s", seq, chRef.Title)).Style(
											a.contentFontStyle(), s.FontWeight(s.Semibold), s.Grow(1), s.MinWidth(0), s.SingleLine(true),
										)
									})
								})
							}
						})
					}
				})
			})
		},
		func() {
			m.Dynamic(func() {
				selID := a.SelectedOutlineChapterID.Get()
				if selID == "" {
					selID = a.ActiveChapterID.Get()
				}
				var chRef *model.Chapter
				for _, ch := range a.Chapters.Get() {
					if ch.ID == selID {
						chRef = ch
						break
					}
				}
				if chRef == nil {
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
						m.Text("请在左侧分卷树中选择一个章节查看大纲详情。").Style(a.uiBody(), s.TextColor(a.colors.TextSecondary))
					})
					return
				}

				charNameByID := make(map[string]string, len(a.Characters.Get()))
				for _, c := range a.Characters.Get() {
					charNameByID[c.ID] = c.Name
				}

				m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
					// Chapter title row with right-aligned Edit button immediately to the right of title
					m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						m.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text(fmt.Sprintf("%s · %s", a.chapterDisplayNum(chRef.ID), chRef.Title)).Style(a.uiTitle(), s.MinWidth(0)).Selectable()
							m.Badge(chapterStatusToLabel(string(chRef.Status))).Style(s.NoShrink(true))
						})
						m.Row().Style(s.Gap(6), s.NoShrink(true), s.Align(s.Center)).Children(func() {
							m.Button("复制大纲").OnClick(func() {
								a.copyToClipboard(fmt.Sprintf("%s %s\n\n%s", a.chapterDisplayNum(chRef.ID), chRef.Title, chRef.Summary), "章节大纲")
							}).Style(a.uiSmall())
							m.Button(func() string {
								if a.OutlineEditingSummary.Get() {
									return "取消编辑"
								}
								return "编辑大纲"
							}).OnClick(func() {
								if !a.OutlineEditingSummary.Peek() {
									a.OutlineSummaryDraft.Set(chRef.Summary)
									a.OutlineEditingSummary.Set(true)
								} else {
									a.OutlineEditingSummary.Set(false)
								}
							}).Style(a.uiSmall())
							m.PrimaryButton("编辑正文 →").OnClick(func() {
								a.selectChapter(chRef.ID, true)
								a.ActiveView.Set(ViewEditor)
							})
						})
					})

					m.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
						m.Badge(fmt.Sprintf("字数 %d", chRef.WordCount))
						if chRef.TimelineAnchor != "" {
							m.Badge("时间锚点：" + chRef.TimelineAnchor)
						}
						for _, cid := range chRef.Characters {
							if name := charNameByID[cid]; name != "" {
								m.Badge("角色：" + name)
							}
						}
					})

					m.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle)).Children(func() {
						m.Text("本章大纲 / 剧情摘要").Style(a.uiCaption(), s.FontWeight(s.Bold), s.TextColor(a.colors.TextSecondary))
						if a.OutlineEditingSummary.Get() {
							m.TextArea(a.OutlineSummaryDraft).
								Placeholder("输入本章大纲与剧情要点（支持 Markdown）...").
								Lines(4, 100).
								Style(s.Width(s.Fill), s.MinHeight(120), a.inputFontStyle())
							m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
								m.PrimaryButton("保存大纲").OnClick(func() { a.SaveOutlineChapterSummary() })
							})
						} else {
							a.markdownViewer(func() string { return chRef.Summary }, "本章暂无大纲摘要，可点击右上角「编辑大纲」填写，或在正文页使用「✨ 生成摘要与状态」。")
						}
					})
				})
			})
		},
	)
}

// settingsView is the dedicated in-app configuration page persisted to OS user config dir.
func (a *App) settingsView() {
	settingRow := func(label string, control func()) {
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			m.Text(label).Style(s.Width(170), s.NoShrink(true), a.uiBody())
			control()
		})
	}

	a.standaloneShell(
		"系统配置",
		"配置自动保存至用户配置目录（不写入 Git 仓库或云同步小说目录），启动时自动读取",
		func() {
			m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				m.Button("← 返回写作").OnClick(func() { a.ActiveView.Set(ViewEditor) })
				m.PrimaryButton("保存配置").OnClick(func() { a.SaveAppConfig() })
			})
		},
		func() {
			// Section 1: Workspace & Save Behavior
			m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
				m.Text("工作区与保存策略").Style(a.uiHeading())
				settingRow("本地工作区目录", func() {
					m.TextInput(a.SettingWorkspace).Style(s.Grow(1), a.inputFontStyle())
				})
				settingRow("章节保存模式", func() {
					m.Select(a.SettingSaveMode, saveModeOptions()).Label("章节保存模式").Style(s.Grow(1))
				})
				settingRow("定时保存间隔（秒）", func() {
					m.TextInput(a.SettingIntervalSec).Placeholder("5 - 3600").Style(s.Width(120), a.inputFontStyle())
				})
				settingRow("单章历史副本上限", func() {
					m.TextInput(a.SettingMaxSnaps).Placeholder("默认 10").Style(s.Width(120), a.inputFontStyle())
				})
				settingRow("界面外观主题", func() {
					m.Select(a.SettingThemeMode, themeModeOptions()).Label("界面外观主题").Style(s.Width(200))
				})
				settingRow("菜单界面字体", func() {
					m.Select(a.SettingUIFont, fontOptions()).Label("菜单界面字体").Style(s.Width(220))
				})
				settingRow("菜单界面字号", func() {
					m.Select(a.SettingUIFontSize, uiFontSizeOptions()).Label("菜单界面字号").Style(s.Width(140))
				})
			})

			// Section 2: AI Providers
			m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
				m.Text("AI 引擎配置").Style(a.uiHeading())
				settingRow("默认 AI 引擎", func() {
					m.Select(a.SettingAIProvider, providerOptions()).Label("默认 AI 引擎").Style(s.Width(200))
				})
				settingRow("DeepSeek 接口地址", func() {
					m.TextInput(a.SettingDSBaseURL).Placeholder("https://api.deepseek.com").Style(s.Grow(1), a.inputFontStyle())
				})
				settingRow("DeepSeek API Key", func() {
					m.TextInput(a.SettingDSAPIKey).Password(true).Placeholder("请输入 DeepSeek API Key").Style(s.Grow(1), a.inputFontStyle())
				})
				settingRow("DeepSeek 模型名称", func() {
					m.TextInput(a.SettingDSModel).Placeholder("deepseek-chat").Style(s.Grow(1), a.inputFontStyle())
				})
				settingRow("Agy CLI 程序路径", func() {
					m.TextInput(a.SettingAgyBinary).Placeholder("/Users/.../.local/bin/agy").Style(s.Grow(1), a.inputFontStyle())
				})
				settingRow("Agy CLI 附加参数", func() {
					m.TextInput(a.SettingAgyExtraArgs).Placeholder("--model gemini-4-carbon-medium --print-timeout 120s").Style(s.Grow(1), a.inputFontStyle())
				})
			})

			// Section 3: OSS / S3 / R2 Cloud Sync
			m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
				m.Text("云端增量同步（OSS / S3 / R2）").Style(a.uiHeading())
				settingRow("服务端点 (Endpoint)", func() {
					m.TextInput(a.SettingOSSEndpoint).Placeholder("域名或 HTTPS 地址").Style(s.Grow(1), a.inputFontStyle())
				})
				settingRow("存储桶 (Bucket)", func() {
					m.TextInput(a.SettingOSSBucket).Style(s.Grow(1), a.inputFontStyle())
				})
				settingRow("工作区前缀", func() {
					m.TextInput(a.SettingOSSPrefix).Placeholder("同一工作区的设备填写相同前缀").Style(s.Grow(1), a.inputFontStyle())
				})
				settingRow("区域 (Region)", func() {
					m.TextInput(a.SettingOSSRegion).Placeholder("auto 或 ap-guangzhou").Style(s.Grow(1), a.inputFontStyle())
				})
				settingRow("AccessKey ID", func() {
					m.TextInput(a.SettingOSSAK).Style(s.Grow(1), a.inputFontStyle())
				})
				settingRow("AccessKey Secret", func() {
					m.TextInput(a.SettingOSSSK).Password(true).Style(s.Grow(1), a.inputFontStyle())
				})
			})

			// Section 4: Updater
			m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
				m.Text("软件检查与自动更新（GitHub Releases）").Style(a.uiHeading())
				settingRow("GitHub 仓库", func() {
					m.TextInput(a.SettingUpdateRepo).Placeholder("gzp233/goWrite").Style(s.Grow(1), a.inputFontStyle())
				})
				m.Checkbox(a.SettingAutoUpdate, "启动时自动检查 GitHub Releases 更新")
				m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					m.Text(a.UpdateStatus).Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary), s.Grow(1)).Selectable()
					m.Button("检查更新").Disabled(a.UpdateBusy.Get).OnClick(func() { a.CheckForUpdates(false) })
					m.Show(func() bool { return a.LatestRelease.Get() != nil }, func() {
						m.PrimaryButton(func() string {
							if staged, release := a.ReadyUpdate.Get(), a.LatestRelease.Get(); staged != nil && release != nil && staged.Version == release.Version {
								return "安装更新"
							}
							return "下载更新"
						}).Disabled(a.UpdateBusy.Get).OnClick(func() { a.DownloadUpdate(a.LatestRelease.Peek()) })
					})
				})
				m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					m.Text("导出脱敏配置模板（不含 API Key 与存储密钥）").Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary), s.Grow(1))
					m.Button("导出配置模板").OnClick(func() { a.ExportConfigTemplate() })
				})
				m.Text("当前配置文件存储位置："+a.CfgPath).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary)).Selectable()
			})
		},
	)
}

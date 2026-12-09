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
		s.Background(a.colors.BgCard),
		s.BorderWidth(1),
		s.BorderColor(a.colors.BorderSubtle),
		s.Radius(theme.RadiusPaper),
	).Children(func() {
		m.Row().Style(
			s.Width(s.Fill),
			s.Padding(16, 22),
			s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(a.colors.BorderSubtle),
		).Children(func() {
			m.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				m.Text(title).Style(s.FontSize(18), s.FontWeight(s.Bold))
				m.Text(subtitle).Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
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
			// Empty workspace: deleting the last novel leaves this state instead
			// of resurrecting the bundled sample book.
			m.Show(func() bool { return !a.HasBooks.Get() }, func() {
				m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase), s.Gap(8)).Children(func() {
					m.Text("工作区还没有小说").Style(s.FontWeight(s.Bold), s.FontSize(15))
					m.Text("点击右上角「＋ 新建小说」开始创作。也可以把已有的 Markdown 书目录放进工作区，重启后会自动识别。").Style(
						s.FontSize(13), s.TextColor(a.colors.TextSecondary),
					)
				})
			})
			// Existing novels list shown directly at the top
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
								m.Text(bRef.Title).Style(s.FontWeight(s.Bold), s.FontSize(16), s.Grow(1))
								if isCur {
									m.Badge("当前打开")
								}
								m.Badge(fmt.Sprintf("%d 卷 · %d 章", len(bRef.Volumes), chapterCount))
							})
							if bRef.Description != "" {
								m.Text(bRef.Description).Style(s.FontSize(13), s.TextColor(a.colors.TextSecondary))
							}
							m.Text(fmt.Sprintf("总字数：%d 字 · 日更目标：%d 字 · 目录：%s", totalWords, bRef.DailyGoal, bRef.DirName)).Style(
								s.FontSize(12), s.TextColor(a.colors.TextSecondary),
							)
							if isCur {
								m.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
									m.TextInput(a.NewVolumeInput).Placeholder("新分卷名称（如：第二卷：北境风云）").Style(s.Grow(1))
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

func (a *App) charactersView() {
	a.standaloneShell(
		"角色档案与按章状态日志",
		"回头修改早期章节时，系统仅读取当前章节及之前的状态节点，避免未来剧情剧透误报",
		func() {
			m.Button("＋ 新增角色").OnClick(func() {
				book := a.currentBook()
				ch := a.currentChapter()
				if book == nil {
					return
				}
				chars := slices.Clone(a.Characters.Peek())
				id := "char_" + shortID()
				seq := len(book.OrderedChapterIDs())
				chID := ""
				if ch != nil {
					chID = ch.ID
				}
				c := &model.Character{
					ID:           id,
					FileName:     id + ".md",
					Name:         fmt.Sprintf("新角色 %d", len(chars)+1),
					Tags:         []string{"配角"},
					Realm:        "待定",
					CurrentState: "初登场",
					StateLog:     []model.StateLogEntry{{ChapterID: chID, ChapterSeq: seq, Label: "首次出场状态"}},
				}
				_ = a.Repo.SaveCharacter(book.DirName, c)
				chars = append(chars, c)
				a.Characters.Set(chars)
				a.toast("已创建角色 " + c.Name)
			})
		},
		func() {
			m.Dynamic(func() {
				book := a.currentBook()
				ch := a.currentChapter()
				order := map[string]int{}
				curOrd := 0
				if book != nil && ch != nil {
					order = book.ChapterOrderMap()
					curOrd = order[ch.ID]
				}
				m.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
					for _, char := range a.Characters.Get() {
						charRef := char
						newState := m.NewSignal("")
						m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
							m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
								m.Text(fmt.Sprintf("%s（%s）", charRef.Name, charRef.ID)).Style(s.FontWeight(s.Bold), s.FontSize(15), s.Grow(1))
								m.Badge(charRef.Realm)
							})
							if len(charRef.Weapons) > 0 {
								m.Text("随身器物："+strings.Join(charRef.Weapons, "、")).Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
							}
							for _, st := range charRef.StateLog {
								isFuture := curOrd > 0 && order[st.ChapterID] > curOrd
								suffix := ""
								if isFuture {
									suffix = "（当前章节之后，已自动屏蔽）"
								}
								m.Text(fmt.Sprintf("• %s：%s%s", a.chapterDisplayNum(st.ChapterID), st.Label, suffix)).Style(
									s.FontSize(13),
									s.When(isFuture, s.TextColor(a.colors.TextSecondary)),
								)
							}
							m.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
								m.TextInput(newState).Placeholder("记录当前章节的新状态...").Style(s.Grow(1))
								m.Button("＋ 追加状态记录").OnClick(func() {
									lbl := strings.TrimSpace(newState.Peek())
									if lbl == "" || book == nil || ch == nil {
										return
									}
									charRef.StateLog = append(charRef.StateLog, model.StateLogEntry{
										ChapterID:  ch.ID,
										ChapterSeq: order[ch.ID],
										Label:      lbl,
									})
									charRef.CurrentState = lbl
									_ = a.Repo.SaveCharacter(book.DirName, charRef)
									a.Characters.Set(slices.Clone(a.Characters.Peek()))
									newState.Set("")
									a.toast("已更新角色「" + charRef.Name + "」的状态记录")
								})
							})
						})
					}
				})
			})
		},
	)
}

func (a *App) worldView() {
	a.standaloneShell(
		"世界观与体系设定",
		"支持在提问时通过 @设定名 显式注入上下文",
		func() {
			m.Button("＋ 新增词条").OnClick(func() {
				book := a.currentBook()
				if book == nil {
					return
				}
				list := slices.Clone(a.WorldEntries.Peek())
				id := "world_" + shortID()
				w := &model.WorldEntry{
					ID:       id,
					FileName: id + ".md",
					Category: "补充设定",
					Title:    fmt.Sprintf("新设定词条 %d", len(list)+1),
					Content:  "请补充具体世界观规则与边界。",
				}
				_ = a.Repo.SaveWorldEntry(book.DirName, w)
				list = append(list, w)
				a.WorldEntries.Set(list)
			})
		},
		func() {
			m.Dynamic(func() {
				m.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
					for _, w := range a.WorldEntries.Get() {
						m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
							m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
								m.Text(w.Title).Style(s.FontWeight(s.Bold), s.FontSize(15), s.Grow(1))
								m.Badge(w.Category)
							})
							m.Text(w.Content).Style(s.FontSize(13), s.TextColor(a.colors.TextSecondary))
						})
					}
				})
			})
		},
	)
}

func (a *App) foreshadowingView() {
	a.standaloneShell(
		"伏笔追踪表",
		"追踪已埋下、推进中、已回收与已废弃的剧情伏笔，未回收规则会自动注入校验上下文",
		func() {
			m.Row().Style(s.Gap(8)).Children(func() {
				m.Select(a.FSFilter, foreshadowFilterOptions()).Label("状态筛选")
				m.Button("＋ 新增伏笔").OnClick(func() {
					book := a.currentBook()
					ch := a.currentChapter()
					if book == nil {
						return
					}
					list := slices.Clone(a.Foreshadows.Peek())
					chID := "ch_001"
					if ch != nil {
						chID = ch.ID
					}
					id := "fs_" + shortID()
					list = append(list, model.Foreshadowing{
						ID:              id,
						Title:           "新埋设伏笔 " + id,
						Status:          model.ForeshadowPlanted,
						PlantedChapter:  chID,
						RelatedChapters: []string{chID},
						Rule:            "待补充伏笔硬性规则",
					})
					_ = a.Repo.SaveForeshadowing(book.DirName, list)
					a.Foreshadows.Set(list)
				})
			})
		},
		func() {
			m.Dynamic(func() {
				filterCode := labelToForeshadowStatus(a.FSFilter.Get())
				book := a.currentBook()
				m.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
					for i, fs := range a.Foreshadows.Get() {
						if filterCode != "all" && string(fs.Status) != filterCode {
							continue
						}
						idx := i
						statusSig := m.NewSignal(foreshadowStatusToLabel(string(fs.Status)))
						m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
							m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								m.Text(fmt.Sprintf("%s · %s", fs.ID, fs.Title)).Style(s.FontWeight(s.Bold), s.Grow(1))
								m.Select(statusSig, foreshadowStatusOptions()).Label("状态").OnChange(func() {
									if book == nil {
										return
									}
									list := slices.Clone(a.Foreshadows.Peek())
									list[idx].Status = model.ForeshadowingStatus(labelToForeshadowStatus(statusSig.Peek()))
									_ = a.Repo.SaveForeshadowing(book.DirName, list)
									a.Foreshadows.Set(list)
								})
							})
							relatedLabels := make([]string, len(fs.RelatedChapters))
							for ri, rid := range fs.RelatedChapters {
								relatedLabels[ri] = a.chapterDisplayNum(rid)
							}
							m.Text("规则：" + fs.Rule).Style(s.FontSize(13))
							m.Text(fmt.Sprintf("埋设章节：%s · 关联章节：%s", a.chapterDisplayNum(fs.PlantedChapter), strings.Join(relatedLabels, "、"))).Style(s.FontSize(11), s.TextColor(a.colors.TextSecondary))
						})
					}
				})
			})
		},
	)
}

func (a *App) timelineView() {
	a.standaloneShell(
		"时间线事件表",
		"按时间锚点串联关键剧情事件，点击即可跳转对应章节正文",
		func() {
			m.Button("＋ 新增时间节点").OnClick(func() {
				book := a.currentBook()
				ch := a.currentChapter()
				if book == nil || ch == nil {
					return
				}
				list := slices.Clone(a.Timeline.Peek())
				list = append(list, model.TimelineEvent{
					ID:        fmt.Sprintf("tl_%d", len(list)+1),
					Anchor:    ch.TimelineAnchor,
					Event:     ch.Title + " 关键节点",
					ChapterID: ch.ID,
				})
				_ = a.Repo.SaveTimeline(book.DirName, list)
				a.Timeline.Set(list)
			})
		},
		func() {
			m.Dynamic(func() {
				m.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
					for _, ev := range a.Timeline.Get() {
						evCopy := ev
						m.Row().Style(a.cardStyle(), s.Background(a.colors.BgBase), s.Align(s.Center)).Children(func() {
							m.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
								m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
									m.Badge(evCopy.Anchor)
									m.Text(evCopy.Event).Style(s.FontWeight(s.Semibold))
								})
								m.Text("关联章节："+a.chapterDisplayNum(evCopy.ChapterID)).Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
							})
							m.Button("跳转正文 →").OnClick(func() {
								a.selectChapter(evCopy.ChapterID, true)
								a.ActiveView.Set(ViewEditor)
							})
						})
					}
				})
			})
		},
	)
}

func (a *App) outlineView() {
	a.standaloneShell(
		"卷章大纲与顺序编排",
		"在左侧卷章目录右键章节可移动位置，调序不会改写章节稳定编号与文件名",
		nil,
		func() {
			m.Dynamic(func() {
				book := a.currentBook()
				if book == nil {
					return
				}
				chapByID := make(map[string]*model.Chapter)
				for _, ch := range a.Chapters.Get() {
					chapByID[ch.ID] = ch
				}
				m.Column().Style(s.Gap(14), s.Width(s.Fill)).Children(func() {
					seq := 0
					for _, vol := range book.Volumes {
						volCopy := vol
						m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
							m.Text(fmt.Sprintf("%s（%d 章）", volCopy.Name, len(volCopy.ChapterIDs))).Style(s.FontWeight(s.Bold), s.FontSize(15))
							for _, cid := range volCopy.ChapterIDs {
								ch := chapByID[cid]
								if ch == nil {
									continue
								}
								seq++
								chRef := ch
								m.Row().Style(
									s.Width(s.Fill),
									s.Padding(10, 12),
									s.Radius(6),
									s.Background(a.colors.BgCard),
									s.BorderWidth(1),
									s.BorderColor(a.colors.BorderSubtle),
									s.Align(s.Center),
									s.Gap(8),
								).Children(func() {
									m.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
										m.Text(fmt.Sprintf("%d. %s · %s", seq, chRef.Title, chapterStatusToLabel(string(chRef.Status)))).Style(s.FontWeight(s.Semibold))
										m.Text(chRef.Summary).Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary))
									})
									m.Button("编辑").OnClick(func() {
										a.selectChapter(chRef.ID, true)
										a.ActiveView.Set(ViewEditor)
									})
								})
							}
						})
					}
				})
			})
		},
	)
}

// settingsView is the dedicated in-app configuration page persisted to OS user config dir.
func (a *App) settingsView() {
	settingRow := func(label string, control func()) {
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			m.Text(label).Style(s.Width(170), s.NoShrink(true), s.FontSize(13))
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
				m.Text("工作区与保存策略").Style(s.FontWeight(s.Bold), s.FontSize(15))
				settingRow("本地工作区目录", func() {
					m.TextInput(a.SettingWorkspace).Style(s.Grow(1))
				})
				settingRow("章节保存模式", func() {
					m.Select(a.SettingSaveMode, saveModeOptions()).Label("章节保存模式").Style(s.Grow(1))
				})
				settingRow("定时保存间隔（秒）", func() {
					m.TextInput(a.SettingIntervalSec).Placeholder("5 - 3600").Style(s.Width(120))
				})
				settingRow("单章历史副本上限", func() {
					m.TextInput(a.SettingMaxSnaps).Placeholder("默认 10").Style(s.Width(120))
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
				m.Text("AI 引擎配置").Style(s.FontWeight(s.Bold), s.FontSize(15))
				settingRow("默认 AI 引擎", func() {
					m.Select(a.SettingAIProvider, providerOptions()).Label("默认 AI 引擎").Style(s.Width(200))
				})
				settingRow("DeepSeek 接口地址", func() {
					m.TextInput(a.SettingDSBaseURL).Placeholder("https://api.deepseek.com").Style(s.Grow(1))
				})
				settingRow("DeepSeek API Key", func() {
					m.TextInput(a.SettingDSAPIKey).Password(true).Placeholder("请输入 DeepSeek API Key").Style(s.Grow(1))
				})
				settingRow("DeepSeek 模型名称", func() {
					m.TextInput(a.SettingDSModel).Placeholder("deepseek-chat").Style(s.Grow(1))
				})
				settingRow("Agy CLI 程序路径", func() {
					m.TextInput(a.SettingAgyBinary).Placeholder("/Users/.../.local/bin/agy").Style(s.Grow(1))
				})
				settingRow("Agy CLI 附加参数", func() {
					m.TextInput(a.SettingAgyExtraArgs).Placeholder("--model gemini-4-carbon-medium --print-timeout 120s").Style(s.Grow(1))
				})
			})

			// Section 3: OSS / S3 / R2 Cloud Sync
			m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
				m.Text("云端增量同步（OSS / S3 / R2）").Style(s.FontWeight(s.Bold), s.FontSize(15))
				settingRow("服务端点 (Endpoint)", func() {
					m.TextInput(a.SettingOSSEndpoint).Placeholder("域名或 HTTPS 地址").Style(s.Grow(1))
				})
				settingRow("存储桶 (Bucket)", func() {
					m.TextInput(a.SettingOSSBucket).Style(s.Grow(1))
				})
				settingRow("工作区前缀", func() {
					m.TextInput(a.SettingOSSPrefix).Placeholder("同一工作区的设备填写相同前缀").Style(s.Grow(1))
				})
				settingRow("区域 (Region)", func() {
					m.TextInput(a.SettingOSSRegion).Placeholder("auto 或 ap-guangzhou").Style(s.Grow(1))
				})
				settingRow("AccessKey ID", func() {
					m.TextInput(a.SettingOSSAK).Style(s.Grow(1))
				})
				settingRow("AccessKey Secret", func() {
					m.TextInput(a.SettingOSSSK).Password(true).Style(s.Grow(1))
				})
			})

			// Section 4: Updater
			m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
				m.Text("软件检查与自动更新（GitHub Releases）").Style(s.FontWeight(s.Bold), s.FontSize(15))
				settingRow("GitHub 仓库", func() {
					m.TextInput(a.SettingUpdateRepo).Placeholder("gzp233/goWrite").Style(s.Grow(1))
				})
				m.Checkbox(a.SettingAutoUpdate, "启动时自动检查 GitHub Releases 更新")
				m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					m.Text(a.UpdateStatus).Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary), s.Grow(1))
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
					m.Text("导出脱敏配置模板（不含 API Key 与存储密钥）").Style(s.FontSize(12), s.TextColor(a.colors.TextSecondary), s.Grow(1))
					m.Button("导出配置模板").OnClick(func() { a.ExportConfigTemplate() })
				})
				m.Text("当前配置文件存储位置："+a.CfgPath).Style(s.FontSize(11), s.TextColor(a.colors.TextSecondary))
			})
		},
	)
}

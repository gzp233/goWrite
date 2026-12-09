package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/model"
	"github.com/gzp233/goWrite/internal/store"
	"github.com/gzp233/goWrite/internal/theme"
)

func (a *App) inspectorView() {
	m.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.MinWidth(0),
		s.MinHeight(0),
		s.Gap(8),
	).Children(func() {
		m.Segmented(a.InspectorTab, "辅助", "摘要", "检查").
			FillEqually().
			Label("右侧边栏").
			Style(s.Width(s.Fill), s.NoShrink(true))

		m.ScrollView().Style(
			s.Grow(1),
			s.Width(s.Fill),
			s.MinWidth(0),
			s.MinHeight(0),
		).Children(func() {
			m.Dynamic(func() {
				switch a.InspectorTab.Get() {
				case 1:
					a.inspectorSummaryTab()
				case 2:
					a.inspectorCheckTab()
				default:
					a.inspectorAssistTab()
				}
			})
		})
	})
}

func (a *App) inspectorAssistTab() {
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
			ta.Style(s.Width(s.Fill), s.MinHeight(82), a.inputFontStyle())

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
						m.Text("AI 回复（已缓存）").Style(a.uiSmall(), s.FontWeight(s.Bold), s.TextColor(a.colors.TextSecondary), s.Grow(1))
						m.Button("复制").OnClick(func() {
							a.copyToClipboard(a.AIQuickOutput.Peek(), "AI 回复")
						}).Style(a.uiSmall())
						m.Button("清空").OnClick(func() {
							a.ClearQuickAIOutput()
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
}

func (a *App) inspectorSummaryTab() {
	m.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		m.Column().Style(a.cardStyle()).Children(func() {
			m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				m.Text("📝 本章摘要").Style(a.uiCaption(), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0))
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

			m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				m.Select(a.AIProviderChoice, providerOptions()).Label("AI 引擎").Style(s.Width(115), s.NoShrink(true))
				m.Spacer()
				m.PrimaryButton(func() string {
					if a.SummaryBusy.Get() {
						return "生成中…"
					}
					return "✨ 生成摘要与状态"
				}).Disabled(a.SummaryBusy.Get).OnClick(func() {
					a.GenerateChapterSummary()
				}).Style(s.NoShrink(true))
			})

			m.Show(a.SummaryBusy.Get, func() {
				m.Row().Style(
					s.Width(s.Fill),
					s.Padding(6, 8),
					s.Gap(8),
					s.Align(s.Center),
					s.Radius(6),
					s.Background(a.colors.BgBase),
				).Children(func() {
					m.Spinner()
					m.Text("正在提炼摘要与状态...").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Grow(1))
					m.Button("取消").OnClick(func() {
						a.CancelAICall()
						a.toast("已取消生成摘要")
					}).Style(a.uiSmall())
				})
			})

			m.Dynamic(func() {
				if a.SummaryEditing.Get() {
					m.TextArea(a.ChapterSummary).Placeholder("输入本章剧情摘要（支持 Markdown）...").OnChange(func() {
						a.Dirty.Set(true)
					}).Lines(6, 160).Style(s.Width(s.Fill), s.MinHeight(140), a.inputFontStyle())
					return
				}
				a.markdownViewer(a.ChapterSummary.Get, "暂无摘要，可点击上方「✨ 生成摘要与状态」或「编辑」补充。")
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
					s.Background(a.colors.BgBase),
					s.BorderWidth(1),
					s.BorderColor(a.colors.BorderSubtle),
				).Children(func() {
					m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true)).Children(func() {
						m.Text("AI 识别到角色状态变化").Style(a.uiSmall(), s.FontWeight(s.Bold), s.TextColor(a.colors.AccentPrimary), s.Grow(1))
						m.Button("忽略全部").OnClick(func() { a.SummaryStateChanges.Set(nil) }).Style(a.uiSmall())
					})
					for i, chg := range changes {
						idx := i
						item := chg
						m.Column().Style(
							s.Width(s.Fill),
							s.Padding(6, 8),
							s.Radius(5),
							s.Background(a.colors.BgCard),
							s.Gap(4),
						).Children(func() {
							m.Text(fmt.Sprintf("• %s：%s", item.CharacterName, item.Label)).Style(a.contentFontStyle()).Selectable()
							m.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
								m.Button("＋ 追加到状态日志").OnClick(func() {
									a.ApplySummaryStateChange(idx)
								}).Style(a.uiSmall())
							})
						})
					}
				})
			})
		})
	})
}

func (a *App) inspectorCheckTab() {
	m.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		// Top controls card: Scope radio -> Optional recent-N -> Extra prompt -> Check button (with loading)
		m.Column().Style(a.cardStyle()).Children(func() {
			m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				m.Text("✦ 作品检查").Style(a.uiCaption(), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0))
				m.Select(a.AIProviderChoice, providerOptions()).Label("AI 引擎").Style(s.Width(115), s.NoShrink(true))
				m.Button("规则").Tooltip("管理章内与跨章规则").OnClick(func() {
					a.ActiveView.Set(ViewRules)
				}).Style(a.uiSmall(), s.NoShrink(true))
			})

			m.RadioGroup(func() {
				m.Radio(a.CheckScope, model.RuleScopeChapter, "单章")
				m.Radio(a.CheckScope, model.RuleScopeCrossChapter, "多章")
			}).Label("检查范围").Style(s.Direction(s.Horizontal), s.Gap(16))

			m.Show(func() bool { return a.CheckScope.Get() == model.RuleScopeCrossChapter }, func() {
				m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					m.Text("上下文窗口：最近").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
					m.TextInput(a.CheckRecentN).Placeholder("5").Style(s.Width(52), a.inputFontStyle())
					m.Text("章摘要 + 角色/伏笔/时间线/世界观").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Grow(1), s.MinWidth(0))
				})
			})

			m.Text(func() string {
				if a.CheckScope.Get() == model.RuleScopeCrossChapter {
					n := a.activeRulesCount(model.RuleScopeCrossChapter)
					return fmt.Sprintf("将应用 %d 条启用中的跨章规则，逐条输出检查结果与修改建议（不改写整章）。", n)
				}
				n := a.activeRulesCount(model.RuleScopeChapter)
				return fmt.Sprintf("将应用 %d 条启用中的章内规则，逐条输出检查结果与修改建议（不改写整章）。", n)
			}).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))

			m.TextArea(a.CheckExtraInput).
				Placeholder("额外检查要求（可选，如：重点检查主角对话腔调、或键入 @引用 特定设定）...").
				Lines(3, 5).
				Style(s.Width(s.Fill), s.MinHeight(72), a.inputFontStyle())

			m.PrimaryButton(func() string {
				if a.ReviewBusy.Get() {
					return "检查中…"
				}
				return "✦ 开始检查"
			}).Tooltip("自动检查当前选区；未选区时检查全章正文").Disabled(a.ReviewBusy.Get).OnClick(func() {
				a.RunUnifiedCheck("")
			}).Style(s.Width(s.Fill))

			m.Show(a.ReviewBusy.Get, func() {
				m.Row().Style(
					s.Width(s.Fill),
					s.Padding(6, 8),
					s.Gap(8),
					s.Align(s.Center),
					s.Radius(6),
					s.Background(a.colors.BgBase),
				).Children(func() {
					m.Spinner()
					m.Text(func() string {
						if a.CheckBusyScope.Get() == model.RuleScopeCrossChapter {
							return "正在逐条检查跨章规则、伏笔与时间线..."
						}
						return "正在逐条检查章内规则与本章逻辑..."
					}).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.Grow(1))
					m.Button("取消").OnClick(func() {
						a.CancelAICall()
						a.ReviewBusy.Set(false)
						a.CheckBusyScope.Set("")
						a.toast("已取消本次检查")
					}).Style(a.uiSmall())
				})
			})
		})

		// Cached per-scope check result card
		m.Dynamic(func() {
			var entry *store.CheckCacheEntry
			if a.CheckScope.Get() == model.RuleScopeCrossChapter {
				entry = a.MultiCheckResult.Get()
			} else {
				entry = a.SingleCheckResult.Get()
			}
			if entry == nil {
				return
			}
			a.checkResultCard(entry)
		})
	})
}

func (a *App) checkResultCard(entry *store.CheckCacheEntry) {
	m.Column().Style(
		s.Width(s.Fill),
		s.Padding(12),
		s.Gap(10),
		s.Radius(theme.RadiusCard),
		s.Background(a.colors.BgCard),
		s.BorderWidth(1, 1, 1, 4),
		s.BorderColor(a.colors.AccentPrimary),
	).Children(func() {
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			m.Text(entry.Title).Style(a.uiCaption(), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0)).Selectable()
			m.Text(entry.Provider).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
			m.Button("复制结果").OnClick(func() {
				var sb strings.Builder
				for _, it := range entry.Issues {
					fmt.Fprintf(&sb, "- [%s] %s\n", it.Evidence, it.Message)
				}
				a.copyToClipboard(sb.String(), "检查结果")
			}).Style(a.uiSmall())
		})

		if entry.UpdatedAt != "" {
			m.Text("上次检查："+entry.UpdatedAt).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary)).Selectable()
		}

		if len(entry.Pills) > 0 {
			m.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
				for _, p := range entry.Pills {
					m.Badge(p)
				}
			})
		}

		if len(entry.Issues) > 0 {
			m.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
				for _, it := range entry.Issues {
					prefix := "⚠ "
					evColor := a.colors.AccentWarning
					if strings.Contains(it.Evidence, "通过") {
						prefix = "✓ "
						evColor = a.colors.AccentSuccess
					}
					m.Column().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Radius(6),
						s.Background(a.colors.BgBase),
						s.BorderWidth(1),
						s.BorderColor(a.colors.BorderSubtle),
						s.Gap(4),
					).Children(func() {
						m.Text(prefix+it.Evidence).Style(a.uiSmall(), s.FontWeight(s.Bold), s.TextColor(evColor))
						m.Text(it.Message).Style(a.contentFontStyle())
					}).Selectable()
				}
			})
		}

		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			m.Spacer()
			m.Button("清空结果").OnClick(func() {
				a.ClearCurrentCheckResult()
			}).Style(a.uiSmall())
			m.PrimaryButton("↻ 重新检查").Disabled(a.ReviewBusy.Get).OnClick(func() {
				a.RunUnifiedCheck("")
			}).Style(a.uiSmall())
		})
	})
}

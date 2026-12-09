package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/ai"
	"github.com/gzp233/goWrite/internal/config"
	"github.com/gzp233/goWrite/internal/model"
	"github.com/gzp233/goWrite/internal/store"
)

type ExtractedStyleItem struct {
	Item     model.StyleGuide
	Selected bool
}

type ExtractedTabooItem struct {
	Item     model.TabooRule
	Selected bool
}

type TemplateChoiceItem struct {
	ID       string
	Title    string
	Meta     string
	Body     string
	Selected bool
	Style    model.StyleGuide
	Taboo    model.TabooRule
}

func (a *App) globalTemplateDir() string {
	cfgPath := a.CfgPath
	if cfgPath == "" {
		if p, err := config.UserConfigPath(); err == nil {
			cfgPath = p
		}
	}
	if cfgPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(cfgPath), "templates")
}

// ============================================================================
// Style Guides View (`🎨 文风参考`)
// ============================================================================

func (a *App) selectStyleByID(id string) {
	a.SelectedStyleID.Set(id)
	for _, g := range a.StyleGuides.Peek() {
		if g.ID == id {
			a.StyleFormTitle.Set(g.Title)
			a.StyleFormCategory.Set(g.Category)
			a.StyleFormEnabled.Set(g.Enabled)
			a.StyleFormSource.Set(g.SourceNote)
			a.StyleFormContent.Set(g.Content)
			return
		}
	}
	a.StyleFormTitle.Set("")
	a.StyleFormCategory.Set("")
	a.StyleFormEnabled.Set(true)
	a.StyleFormSource.Set("")
	a.StyleFormContent.Set("")
}

func (a *App) selectedStyleIndex() int {
	id := a.SelectedStyleID.Peek()
	for i, g := range a.StyleGuides.Peek() {
		if g.ID == id {
			return i
		}
	}
	return -1
}

func (a *App) CreateStyleGuide() {
	book := a.currentBook()
	if book == nil {
		return
	}
	list := slices.Clone(a.StyleGuides.Peek())
	id := "style_" + shortID()
	item := model.StyleGuide{
		ID:       id,
		Title:    fmt.Sprintf("新文风规范 %d", len(list)+1),
		Category: "叙事文风",
		Enabled:  true,
		Content:  "请填写期望遵循的句式节奏、画面感或对话风格规范。",
	}
	list = append(list, item)
	if err := a.Repo.SaveStyleGuides(book.DirName, list); err != nil {
		a.toast("新增文风参考失败: " + err.Error())
		return
	}
	a.StyleGuides.Set(list)
	a.selectStyleByID(id)
	a.toast("已新增文风规范")
}

func (a *App) SaveSelectedStyleGuide() {
	book := a.currentBook()
	idx := a.selectedStyleIndex()
	if book == nil || idx < 0 {
		return
	}
	title := strings.TrimSpace(a.StyleFormTitle.Peek())
	if title == "" {
		a.toast("文风规范标题不能为空")
		return
	}
	cat := strings.TrimSpace(a.StyleFormCategory.Peek())
	if cat == "" {
		cat = "叙事文风"
	}
	list := slices.Clone(a.StyleGuides.Peek())
	g := list[idx]
	g.Title = title
	g.Category = cat
	g.Enabled = a.StyleFormEnabled.Peek()
	g.SourceNote = strings.TrimSpace(a.StyleFormSource.Peek())
	g.Content = strings.TrimSpace(a.StyleFormContent.Peek())
	list[idx] = g
	if err := a.Repo.SaveStyleGuides(book.DirName, list); err != nil {
		a.toast("保存文风参考失败: " + err.Error())
		return
	}
	a.StyleGuides.Set(list)
	a.toast("已保存文风参考「" + g.Title + "」")
}

func (a *App) DeleteSelectedStyleGuide() {
	book := a.currentBook()
	idx := a.selectedStyleIndex()
	if book == nil || idx < 0 {
		return
	}
	list := slices.Clone(a.StyleGuides.Peek())
	removed := list[idx]
	list = slices.Delete(list, idx, idx+1)
	if err := a.Repo.SaveStyleGuides(book.DirName, list); err != nil {
		a.toast("删除文风参考失败: " + err.Error())
		return
	}
	a.StyleGuides.Set(list)
	if len(list) > 0 {
		a.selectStyleByID(list[0].ID)
	} else {
		a.selectStyleByID("")
	}
	a.toast("已删除文风参考「" + removed.Title + "」")
}

func (a *App) ExtractStyleFromSource() {
	book := a.currentBook()
	src := strings.TrimSpace(a.StyleExtractSource.Peek())
	if book == nil || src == "" {
		a.toast("请先粘贴用于提炼文风规范的素材文本")
		return
	}
	note := strings.TrimSpace(a.StyleExtractNote.Peek())
	prov := a.activeProvider()
	req := ai.BuildExtractStylePrompt(book, src, note)

	call := a.startAICallForBook()
	a.StyleExtractBusy.Set(true)
	a.StyleExtractError.Set("")
	a.StyleExtractPreview.Set(nil)

	go func() {
		var sb strings.Builder
		err := prov.StreamChat(call.ctx, req, func(tok string) { sb.WriteString(tok) })
		a.postAI(call, true, func() {
			a.StyleExtractBusy.Set(false)
			if err != nil {
				a.StyleExtractError.Set("AI 提炼失败：" + err.Error())
				return
			}
			items, parseErr := ai.ParseExtractedStyleGuides(sb.String())
			if parseErr != nil {
				a.StyleExtractError.Set("解析 AI 提炼结果失败：" + parseErr.Error())
				return
			}
			wrapped := make([]ExtractedStyleItem, len(items))
			for i, it := range items {
				it.SourceNote = note
				wrapped[i] = ExtractedStyleItem{Item: it, Selected: true}
			}
			a.StyleExtractPreview.Set(wrapped)
		})
	}()
}

func (a *App) ApplyExtractedStyleGuides() {
	book := a.currentBook()
	if book == nil {
		return
	}
	preview := a.StyleExtractPreview.Peek()
	var selected []model.StyleGuide
	for _, p := range preview {
		if p.Selected {
			selected = append(selected, p.Item)
		}
	}
	if len(selected) == 0 {
		a.toast("请至少勾选一条要应用的文风规范")
		return
	}
	merged, added := store.MergeStyleGuides(a.StyleGuides.Peek(), selected, func() string {
		return "style_" + shortID()
	})
	if added == 0 {
		a.toast("所选条目在当前小说中已存在")
		return
	}
	if err := a.Repo.SaveStyleGuides(book.DirName, merged); err != nil {
		a.toast("保存提炼文风规范失败: " + err.Error())
		return
	}
	a.StyleGuides.Set(merged)
	a.selectStyleByID(merged[len(merged)-1].ID)
	a.StyleExtractPreview.Set(nil)
	a.StyleExtractOpen.Set(false)
	a.toast(fmt.Sprintf("已成功应用 %d 条 AI 提炼的文风规范", added))
}

func (a *App) styleGuideView() {
	a.masterDetailShell(
		"文风参考与写作规范",
		"管理本书需遵循的节奏与文风标准；支持从视频总结/编辑分享等素材 AI 提炼规范、跨书复制及导入全局模板",
		func() {
			m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				m.Button("📋 跨书复制 / 全局模板").OnClick(func() { a.OpenTemplateSyncDialog("style") })
				m.Button("✦ AI 提炼素材").OnClick(func() { a.StyleExtractOpen.Update(func(v bool) bool { return !v }) })
				m.PrimaryButton("＋ 新增规范").OnClick(func() { a.CreateStyleGuide() })
			})
		},
		func() {
			m.Dynamic(func() {
				selID := a.SelectedStyleID.Get()
				list := a.StyleGuides.Get()
				if len(list) == 0 {
					m.Text("当前小说暂无文风参考，可点击右上角「＋ 新增规范」「✦ AI 提炼素材」或从「全局模板」导入。").Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
					return
				}
				m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
					for _, g := range list {
						gRef := g
						active := gRef.ID == selID
						statusText := "已停用"
						if gRef.Enabled {
							statusText = "已启用"
						}
						m.Button("").OnClick(func() {
							a.selectStyleByID(gRef.ID)
						}).Style(
							s.Width(s.Fill),
							s.Justify(s.Start),
							s.Padding(10, 12),
							s.Radius(8),
							s.Overflow(s.Clip),
							s.Background(a.colors.BgBase),
							s.BorderWidth(1),
							s.BorderColor(a.colors.BorderSubtle),
							s.When(active, s.BorderColor(a.colors.AccentPrimary)),
						).Children(func() {
							m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
									m.Text(gRef.Title).Style(a.contentFontStyle(), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
									m.Badge(statusText).Style(s.NoShrink(true))
								})
								m.Text(fmt.Sprintf("%s · %s", singleLinePreviewText(gRef.Category, 8), singleLinePreviewText(gRef.Content, 30))).Style(
									a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.MaxLines(2),
								)
							})
						})
					}
				})
			})
		},
		func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				m.Show(a.StyleExtractOpen.Get, func() {
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase), s.BorderColor(a.colors.AccentPrimary)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text("✦ 从素材文本 AI 提炼文风规范").Style(a.uiHeading(), s.Grow(1))
							m.Button("收起").OnClick(func() { a.StyleExtractOpen.Set(false) }).Style(a.uiSmall())
						})
						m.TextInput(a.StyleExtractNote).Placeholder("素材来源备注（例如：起点编辑黄金三章讲座笔记）").Style(s.Width(s.Fill), a.contentFontStyle())
						m.TextArea(a.StyleExtractSource).Placeholder("粘贴起点编辑视频总结、写作经验、读者反馈或样章分析文本...").Lines(4, 10).Style(s.Width(s.Fill), a.contentFontStyle())
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Show(a.StyleExtractBusy.Get, func() {
								m.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									m.Spinner()
									m.Text("正在提炼可执行文风规范...").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
									m.Button("取消").OnClick(func() { a.CancelAICall() }).Style(a.uiSmall())
								})
							})
							m.Spacer()
							m.PrimaryButton(func() string {
								if a.StyleExtractBusy.Get() {
									return "提炼中…"
								}
								return "开始 AI 提炼"
							}).Disabled(a.StyleExtractBusy.Get).OnClick(func() { a.ExtractStyleFromSource() })
						})
						m.Show(func() bool { return a.StyleExtractError.Get() != "" }, func() {
							m.Text(a.StyleExtractError).Style(a.uiCaption(), s.TextColor(a.colors.AccentWarning)).Selectable()
						})
						m.Dynamic(func() {
							preview := a.StyleExtractPreview.Get()
							if len(preview) == 0 {
								return
							}
							m.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
								m.Text("提炼结果预览（勾选要加入规范库的条目）：").Style(a.uiCaption(), s.FontWeight(s.Bold))
								for i, entry := range preview {
									idx := i
									it := entry
									prefix := "☐ "
									if it.Selected {
										prefix = "☑ "
									}
									m.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle), s.Gap(4)).Children(func() {
										m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
											m.Button(prefix + it.Item.Title).OnClick(func() {
												cur := slices.Clone(a.StyleExtractPreview.Peek())
												cur[idx].Selected = !cur[idx].Selected
												a.StyleExtractPreview.Set(cur)
											}).Style(a.contentFontStyle(), s.FontWeight(s.Bold), s.Grow(1), s.Justify(s.Start))
											m.Badge(it.Item.Category)
											m.Button("复制").OnClick(func() {
												a.copyToClipboard(it.Item.Title+"\n"+it.Item.Content, "提炼条目")
											}).Style(a.uiSmall())
										})
										m.Text(it.Item.Content).Style(a.contentFontStyle(), s.TextColor(a.colors.TextSecondary)).Selectable()
									})
								}
								m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
									m.Button("清空预览").OnClick(func() { a.StyleExtractPreview.Set(nil) })
									m.PrimaryButton("✓ 应用选中条目").OnClick(func() { a.ApplyExtractedStyleGuides() })
								})
							})
						})
					})
				})

				m.Dynamic(func() {
					idx := a.selectedStyleIndex()
					list := a.StyleGuides.Get()
					if idx < 0 || idx >= len(list) {
						m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
							m.Text("请在左侧选择一条文风规范进行查看或编辑。").Style(a.uiBody(), s.TextColor(a.colors.TextSecondary))
						})
						return
					}
					g := list[idx]
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text(g.Title).Style(a.uiHeading(), s.Grow(1)).Selectable()
							m.Button("复制规范").OnClick(func() {
								a.copyToClipboard(fmt.Sprintf("%s（%s）\n%s", g.Title, g.Category, g.Content), "文风规范")
							}).Style(a.uiSmall())
							m.Button("删除").OnClick(func() { a.DeleteSelectedStyleGuide() }).Style(a.uiSmall(), s.TextColor(a.colors.AccentWarning))
							m.PrimaryButton("保存修改").OnClick(func() { a.SaveSelectedStyleGuide() })
						})
						m.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
							m.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
								m.Text("规范标题").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								m.TextInput(a.StyleFormTitle).Style(s.Width(s.Fill), a.contentFontStyle())
							})
							m.Column().Style(s.Width(180), s.Gap(4)).Children(func() {
								m.Text("分类").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								m.TextInput(a.StyleFormCategory).Style(s.Width(s.Fill), a.contentFontStyle())
							})
						})
						m.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
							m.Checkbox(a.StyleFormEnabled, "在「🎨 文风体检」中启用本规范")
							m.Spacer()
						})
						m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							m.Text("素材来源备注（可选）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							m.TextInput(a.StyleFormSource).Style(s.Width(s.Fill), a.contentFontStyle())
						})
						m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							m.Text("可执行文风规范内容").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							m.TextArea(a.StyleFormContent).Lines(7, 16).Style(s.Width(s.Fill), a.contentFontStyle())
						})
					})
				})
			})
		},
	)
}

// ============================================================================
// Taboo Rules View (`🚫 雷点规避`)
// ============================================================================

func tabooSeverityToLabel(sev string) string {
	if sev == "high" {
		return "高危"
	}
	return "提醒"
}

func labelToTabooSeverity(lbl string) string {
	if lbl == "高危" {
		return "high"
	}
	return "warn"
}

func (a *App) selectTabooByID(id string) {
	a.SelectedTabooID.Set(id)
	for _, t := range a.TabooRules.Peek() {
		if t.ID == id {
			a.TabooFormTitle.Set(t.Title)
			a.TabooFormCategory.Set(t.Category)
			a.TabooFormSeverity.Set(tabooSeverityToLabel(t.Severity))
			a.TabooFormEnabled.Set(t.Enabled)
			a.TabooFormSource.Set(t.SourceNote)
			a.TabooFormDesc.Set(t.Description)
			return
		}
	}
	a.TabooFormTitle.Set("")
	a.TabooFormCategory.Set("")
	a.TabooFormSeverity.Set("提醒")
	a.TabooFormEnabled.Set(true)
	a.TabooFormSource.Set("")
	a.TabooFormDesc.Set("")
}

func (a *App) selectedTabooIndex() int {
	id := a.SelectedTabooID.Peek()
	for i, t := range a.TabooRules.Peek() {
		if t.ID == id {
			return i
		}
	}
	return -1
}

func (a *App) CreateTabooRule() {
	book := a.currentBook()
	if book == nil {
		return
	}
	list := slices.Clone(a.TabooRules.Peek())
	id := "taboo_" + shortID()
	item := model.TabooRule{
		ID:          id,
		Title:       fmt.Sprintf("新避坑雷点 %d", len(list)+1),
		Category:    "剧情毒点",
		Severity:    "high",
		Enabled:     true,
		Description: "请填写触发该雷点的典型写法及规避要求。",
	}
	list = append(list, item)
	if err := a.Repo.SaveTabooRules(book.DirName, list); err != nil {
		a.toast("新增雷点规则失败: " + err.Error())
		return
	}
	a.TabooRules.Set(list)
	a.selectTabooByID(id)
	a.toast("已新增雷点规则")
}

func (a *App) SaveSelectedTabooRule() {
	book := a.currentBook()
	idx := a.selectedTabooIndex()
	if book == nil || idx < 0 {
		return
	}
	title := strings.TrimSpace(a.TabooFormTitle.Peek())
	if title == "" {
		a.toast("雷点标题不能为空")
		return
	}
	cat := strings.TrimSpace(a.TabooFormCategory.Peek())
	if cat == "" {
		cat = "剧情毒点"
	}
	list := slices.Clone(a.TabooRules.Peek())
	r := list[idx]
	r.Title = title
	r.Category = cat
	r.Severity = labelToTabooSeverity(a.TabooFormSeverity.Peek())
	r.Enabled = a.TabooFormEnabled.Peek()
	r.SourceNote = strings.TrimSpace(a.TabooFormSource.Peek())
	r.Description = strings.TrimSpace(a.TabooFormDesc.Peek())
	list[idx] = r
	if err := a.Repo.SaveTabooRules(book.DirName, list); err != nil {
		a.toast("保存雷点规则失败: " + err.Error())
		return
	}
	a.TabooRules.Set(list)
	a.toast("已保存雷点规则「" + r.Title + "」")
}

func (a *App) DeleteSelectedTabooRule() {
	book := a.currentBook()
	idx := a.selectedTabooIndex()
	if book == nil || idx < 0 {
		return
	}
	list := slices.Clone(a.TabooRules.Peek())
	removed := list[idx]
	list = slices.Delete(list, idx, idx+1)
	if err := a.Repo.SaveTabooRules(book.DirName, list); err != nil {
		a.toast("删除雷点规则失败: " + err.Error())
		return
	}
	a.TabooRules.Set(list)
	if len(list) > 0 {
		a.selectTabooByID(list[0].ID)
	} else {
		a.selectTabooByID("")
	}
	a.toast("已删除雷点规则「" + removed.Title + "」")
}

func (a *App) ExtractTabooFromSource() {
	book := a.currentBook()
	src := strings.TrimSpace(a.TabooExtractSource.Peek())
	if book == nil || src == "" {
		a.toast("请先粘贴用于提炼规避雷点的素材文本")
		return
	}
	note := strings.TrimSpace(a.TabooExtractNote.Peek())
	prov := a.activeProvider()
	req := ai.BuildExtractTabooPrompt(book, src, note)

	call := a.startAICallForBook()
	a.TabooExtractBusy.Set(true)
	a.TabooExtractError.Set("")
	a.TabooExtractPreview.Set(nil)

	go func() {
		var sb strings.Builder
		err := prov.StreamChat(call.ctx, req, func(tok string) { sb.WriteString(tok) })
		a.postAI(call, true, func() {
			a.TabooExtractBusy.Set(false)
			if err != nil {
				a.TabooExtractError.Set("AI 提炼失败：" + err.Error())
				return
			}
			items, parseErr := ai.ParseExtractedTabooRules(sb.String())
			if parseErr != nil {
				a.TabooExtractError.Set("解析 AI 提炼结果失败：" + parseErr.Error())
				return
			}
			wrapped := make([]ExtractedTabooItem, len(items))
			for i, it := range items {
				it.SourceNote = note
				wrapped[i] = ExtractedTabooItem{Item: it, Selected: true}
			}
			a.TabooExtractPreview.Set(wrapped)
		})
	}()
}

func (a *App) ApplyExtractedTabooRules() {
	book := a.currentBook()
	if book == nil {
		return
	}
	preview := a.TabooExtractPreview.Peek()
	var selected []model.TabooRule
	for _, p := range preview {
		if p.Selected {
			selected = append(selected, p.Item)
		}
	}
	if len(selected) == 0 {
		a.toast("请至少勾选一条要应用的雷点规则")
		return
	}
	merged, added := store.MergeTabooRules(a.TabooRules.Peek(), selected, func() string {
		return "taboo_" + shortID()
	})
	if added == 0 {
		a.toast("所选雷点在当前小说中已存在")
		return
	}
	if err := a.Repo.SaveTabooRules(book.DirName, merged); err != nil {
		a.toast("保存提炼雷点失败: " + err.Error())
		return
	}
	a.TabooRules.Set(merged)
	a.selectTabooByID(merged[len(merged)-1].ID)
	a.TabooExtractPreview.Set(nil)
	a.TabooExtractOpen.Set(false)
	a.toast(fmt.Sprintf("已成功应用 %d 条 AI 提炼的雷点规则", added))
}

func (a *App) tabooRulesView() {
	a.masterDetailShell(
		"雷点规避与毒点清单",
		"管理本书严格规避的剧情与人设雷点；支持从编辑总结/读者反馈 AI 提炼雷点、跨书复制及导入全局模板",
		func() {
			m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				m.Button("📋 跨书复制 / 全局模板").OnClick(func() { a.OpenTemplateSyncDialog("taboo") })
				m.Button("✦ AI 提炼雷点").OnClick(func() { a.TabooExtractOpen.Update(func(v bool) bool { return !v }) })
				m.PrimaryButton("＋ 新增雷点").OnClick(func() { a.CreateTabooRule() })
			})
		},
		func() {
			m.Dynamic(func() {
				selID := a.SelectedTabooID.Get()
				list := a.TabooRules.Get()
				if len(list) == 0 {
					m.Text("当前小说暂无雷点规则，可点击右上角「＋ 新增雷点」「✦ AI 提炼雷点」或从「全局模板」导入。").Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
					return
				}
				m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
					for _, r := range list {
						rRef := r
						active := rRef.ID == selID
						statusText := "已停用"
						if rRef.Enabled {
							statusText = tabooSeverityToLabel(rRef.Severity)
						}
						m.Button("").OnClick(func() {
							a.selectTabooByID(rRef.ID)
						}).Style(
							s.Width(s.Fill),
							s.Justify(s.Start),
							s.Padding(10, 12),
							s.Radius(8),
							s.Overflow(s.Clip),
							s.Background(a.colors.BgBase),
							s.BorderWidth(1),
							s.BorderColor(a.colors.BorderSubtle),
							s.When(active, s.BorderColor(a.colors.AccentPrimary)),
						).Children(func() {
							m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
									m.Text(rRef.Title).Style(a.contentFontStyle(), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
									m.Badge(statusText).Style(s.NoShrink(true))
								})
								m.Text(fmt.Sprintf("%s · %s", singleLinePreviewText(rRef.Category, 8), singleLinePreviewText(rRef.Description, 30))).Style(
									a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.MaxLines(2),
								)
							})
						})
					}
				})
			})
		},
		func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				m.Show(a.TabooExtractOpen.Get, func() {
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase), s.BorderColor(a.colors.AccentWarning)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text("✦ 从素材文本 AI 提炼规避雷点").Style(a.uiHeading(), s.Grow(1))
							m.Button("收起").OnClick(func() { a.TabooExtractOpen.Set(false) }).Style(a.uiSmall())
						})
						m.TextInput(a.TabooExtractNote).Placeholder("素材来源备注（例如：起点编辑毒点复盘视频总结）").Style(s.Width(s.Fill), a.contentFontStyle())
						m.TextArea(a.TabooExtractSource).Placeholder("粘贴编辑总结、书评吐槽或避坑清单文本...").Lines(4, 10).Style(s.Width(s.Fill), a.contentFontStyle())
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Show(a.TabooExtractBusy.Get, func() {
								m.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									m.Spinner()
									m.Text("正在提炼需规避的雷点清单...").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
									m.Button("取消").OnClick(func() { a.CancelAICall() }).Style(a.uiSmall())
								})
							})
							m.Spacer()
							m.PrimaryButton(func() string {
								if a.TabooExtractBusy.Get() {
									return "提炼中…"
								}
								return "开始 AI 提炼"
							}).Disabled(a.TabooExtractBusy.Get).OnClick(func() { a.ExtractTabooFromSource() })
						})
						m.Show(func() bool { return a.TabooExtractError.Get() != "" }, func() {
							m.Text(a.TabooExtractError).Style(a.uiCaption(), s.TextColor(a.colors.AccentWarning)).Selectable()
						})
						m.Dynamic(func() {
							preview := a.TabooExtractPreview.Get()
							if len(preview) == 0 {
								return
							}
							m.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
								m.Text("提炼结果预览（勾选要加入雷点清单的条目）：").Style(a.uiCaption(), s.FontWeight(s.Bold))
								for i, entry := range preview {
									idx := i
									it := entry
									prefix := "☐ "
									if it.Selected {
										prefix = "☑ "
									}
									m.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle), s.Gap(4)).Children(func() {
										m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
											m.Button(prefix + it.Item.Title).OnClick(func() {
												cur := slices.Clone(a.TabooExtractPreview.Peek())
												cur[idx].Selected = !cur[idx].Selected
												a.TabooExtractPreview.Set(cur)
											}).Style(a.contentFontStyle(), s.FontWeight(s.Bold), s.Grow(1), s.Justify(s.Start))
											m.Badge(tabooSeverityToLabel(it.Item.Severity))
											m.Badge(it.Item.Category)
											m.Button("复制").OnClick(func() {
												a.copyToClipboard(it.Item.Title+"\n"+it.Item.Description, "提炼雷点")
											}).Style(a.uiSmall())
										})
										m.Text(it.Item.Description).Style(a.contentFontStyle(), s.TextColor(a.colors.TextSecondary)).Selectable()
									})
								}
								m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
									m.Button("清空预览").OnClick(func() { a.TabooExtractPreview.Set(nil) })
									m.PrimaryButton("✓ 应用选中条目").OnClick(func() { a.ApplyExtractedTabooRules() })
								})
							})
						})
					})
				})

				m.Dynamic(func() {
					idx := a.selectedTabooIndex()
					list := a.TabooRules.Get()
					if idx < 0 || idx >= len(list) {
						m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
							m.Text("请在左侧选择一条雷点规则进行查看或编辑。").Style(a.uiBody(), s.TextColor(a.colors.TextSecondary))
						})
						return
					}
					r := list[idx]
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text(r.Title).Style(a.uiHeading(), s.Grow(1)).Selectable()
							m.Button("复制规则").OnClick(func() {
								a.copyToClipboard(fmt.Sprintf("%s（%s｜%s）\n%s", r.Title, tabooSeverityToLabel(r.Severity), r.Category, r.Description), "雷点规则")
							}).Style(a.uiSmall())
							m.Button("删除").OnClick(func() { a.DeleteSelectedTabooRule() }).Style(a.uiSmall(), s.TextColor(a.colors.AccentWarning))
							m.PrimaryButton("保存修改").OnClick(func() { a.SaveSelectedTabooRule() })
						})
						m.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
							m.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
								m.Text("雷点标题").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								m.TextInput(a.TabooFormTitle).Style(s.Width(s.Fill), a.contentFontStyle())
							})
							m.Column().Style(s.Width(160), s.Gap(4)).Children(func() {
								m.Text("分类").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								m.TextInput(a.TabooFormCategory).Style(s.Width(s.Fill), a.contentFontStyle())
							})
							m.Column().Style(s.Width(120), s.Gap(4)).Children(func() {
								m.Text("严重程度").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								m.Select(a.TabooFormSeverity, []string{"高危", "提醒"}).Label("严重程度").Style(s.Width(s.Fill))
							})
						})
						m.Checkbox(a.TabooFormEnabled, "在「🚫 雷点体检」中启用本规则")
						m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							m.Text("素材来源备注（可选）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							m.TextInput(a.TabooFormSource).Style(s.Width(s.Fill), a.contentFontStyle())
						})
						m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							m.Text("雷点描述与规避细则").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							m.TextArea(a.TabooFormDesc).Lines(7, 16).Style(s.Width(s.Fill), a.contentFontStyle())
						})
					})
				})
			})
		},
	)
}

// ============================================================================
// Global Templates & Cross-Book Copy Dialog
// ============================================================================

func (a *App) OpenTemplateSyncDialog(kind string) {
	a.TemplateSyncKind.Set(kind)
	a.refreshGlobalTemplateChoices(kind)
	otherTitles := a.otherBookTitles()
	if len(otherTitles) > 0 {
		a.TemplateSourceBook.Set(otherTitles[0])
		a.loadBookTemplateChoices(kind, otherTitles[0])
	} else {
		a.TemplateSourceBook.Set("")
		a.TemplateBookItems.Set(nil)
	}
	a.TemplateSyncOpen.Set(true)
}

func (a *App) otherBookTitles() []string {
	curDir := a.CurrentBookDir.Peek()
	var out []string
	for _, b := range a.Books.Peek() {
		if b.DirName != curDir {
			out = append(out, b.Title)
		}
	}
	return out
}

func (a *App) bookDirByTitle(title string) string {
	for _, b := range a.Books.Peek() {
		if b.Title == title {
			return b.DirName
		}
	}
	return ""
}

func (a *App) refreshGlobalTemplateChoices(kind string) {
	dir := a.globalTemplateDir()
	var items []TemplateChoiceItem
	if kind == "taboo" {
		list, err := store.LoadGlobalTabooTemplates(dir)
		if err == nil {
			for _, it := range list {
				items = append(items, TemplateChoiceItem{
					ID:       it.ID,
					Title:    it.Title,
					Meta:     tabooSeverityToLabel(it.Severity) + " · " + it.Category,
					Body:     it.Description,
					Selected: true,
					Taboo:    it,
				})
			}
		}
	} else {
		list, err := store.LoadGlobalStyleTemplates(dir)
		if err == nil {
			for _, it := range list {
				items = append(items, TemplateChoiceItem{
					ID:       it.ID,
					Title:    it.Title,
					Meta:     it.Category,
					Body:     it.Content,
					Selected: true,
					Style:    it,
				})
			}
		}
	}
	a.TemplateGlobalItems.Set(items)
}

func (a *App) loadBookTemplateChoices(kind, bookTitle string) {
	dirName := a.bookDirByTitle(bookTitle)
	if dirName == "" {
		a.TemplateBookItems.Set(nil)
		return
	}
	var items []TemplateChoiceItem
	if kind == "taboo" {
		list, err := a.Repo.LoadTabooRules(dirName)
		if err == nil {
			for _, it := range list {
				items = append(items, TemplateChoiceItem{
					ID:       it.ID,
					Title:    it.Title,
					Meta:     tabooSeverityToLabel(it.Severity) + " · " + it.Category,
					Body:     it.Description,
					Selected: true,
					Taboo:    it,
				})
			}
		}
	} else {
		list, err := a.Repo.LoadStyleGuides(dirName)
		if err == nil {
			for _, it := range list {
				items = append(items, TemplateChoiceItem{
					ID:       it.ID,
					Title:    it.Title,
					Meta:     it.Category,
					Body:     it.Content,
					Selected: true,
					Style:    it,
				})
			}
		}
	}
	a.TemplateBookItems.Set(items)
}

func (a *App) ImportSelectedTemplates(fromGlobal bool) {
	book := a.currentBook()
	if book == nil {
		return
	}
	kind := a.TemplateSyncKind.Peek()
	var choices []TemplateChoiceItem
	if fromGlobal {
		choices = a.TemplateGlobalItems.Peek()
	} else {
		choices = a.TemplateBookItems.Peek()
	}
	if kind == "taboo" {
		var src []model.TabooRule
		for _, ch := range choices {
			if ch.Selected {
				src = append(src, ch.Taboo)
			}
		}
		if len(src) == 0 {
			a.toast("请先勾选要导入的雷点规则")
			return
		}
		merged, added := store.MergeTabooRules(a.TabooRules.Peek(), src, func() string {
			return "taboo_" + shortID()
		})
		if added == 0 {
			a.toast("所选条目在当前小说中均已存在")
			return
		}
		if err := a.Repo.SaveTabooRules(book.DirName, merged); err != nil {
			a.toast("导入失败: " + err.Error())
			return
		}
		a.TabooRules.Set(merged)
		a.selectTabooByID(merged[len(merged)-1].ID)
		a.toast(fmt.Sprintf("已导入 %d 条雷点规则", added))
		return
	}

	var src []model.StyleGuide
	for _, ch := range choices {
		if ch.Selected {
			src = append(src, ch.Style)
		}
	}
	if len(src) == 0 {
		a.toast("请先勾选要导入的文风规范")
		return
	}
	merged, added := store.MergeStyleGuides(a.StyleGuides.Peek(), src, func() string {
		return "style_" + shortID()
	})
	if added == 0 {
		a.toast("所选条目在当前小说中均已存在")
		return
	}
	if err := a.Repo.SaveStyleGuides(book.DirName, merged); err != nil {
		a.toast("导入失败: " + err.Error())
		return
	}
	a.StyleGuides.Set(merged)
	a.selectStyleByID(merged[len(merged)-1].ID)
	a.toast(fmt.Sprintf("已导入 %d 条文风规范", added))
}

func (a *App) SaveCurrentToGlobalTemplates() {
	dir := a.globalTemplateDir()
	if dir == "" {
		a.toast("未找到用户模板目录")
		return
	}
	kind := a.TemplateSyncKind.Peek()
	if kind == "taboo" {
		existing, err := store.LoadGlobalTabooTemplates(dir)
		if err != nil {
			a.toast("读取全局模板失败: " + err.Error())
			return
		}
		merged, added := store.MergeTabooRules(existing, a.TabooRules.Peek(), func() string {
			return "tpl_taboo_" + shortID()
		})
		if err := store.SaveGlobalTabooTemplates(dir, merged); err != nil {
			a.toast("保存全局模板失败: " + err.Error())
			return
		}
		a.refreshGlobalTemplateChoices(kind)
		a.toast(fmt.Sprintf("已将本书雷点保存到全局模板库（新增 %d 条）", added))
		return
	}

	existing, err := store.LoadGlobalStyleTemplates(dir)
	if err != nil {
		a.toast("读取全局模板失败: " + err.Error())
		return
	}
	merged, added := store.MergeStyleGuides(existing, a.StyleGuides.Peek(), func() string {
		return "tpl_style_" + shortID()
	})
	if err := store.SaveGlobalStyleTemplates(dir, merged); err != nil {
		a.toast("保存全局模板失败: " + err.Error())
		return
	}
	a.refreshGlobalTemplateChoices(kind)
	a.toast(fmt.Sprintf("已将本书文风参考保存到全局模板库（新增 %d 条）", added))
}

func (a *App) DeleteGlobalTemplateItem(idx int) {
	dir := a.globalTemplateDir()
	if dir == "" {
		return
	}
	kind := a.TemplateSyncKind.Peek()
	if kind == "taboo" {
		list, err := store.LoadGlobalTabooTemplates(dir)
		if err != nil || idx < 0 || idx >= len(list) {
			return
		}
		list = slices.Delete(list, idx, idx+1)
		if err := store.SaveGlobalTabooTemplates(dir, list); err != nil {
			a.toast("删除全局模板失败: " + err.Error())
			return
		}
		a.refreshGlobalTemplateChoices(kind)
		a.toast("已从全局模板库移除")
		return
	}
	list, err := store.LoadGlobalStyleTemplates(dir)
	if err != nil || idx < 0 || idx >= len(list) {
		return
	}
	list = slices.Delete(list, idx, idx+1)
	if err := store.SaveGlobalStyleTemplates(dir, list); err != nil {
		a.toast("删除全局模板失败: " + err.Error())
		return
	}
	a.refreshGlobalTemplateChoices(kind)
	a.toast("已从全局模板库移除")
}

func (a *App) templateSyncDialog() {
	m.Dialog(a.TemplateSyncOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(740))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			m.Text(func() string {
				if a.TemplateSyncKind.Get() == "taboo" {
					return "雷点规避 · 跨书复制与全局模板"
				}
				return "文风参考 · 跨书复制与全局模板"
			}).Style(a.uiHeading(), s.Grow(1))
			m.Button("关闭").OnClick(func() { a.TemplateSyncOpen.Set(false) })
		})

		m.ScrollView().Style(s.Grow(1), s.MaxHeight(460), s.Width(s.Fill)).Children(func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
				// Section 1: Global Templates
				m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
					m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						m.Text("全局模板库（跨小说通用，保存在本机用户配置目录）").Style(a.uiCaption(), s.FontWeight(s.Bold), s.Grow(1))
						m.Button("将当前小说条目存为全局模板").OnClick(func() { a.SaveCurrentToGlobalTemplates() }).Style(a.uiSmall())
					})
					m.Dynamic(func() {
						items := a.TemplateGlobalItems.Get()
						if len(items) == 0 {
							m.Text("全局模板库为空。").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							return
						}
						m.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
							for i, item := range items {
								idx := i
								it := item
								prefix := "☐ "
								if it.Selected {
									prefix = "☑ "
								}
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Padding(6, 8), s.Radius(6), s.Background(a.colors.BgCard)).Children(func() {
									m.Button(prefix + it.Title).OnClick(func() {
										cur := slices.Clone(a.TemplateGlobalItems.Peek())
										cur[idx].Selected = !cur[idx].Selected
										a.TemplateGlobalItems.Set(cur)
									}).Style(a.contentFontStyle(), s.FontWeight(s.Semibold), s.Grow(1), s.Justify(s.Start))
									m.Badge(it.Meta)
									m.Button("移除").OnClick(func() { a.DeleteGlobalTemplateItem(idx) }).Style(a.uiSmall(), s.TextColor(a.colors.AccentWarning))
								})
							}
						})
					})
					m.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
						m.PrimaryButton("导入选中全局模板到当前小说").OnClick(func() { a.ImportSelectedTemplates(true) })
					})
				})

				// Section 2: Cross-Book Copy
				m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
					m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						m.Text("从工作区内其他小说复制").Style(a.uiCaption(), s.FontWeight(s.Bold), s.Grow(1))
						m.Dynamic(func() {
							_ = a.Books.Get()
							_ = a.CurrentBookDir.Get()
							titles := a.otherBookTitles()
							if len(titles) == 0 {
								m.Text("工作区暂无其他小说").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								return
							}
							m.Select(a.TemplateSourceBook, titles).Label("来源小说").Style(s.Width(220)).OnChange(func() {
								a.loadBookTemplateChoices(a.TemplateSyncKind.Peek(), a.TemplateSourceBook.Peek())
							})
						})
					})
					m.Dynamic(func() {
						items := a.TemplateBookItems.Get()
						if len(items) == 0 {
							m.Text("所选小说暂无可复制条目。").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							return
						}
						m.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
							for i, item := range items {
								idx := i
								it := item
								prefix := "☐ "
								if it.Selected {
									prefix = "☑ "
								}
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Padding(6, 8), s.Radius(6), s.Background(a.colors.BgCard)).Children(func() {
									m.Button(prefix + it.Title).OnClick(func() {
										cur := slices.Clone(a.TemplateBookItems.Peek())
										cur[idx].Selected = !cur[idx].Selected
										a.TemplateBookItems.Set(cur)
									}).Style(a.contentFontStyle(), s.FontWeight(s.Semibold), s.Grow(1), s.Justify(s.Start))
									m.Badge(it.Meta)
								})
							}
						})
					})
					m.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
						m.PrimaryButton("复制选中条目到当前小说").OnClick(func() { a.ImportSelectedTemplates(false) })
					})
				})
			})
		})
	})
}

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

type ExtractedRuleItem struct {
	Item     model.Rule
	Selected bool
}

type TemplateChoiceItem struct {
	ID       string
	Title    string
	Meta     string
	Body     string
	Selected bool
	Rule     model.Rule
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
// Unified Rules View (`📋 规则管理`)
// ============================================================================

func ruleScopeToLabel(scope model.RuleScope) string {
	if scope == model.RuleScopeCrossChapter {
		return "跨章规则"
	}
	return "章内规则"
}

func ruleScopeShortLabel(scope model.RuleScope) string {
	if scope == model.RuleScopeCrossChapter {
		return "跨章"
	}
	return "章内"
}

func labelToRuleScope(lbl string) model.RuleScope {
	if lbl == "跨章规则" || lbl == "跨章" {
		return model.RuleScopeCrossChapter
	}
	return model.RuleScopeChapter
}

func ruleSeverityToLabel(sev string) string {
	if sev == "high" {
		return "高危"
	}
	return "提醒"
}

func labelToRuleSeverity(lbl string) string {
	if lbl == "高危" {
		return "high"
	}
	return "warn"
}

func (a *App) selectRuleByID(id string) {
	a.SelectedRuleID.Set(id)
	a.RuleEditing.Set(false)
	a.ruleEditBase = model.Rule{}
	for _, r := range a.Rules.Peek() {
		if r.ID == id {
			a.ruleEditBase = r
			a.RuleFormTitle.Set(r.Title)
			a.RuleFormScope.Set(ruleScopeToLabel(r.EffectiveScope()))
			a.RuleFormCategory.Set(r.Category)
			a.RuleFormSeverity.Set(ruleSeverityToLabel(r.Severity))
			a.RuleFormEnabled.Set(r.Enabled)
			a.RuleFormSource.Set(r.SourceNote)
			a.RuleFormDesc.Set(r.Description)
			return
		}
	}
	a.RuleFormTitle.Set("")
	a.RuleFormScope.Set("章内规则")
	a.RuleFormCategory.Set("")
	a.RuleFormSeverity.Set("提醒")
	a.RuleFormEnabled.Set(true)
	a.RuleFormSource.Set("")
	a.RuleFormDesc.Set("")
}

func (a *App) selectedRuleIndex() int {
	id := a.SelectedRuleID.Peek()
	for i, r := range a.Rules.Peek() {
		if r.ID == id {
			return i
		}
	}
	return -1
}

func (a *App) CreateRule() {
	book := a.currentBook()
	if book == nil {
		return
	}
	a.localWrites.Lock()
	defer a.localWrites.Unlock()
	list, err := a.Repo.LoadRules(book.DirName)
	if err != nil {
		a.toast("读取规则失败: " + err.Error())
		return
	}
	scope := model.RuleScopeChapter
	cat := "叙事文风"
	if a.RuleScopeFilter.Peek() == "跨章规则" {
		scope = model.RuleScopeCrossChapter
		cat = "跨章逻辑"
	}
	id := "rule_" + shortID()
	item := model.Rule{
		ID:          id,
		Title:       fmt.Sprintf("新创作规则 %d", len(list)+1),
		Scope:       scope,
		Category:    cat,
		Severity:    "warn",
		Enabled:     true,
		Description: "请填写期望遵循的文风规范、避坑要求或跨章检查标准。",
	}
	list = append(list, item)
	if err := a.Repo.SaveRules(book.DirName, list); err != nil {
		a.toast("新增规则失败: " + err.Error())
		return
	}
	a.Rules.Set(list)
	a.selectRuleByID(id)
	a.RuleEditing.Set(true)
	a.toast("已新增规则")
}

func (a *App) SaveSelectedRule() {
	book := a.currentBook()
	base := a.ruleEditBase
	if book == nil || base.ID == "" || base.ID != a.SelectedRuleID.Peek() {
		return
	}
	draft := model.Rule{
		ID:          base.ID,
		Title:       strings.TrimSpace(a.RuleFormTitle.Peek()),
		Scope:       labelToRuleScope(a.RuleFormScope.Peek()),
		Category:    strings.TrimSpace(a.RuleFormCategory.Peek()),
		Severity:    labelToRuleSeverity(a.RuleFormSeverity.Peek()),
		Enabled:     a.RuleFormEnabled.Peek(),
		SourceNote:  strings.TrimSpace(a.RuleFormSource.Peek()),
		Description: strings.TrimSpace(a.RuleFormDesc.Peek()),
	}
	if draft.Title == "" {
		a.toast("规则标题不能为空")
		return
	}
	base.Title = strings.TrimSpace(base.Title)
	base.Category = strings.TrimSpace(base.Category)
	base.SourceNote = strings.TrimSpace(base.SourceNote)
	base.Description = strings.TrimSpace(base.Description)
	if draft.Category == "" && draft.Category != base.Category {
		draft.Category = "叙事文风"
		if draft.Scope == model.RuleScopeCrossChapter {
			draft.Category = "跨章逻辑"
		}
	}

	a.localWrites.Lock()
	defer a.localWrites.Unlock()
	list, err := a.Repo.LoadRules(book.DirName)
	if err != nil {
		a.toast("读取规则失败: " + err.Error())
		return
	}
	idx := slices.IndexFunc(list, func(r model.Rule) bool { return r.ID == base.ID })
	if idx < 0 {
		a.toast("这条规则已在外部删除，本地编辑仍保留在表单中")
		return
	}
	current := list[idx]
	if !mergeRuleField(base.Title, draft.Title, &current.Title) ||
		!mergeRuleField(base.Scope, draft.Scope, &current.Scope) ||
		!mergeRuleField(base.Category, draft.Category, &current.Category) ||
		!mergeRuleField(base.Severity, draft.Severity, &current.Severity) ||
		!mergeRuleField(base.Enabled, draft.Enabled, &current.Enabled) ||
		!mergeRuleField(base.SourceNote, draft.SourceNote, &current.SourceNote) ||
		!mergeRuleField(base.Description, draft.Description, &current.Description) {
		a.toast("同一个规则字段已在外部修改，本地编辑仍保留在表单中")
		return
	}
	list[idx] = current
	if err := a.Repo.SaveRules(book.DirName, list); err != nil {
		a.toast("保存规则失败: " + err.Error())
		return
	}
	a.Rules.Set(list)
	a.selectRuleByID(current.ID)
	a.toast("已保存规则「" + current.Title + "」")
}

func mergeRuleField[T comparable](base, draft T, current *T) bool {
	if draft == base {
		return true
	}
	if *current != base && *current != draft {
		return false
	}
	*current = draft
	return true
}

func (a *App) DeleteSelectedRule() {
	book := a.currentBook()
	id := a.SelectedRuleID.Peek()
	if book == nil || id == "" {
		return
	}
	a.localWrites.Lock()
	defer a.localWrites.Unlock()
	list, err := a.Repo.LoadRules(book.DirName)
	if err != nil {
		a.toast("读取规则失败: " + err.Error())
		return
	}
	idx := slices.IndexFunc(list, func(r model.Rule) bool { return r.ID == id })
	if idx < 0 {
		a.Rules.Set(list)
		a.selectRuleByID("")
		return
	}
	removed := list[idx]
	list = slices.Delete(list, idx, idx+1)
	if err := a.Repo.SaveRules(book.DirName, list); err != nil {
		a.toast("删除规则失败: " + err.Error())
		return
	}
	a.Rules.Set(list)
	if len(list) > 0 {
		a.selectRuleByID(list[0].ID)
	} else {
		a.selectRuleByID("")
	}
	a.toast("已删除规则「" + removed.Title + "」")
}

func (a *App) ExtractRulesFromSource() {
	book := a.currentBook()
	src := strings.TrimSpace(a.RuleExtractSource.Peek())
	if book == nil || src == "" {
		a.toast("请先粘贴用于提炼规则的素材文本")
		return
	}
	note := strings.TrimSpace(a.RuleExtractNote.Peek())
	prov := a.activeProvider()
	req := ai.BuildExtractRulesPrompt(book, src, note)

	call := a.startAICallForBook()
	a.RuleExtractBusy.Set(true)
	a.RuleExtractError.Set("")
	a.RuleExtractPreview.Set(nil)

	go func() {
		var sb strings.Builder
		err := prov.StreamChat(call.ctx, req, func(tok string) { sb.WriteString(tok) })
		a.postAI(call, true, func() {
			a.RuleExtractBusy.Set(false)
			if err != nil {
				a.RuleExtractError.Set("AI 提炼失败：" + err.Error())
				return
			}
			items, parseErr := ai.ParseExtractedRules(sb.String())
			if parseErr != nil {
				a.RuleExtractError.Set("解析 AI 提炼结果失败：" + parseErr.Error())
				return
			}
			wrapped := make([]ExtractedRuleItem, len(items))
			for i, it := range items {
				it.SourceNote = note
				wrapped[i] = ExtractedRuleItem{Item: it, Selected: true}
			}
			a.RuleExtractPreview.Set(wrapped)
		})
	}()
}

func (a *App) ApplyExtractedRules() {
	book := a.currentBook()
	if book == nil {
		return
	}
	preview := a.RuleExtractPreview.Peek()
	var selected []model.Rule
	for _, p := range preview {
		if p.Selected {
			selected = append(selected, p.Item)
		}
	}
	if len(selected) == 0 {
		a.toast("请至少勾选一条要应用的规则")
		return
	}
	a.localWrites.Lock()
	defer a.localWrites.Unlock()
	list, err := a.Repo.LoadRules(book.DirName)
	if err != nil {
		a.toast("读取规则失败: " + err.Error())
		return
	}
	merged, added := store.MergeRules(list, selected, func() string {
		return "rule_" + shortID()
	})
	if added == 0 {
		a.toast("所选规则在当前小说中已存在")
		return
	}
	if err := a.Repo.SaveRules(book.DirName, merged); err != nil {
		a.toast("保存提炼规则失败: " + err.Error())
		return
	}
	a.Rules.Set(merged)
	a.selectRuleByID(merged[len(merged)-1].ID)
	a.RuleExtractPreview.Set(nil)
	a.RuleExtractOpen.Set(false)
	a.toast(fmt.Sprintf("已成功应用 %d 条 AI 提炼的规则", added))
}

func (a *App) rulesView() {
	a.masterDetailShell(
		"创作规则与避坑规范",
		"统一管理文风规范与雷点规避，按「章内规则 / 跨章规则」分别在单章与多章检查中生效；支持 AI 提炼、自定义、全局模板与跨书复制",
		func() {
			m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				m.Button("📋 跨书复制 / 全局模板").OnClick(func() { a.OpenTemplateSyncDialog() })
				m.Button("✦ AI 提炼规则").OnClick(func() { a.RuleExtractOpen.Update(func(v bool) bool { return !v }) })
				m.PrimaryButton("＋ 新增规则").OnClick(func() { a.CreateRule() })
			})
		},
		func() {
			m.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				m.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, f := range []string{"全部", "章内规则", "跨章规则"} {
						filter := f
						m.Button(filter).OnClick(func() {
							a.RuleScopeFilter.Set(filter)
						}).Style(
							a.uiSmall(),
							s.Padding(4, 10),
							s.Radius(6),
							s.Dynamic(func() s.Attr {
								if a.RuleScopeFilter.Get() == filter {
									return s.Of(s.Background(a.colors.HighlightBg), s.BorderWidth(1), s.BorderColor(a.colors.AccentPrimary), s.TextColor(a.colors.AccentPrimary), s.FontWeight(s.Bold))
								}
								return s.Of(s.Background(a.colors.BgBase), s.TextColor(a.colors.TextSecondary))
							}),
						)
					}
				})

				m.Dynamic(func() {
					selID := a.SelectedRuleID.Get()
					scopeFilter := a.RuleScopeFilter.Get()
					list := a.Rules.Get()
					var filtered []model.Rule
					for _, r := range list {
						if scopeFilter == "章内规则" && r.EffectiveScope() != model.RuleScopeChapter {
							continue
						}
						if scopeFilter == "跨章规则" && r.EffectiveScope() != model.RuleScopeCrossChapter {
							continue
						}
						filtered = append(filtered, r)
					}
					if len(filtered) == 0 {
						m.Text("当前筛选条件下暂无规则，可点击右上角「＋ 新增规则」「✦ AI 提炼规则」或从「全局模板」导入。").Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
						return
					}
					m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
						for _, r := range filtered {
							rRef := r
							active := rRef.ID == selID
							statusText := "已停用"
							if rRef.Enabled {
								statusText = ruleSeverityToLabel(rRef.Severity)
							}
							m.Button("").OnClick(func() {
								a.selectRuleByID(rRef.ID)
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
										m.Badge(ruleScopeShortLabel(rRef.EffectiveScope())).Style(s.NoShrink(true))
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
			})
		},
		func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				m.Show(a.RuleExtractOpen.Get, func() {
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase), s.BorderColor(a.colors.AccentPrimary)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text("✦ 从素材文本 AI 提炼规则（自动区分章内 / 跨章）").Style(a.uiHeading(), s.Grow(1))
							m.Button("收起").OnClick(func() { a.RuleExtractOpen.Set(false) }).Style(a.uiSmall())
						})
						m.TextInput(a.RuleExtractNote).Placeholder("素材来源备注（例如：起点编辑黄金三章讲座 / 避坑指南）").Style(s.Width(s.Fill), a.inputFontStyle())
						m.TextArea(a.RuleExtractSource).Placeholder("粘贴编辑总结、写作经验、读者反馈、毒点复盘或样章分析文本...").Lines(4, 10).Style(s.Width(s.Fill), a.inputFontStyle())
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Show(a.RuleExtractBusy.Get, func() {
								m.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									m.Spinner()
									m.Text("正在提炼可执行规则与作用域...").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
									m.Button("取消").OnClick(func() { a.CancelAICall() }).Style(a.uiSmall())
								})
							})
							m.Spacer()
							m.PrimaryButton(func() string {
								if a.RuleExtractBusy.Get() {
									return "提炼中…"
								}
								return "开始 AI 提炼"
							}).Disabled(a.RuleExtractBusy.Get).OnClick(func() { a.ExtractRulesFromSource() })
						})
						m.Show(func() bool { return a.RuleExtractError.Get() != "" }, func() {
							m.Text(a.RuleExtractError).Style(a.uiCaption(), s.TextColor(a.colors.AccentWarning)).Selectable()
						})
						m.Dynamic(func() {
							preview := a.RuleExtractPreview.Get()
							if len(preview) == 0 {
								return
							}
							m.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
								m.Text("提炼结果预览（勾选要加入规则库的条目，可点击作用域切换章内/跨章）：").Style(a.uiCaption(), s.FontWeight(s.Bold))
								for i, entry := range preview {
									idx := i
									it := entry
									prefix := "☐ "
									if it.Selected {
										prefix = "☑ "
									}
									m.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle), s.Gap(4)).Children(func() {
										m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
											m.Button(prefix+it.Item.Title).OnClick(func() {
												cur := slices.Clone(a.RuleExtractPreview.Peek())
												cur[idx].Selected = !cur[idx].Selected
												a.RuleExtractPreview.Set(cur)
											}).Style(a.contentFontStyle(), s.FontWeight(s.Bold), s.Grow(1), s.Justify(s.Start))
											m.Button(ruleScopeToLabel(it.Item.EffectiveScope())).Tooltip("点击切换章内/跨章").OnClick(func() {
												cur := slices.Clone(a.RuleExtractPreview.Peek())
												if cur[idx].Item.EffectiveScope() == model.RuleScopeCrossChapter {
													cur[idx].Item.Scope = model.RuleScopeChapter
												} else {
													cur[idx].Item.Scope = model.RuleScopeCrossChapter
												}
												a.RuleExtractPreview.Set(cur)
											}).Style(a.uiSmall())
											m.Badge(ruleSeverityToLabel(it.Item.Severity))
											m.Badge(it.Item.Category)
											m.Button("复制").OnClick(func() {
												a.copyToClipboard(it.Item.Title+"\n"+it.Item.Description, "提炼规则")
											}).Style(a.uiSmall())
										})
										m.Text(it.Item.Description).Style(a.contentFontStyle(), s.TextColor(a.colors.TextSecondary)).Selectable()
									})
								}
								m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
									m.Button("清空预览").OnClick(func() { a.RuleExtractPreview.Set(nil) })
									m.PrimaryButton("✓ 应用选中规则").OnClick(func() { a.ApplyExtractedRules() })
								})
							})
						})
					})
				})

				m.Dynamic(func() {
					idx := a.selectedRuleIndex()
					list := a.Rules.Get()
					editing := a.RuleEditing.Get()
					r := a.ruleEditBase
					if idx >= 0 && idx < len(list) {
						r = list[idx]
					} else if !editing || r.ID == "" {
						m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
							m.Text("请在左侧选择一条规则查看详情。").Style(a.uiBody(), s.TextColor(a.colors.TextSecondary))
						})
						return
					}
					if !editing {
						enabledLabel := "已停用"
						if r.Enabled {
							enabledLabel = "已启用"
						}
						m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
							m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
								m.Text(r.Title).Style(a.uiTitle(), s.Grow(1), s.MinWidth(0)).Selectable()
								m.Button("复制规则").OnClick(func() {
									a.copyToClipboard(fmt.Sprintf("%s（%s｜%s｜%s）\n%s", r.Title, ruleScopeToLabel(r.EffectiveScope()), ruleSeverityToLabel(r.Severity), r.Category, r.Description), "创作规则")
								}).Style(a.uiSmall())
								m.Button("删除").OnClick(func() { a.DeleteSelectedRule() }).Style(a.uiSmall(), s.TextColor(a.colors.AccentWarning))
								m.PrimaryButton("编辑").OnClick(func() {
									a.selectRuleByID(r.ID)
									a.RuleEditing.Set(true)
								})
							})
							m.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
								m.Badge(ruleScopeToLabel(r.EffectiveScope()))
								m.Badge(ruleSeverityToLabel(r.Severity))
								if r.Category != "" {
									m.Badge(r.Category)
								}
								m.Badge(enabledLabel)
							})
							if r.SourceNote != "" {
								m.Text("来源备注："+r.SourceNote).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary)).Selectable()
							}
							m.Column().Style(s.Width(s.Fill), s.Padding(12), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle)).Children(func() {
								a.markdownViewer(func() string { return r.Description }, "暂无规则细则，点击右上角「编辑」补充。")
							})
						})
						return
					}

					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text("编辑规则："+r.Title).Style(a.uiHeading(), s.Grow(1)).Selectable()
							m.Button("取消").OnClick(func() {
								a.selectRuleByID(r.ID)
								if a.selectedRuleIndex() < 0 {
									a.refreshMasterDetailSelections()
								}
							}).Style(a.uiSmall())
							m.PrimaryButton("保存修改").OnClick(func() { a.SaveSelectedRule() })
						})
						m.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
							m.Column().Style(s.Grow(1), s.MinWidth(160), s.Gap(4)).Children(func() {
								m.Text("规则标题").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								m.TextInput(a.RuleFormTitle).Style(s.Width(s.Fill), a.inputFontStyle())
							})
							m.Column().Style(s.Width(130), s.Gap(4)).Children(func() {
								m.Text("规则作用域").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								m.Select(a.RuleFormScope, []string{"章内规则", "跨章规则"}).Label("规则作用域").Style(s.Width(s.Fill))
							})
							m.Column().Style(s.Width(140), s.Gap(4)).Children(func() {
								m.Text("分类").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								m.TextInput(a.RuleFormCategory).Style(s.Width(s.Fill), a.inputFontStyle())
							})
							m.Column().Style(s.Width(110), s.Gap(4)).Children(func() {
								m.Text("重要程度").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
								m.Select(a.RuleFormSeverity, []string{"高危", "提醒"}).Label("重要程度").Style(s.Width(s.Fill))
							})
						})
						m.Checkbox(a.RuleFormEnabled, "在「✦ 作品检查」中启用本规则（章内规则用于单章检查，跨章规则用于多章检查）")
						m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							m.Text("素材来源备注（可选）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							m.TextInput(a.RuleFormSource).Style(s.Width(s.Fill), a.inputFontStyle())
						})
						m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							m.Text("可执行规则细则与避坑说明").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							m.TextArea(a.RuleFormDesc).Lines(7, 16).Style(s.Width(s.Fill), a.inputFontStyle())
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

func (a *App) OpenTemplateSyncDialog() {
	a.refreshGlobalTemplateChoices()
	otherTitles := a.otherBookTitles()
	if len(otherTitles) > 0 {
		a.TemplateSourceBook.Set(otherTitles[0])
		a.loadBookTemplateChoices(otherTitles[0])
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

func ruleTemplateMeta(it model.Rule) string {
	return ruleScopeShortLabel(it.EffectiveScope()) + " · " + ruleSeverityToLabel(it.Severity) + " · " + it.Category
}

func (a *App) refreshGlobalTemplateChoices() {
	dir := a.globalTemplateDir()
	var items []TemplateChoiceItem
	list, err := store.LoadGlobalRuleTemplates(dir)
	if err == nil {
		for _, it := range list {
			items = append(items, TemplateChoiceItem{
				ID:       it.ID,
				Title:    it.Title,
				Meta:     ruleTemplateMeta(it),
				Body:     it.Description,
				Selected: true,
				Rule:     it,
			})
		}
	}
	a.TemplateGlobalItems.Set(items)
}

func (a *App) loadBookTemplateChoices(bookTitle string) {
	dirName := a.bookDirByTitle(bookTitle)
	if dirName == "" {
		a.TemplateBookItems.Set(nil)
		return
	}
	var items []TemplateChoiceItem
	list, err := a.Repo.LoadRules(dirName)
	if err == nil {
		for _, it := range list {
			items = append(items, TemplateChoiceItem{
				ID:       it.ID,
				Title:    it.Title,
				Meta:     ruleTemplateMeta(it),
				Body:     it.Description,
				Selected: true,
				Rule:     it,
			})
		}
	}
	a.TemplateBookItems.Set(items)
}

func (a *App) ImportSelectedTemplates(fromGlobal bool) {
	book := a.currentBook()
	if book == nil {
		return
	}
	var choices []TemplateChoiceItem
	if fromGlobal {
		choices = a.TemplateGlobalItems.Peek()
	} else {
		choices = a.TemplateBookItems.Peek()
	}
	var src []model.Rule
	for _, ch := range choices {
		if ch.Selected {
			src = append(src, ch.Rule)
		}
	}
	if len(src) == 0 {
		a.toast("请先勾选要导入的规则")
		return
	}
	a.localWrites.Lock()
	defer a.localWrites.Unlock()
	list, err := a.Repo.LoadRules(book.DirName)
	if err != nil {
		a.toast("读取规则失败: " + err.Error())
		return
	}
	merged, added := store.MergeRules(list, src, func() string {
		return "rule_" + shortID()
	})
	if added == 0 {
		a.toast("所选条目在当前小说中均已存在")
		return
	}
	if err := a.Repo.SaveRules(book.DirName, merged); err != nil {
		a.toast("导入失败: " + err.Error())
		return
	}
	a.Rules.Set(merged)
	a.selectRuleByID(merged[len(merged)-1].ID)
	a.toast(fmt.Sprintf("已导入 %d 条规则", added))
}

func (a *App) SaveCurrentToGlobalTemplates() {
	dir := a.globalTemplateDir()
	if dir == "" {
		a.toast("未找到用户模板目录")
		return
	}
	existing, err := store.LoadGlobalRuleTemplates(dir)
	if err != nil {
		a.toast("读取全局模板失败: " + err.Error())
		return
	}
	merged, added := store.MergeRules(existing, a.Rules.Peek(), func() string {
		return "tpl_rule_" + shortID()
	})
	if err := store.SaveGlobalRuleTemplates(dir, merged); err != nil {
		a.toast("保存全局模板失败: " + err.Error())
		return
	}
	a.refreshGlobalTemplateChoices()
	a.toast(fmt.Sprintf("已将本书规则保存到全局模板库（新增 %d 条）", added))
}

func (a *App) DeleteGlobalTemplateItem(idx int) {
	dir := a.globalTemplateDir()
	if dir == "" {
		return
	}
	list, err := store.LoadGlobalRuleTemplates(dir)
	if err != nil || idx < 0 || idx >= len(list) {
		return
	}
	list = slices.Delete(list, idx, idx+1)
	if err := store.SaveGlobalRuleTemplates(dir, list); err != nil {
		a.toast("删除全局模板失败: " + err.Error())
		return
	}
	a.refreshGlobalTemplateChoices()
	a.toast("已从全局模板库移除")
}

func (a *App) templateSyncDialog() {
	m.Dialog(a.TemplateSyncOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(880))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			m.Text("创作规则 · 跨书复制与全局模板").Style(a.uiHeading(), s.Grow(1))
			m.Button("关闭").OnClick(func() { a.TemplateSyncOpen.Set(false) })
		})

		m.ScrollView().Style(s.Grow(1), s.MinHeight(400), s.MaxHeight(620), s.Width(s.Fill)).Children(func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
				// Section 1: Global Templates
				m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
					m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						m.Text("全局模板库（跨小说通用，保存在本机用户配置目录）").Style(a.uiCaption(), s.FontWeight(s.Bold), s.Grow(1))
						m.Button("将当前小说规则存为全局模板").OnClick(func() { a.SaveCurrentToGlobalTemplates() }).Style(a.uiSmall())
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
									m.Button(prefix+it.Title).OnClick(func() {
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
								a.loadBookTemplateChoices(a.TemplateSourceBook.Peek())
							})
						})
					})
					m.Dynamic(func() {
						items := a.TemplateBookItems.Get()
						if len(items) == 0 {
							m.Text("所选小说暂无可复制规则。").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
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
									m.Button(prefix+it.Title).OnClick(func() {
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
						m.PrimaryButton("复制选中规则到当前小说").OnClick(func() { a.ImportSelectedTemplates(false) })
					})
				})
			})
		})
	})
}

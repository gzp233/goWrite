package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/ai"
	"github.com/gzp233/goWrite/internal/model"
)

func (a *App) reindexBook(bookDir string) {
	if a.Index != nil && bookDir != "" {
		_ = a.Index.Rebuild(a.Repo, bookDir)
	}
}

func (a *App) syncMasterDetailSelections() {
	chars := a.Characters.Peek()
	if len(chars) > 0 {
		a.selectCharacterByID(chars[0].ID)
	} else {
		a.selectCharacterByID("")
	}
	worlds := a.WorldEntries.Peek()
	if len(worlds) > 0 {
		a.selectWorldByID(worlds[0].ID)
	} else {
		a.selectWorldByID("")
	}
	fss := a.Foreshadows.Peek()
	if len(fss) > 0 {
		a.selectForeshadowByID(fss[0].ID)
	} else {
		a.selectForeshadowByID("")
	}
	tls := a.Timeline.Peek()
	if len(tls) > 0 {
		a.selectTimelineByID(tls[0].ID)
	} else {
		a.selectTimelineByID("")
	}
	rules := a.Rules.Peek()
	if len(rules) > 0 {
		a.selectRuleByID(rules[0].ID)
	} else {
		a.selectRuleByID("")
	}
}

func (a *App) refreshMasterDetailSelections() {
	if !a.CharDialogOpen.Peek() {
		chars := a.Characters.Peek()
		cur := a.SelectedCharID.Peek()
		if cur != "" && slices.ContainsFunc(chars, func(c *model.Character) bool { return c.ID == cur }) {
			a.selectCharacterByID(cur)
		} else if len(chars) > 0 {
			a.selectCharacterByID(chars[0].ID)
		} else {
			a.selectCharacterByID("")
		}
	}
	if !a.WorldDialogOpen.Peek() {
		worlds := a.WorldEntries.Peek()
		cur := a.SelectedWorldID.Peek()
		if cur != "" && slices.ContainsFunc(worlds, func(w *model.WorldEntry) bool { return w.ID == cur }) {
			a.selectWorldByID(cur)
		} else if len(worlds) > 0 {
			a.selectWorldByID(worlds[0].ID)
		} else {
			a.selectWorldByID("")
		}
	}
	if !a.FSDialogOpen.Peek() {
		fss := a.Foreshadows.Peek()
		cur := a.SelectedForeshadowID.Peek()
		if cur != "" && slices.ContainsFunc(fss, func(f model.Foreshadowing) bool { return f.ID == cur }) {
			a.selectForeshadowByID(cur)
		} else if len(fss) > 0 {
			a.selectForeshadowByID(fss[0].ID)
		} else {
			a.selectForeshadowByID("")
		}
	}
	if !a.TimelineEditing.Peek() {
		tls := a.Timeline.Peek()
		cur := a.SelectedTimelineID.Peek()
		if cur != "" && slices.ContainsFunc(tls, func(t model.TimelineEvent) bool { return t.ID == cur }) {
			a.selectTimelineByID(cur)
		} else if len(tls) > 0 {
			a.selectTimelineByID(tls[0].ID)
		} else {
			a.selectTimelineByID("")
		}
	}
	if !a.RuleEditing.Peek() {
		rules := a.Rules.Peek()
		cur := a.SelectedRuleID.Peek()
		if cur != "" && slices.ContainsFunc(rules, func(r model.Rule) bool { return r.ID == cur }) {
			a.selectRuleByID(cur)
		} else if len(rules) > 0 {
			a.selectRuleByID(rules[0].ID)
		} else {
			a.selectRuleByID("")
		}
	}
}

func splitCSV(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == '、'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (a *App) chapterSelectLabels() ([]string, map[string]string) {
	chs := a.Chapters.Peek()
	labels := make([]string, 0, len(chs))
	byLabel := make(map[string]string, len(chs))
	for _, ch := range chs {
		lbl := fmt.Sprintf("%s · %s", a.chapterDisplayNum(ch.ID), ch.Title)
		labels = append(labels, lbl)
		byLabel[lbl] = ch.ID
	}
	return labels, byLabel
}

func (a *App) chapterSelectLabelByID(id string) string {
	for _, ch := range a.Chapters.Peek() {
		if ch.ID == id {
			return fmt.Sprintf("%s · %s", a.chapterDisplayNum(ch.ID), ch.Title)
		}
	}
	return ""
}

// ============================================================================
// 1. Characters Master-Detail (Read-only Detail + Modal Create/Edit + AI)
// ============================================================================

func (a *App) selectCharacterByID(id string) {
	a.SelectedCharID.Set(id)
	a.CharAIError.Set("")
	a.populateCharacterForm(a.selectedCharacter())
}

func (a *App) populateCharacterForm(found *model.Character) {
	if found == nil {
		a.CharFormName.Set("")
		a.CharFormRealm.Set("")
		a.CharFormTags.Set("")
		a.CharFormWeapons.Set("")
		a.CharFormState.Set("")
		a.CharFormBio.Set("")
		a.CharFormLinkedChapter.Set(false)
		return
	}
	a.CharFormName.Set(found.Name)
	a.CharFormRealm.Set(found.Realm)
	a.CharFormTags.Set(strings.Join(found.Tags, "、"))
	a.CharFormWeapons.Set(strings.Join(found.Weapons, "、"))
	a.CharFormState.Set(found.CurrentState)
	a.CharFormBio.Set(found.Bio)
	a.refreshCharChapterLink()
}

func (a *App) refreshCharChapterLink() {
	id := a.SelectedCharID.Peek()
	ch := a.currentChapter()
	linked := false
	if id != "" && ch != nil {
		linked = slices.Contains(ch.Characters, id)
	}
	a.CharFormLinkedChapter.Set(linked)
	if ch != nil {
		a.CharNewStateChapter.Set(a.chapterSelectLabelByID(ch.ID))
	}
}

func (a *App) selectedCharacter() *model.Character {
	id := a.SelectedCharID.Peek()
	for _, c := range a.Characters.Peek() {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (a *App) OpenCreateCharacterDialog() {
	a.CharDialogMode.Set("create")
	a.CharFormName.Set("")
	a.CharFormRealm.Set("")
	a.CharFormTags.Set("配角")
	a.CharFormWeapons.Set("")
	a.CharFormState.Set("")
	a.CharFormBio.Set("")
	a.CharFormLinkedChapter.Set(a.currentChapter() != nil)
	a.CharDialogOpen.Set(true)
}

func (a *App) OpenEditCharacterDialog() {
	c := a.selectedCharacter()
	if c == nil {
		return
	}
	a.CharDialogMode.Set("edit")
	a.populateCharacterForm(c)
	a.CharDialogOpen.Set(true)
}

func (a *App) SubmitCharacterDialog() bool {
	if a.CharDialogMode.Peek() == "create" {
		book := a.currentBook()
		if book == nil {
			return false
		}
		name := strings.TrimSpace(a.CharFormName.Peek())
		if name == "" {
			a.toast("角色姓名不能为空")
			return false
		}
		id := "char_" + shortID()
		ch := a.currentChapter()
		chID := ""
		seq := len(book.OrderedChapterIDs())
		if ch != nil {
			chID = ch.ID
			seq = book.ChapterOrderMap()[ch.ID]
		}
		stateText := strings.TrimSpace(a.CharFormState.Peek())
		var stateLog []model.StateLogEntry
		if stateText != "" {
			stateLog = []model.StateLogEntry{{ChapterID: chID, ChapterSeq: seq, Label: stateText}}
		}
		c := &model.Character{
			ID:           id,
			FileName:     id + ".md",
			Name:         name,
			Realm:        strings.TrimSpace(a.CharFormRealm.Peek()),
			Tags:         splitCSV(a.CharFormTags.Peek()),
			Weapons:      splitCSV(a.CharFormWeapons.Peek()),
			CurrentState: stateText,
			Bio:          strings.TrimSpace(a.CharFormBio.Peek()),
			StateLog:     stateLog,
		}
		if err := a.Repo.SaveCharacter(book.DirName, c); err != nil {
			a.toast("创建角色失败: " + err.Error())
			return false
		}
		if ch != nil && a.CharFormLinkedChapter.Peek() && !slices.Contains(ch.Characters, c.ID) {
			ch.Characters = append(ch.Characters, c.ID)
			_ = a.Repo.SaveChapter(book.DirName, ch)
			a.Chapters.Set(slices.Clone(a.Chapters.Peek()))
		}
		chars := append(slices.Clone(a.Characters.Peek()), c)
		a.Characters.Set(chars)
		a.selectCharacterByID(c.ID)
		a.reindexBook(book.DirName)
		a.CharDialogOpen.Set(false)
		a.toast("已创建角色「" + c.Name + "」")
		return true
	}
	if a.SaveSelectedCharacter() {
		a.CharDialogOpen.Set(false)
		return true
	}
	return false
}

func (a *App) CreateCharacter() {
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
		seq = book.ChapterOrderMap()[ch.ID]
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
	if err := a.Repo.SaveCharacter(book.DirName, c); err != nil {
		a.toast("创建角色失败: " + err.Error())
		return
	}
	chars = append(chars, c)
	a.Characters.Set(chars)
	a.selectCharacterByID(c.ID)
	a.reindexBook(book.DirName)
	a.toast("已创建角色「" + c.Name + "」")
}

func (a *App) SaveSelectedCharacter() bool {
	book := a.currentBook()
	c := a.selectedCharacter()
	if book == nil || c == nil {
		return false
	}
	name := strings.TrimSpace(a.CharFormName.Peek())
	if name == "" {
		a.toast("角色姓名不能为空")
		return false
	}
	c.Name = name
	c.Realm = strings.TrimSpace(a.CharFormRealm.Peek())
	c.Tags = splitCSV(a.CharFormTags.Peek())
	c.Weapons = splitCSV(a.CharFormWeapons.Peek())
	c.CurrentState = strings.TrimSpace(a.CharFormState.Peek())
	c.Bio = strings.TrimSpace(a.CharFormBio.Peek())
	if err := a.Repo.SaveCharacter(book.DirName, c); err != nil {
		a.toast("保存角色失败: " + err.Error())
		return false
	}

	if ch := a.currentChapter(); ch != nil {
		wantLink := a.CharFormLinkedChapter.Peek()
		hasLink := slices.Contains(ch.Characters, c.ID)
		if wantLink != hasLink {
			if wantLink {
				ch.Characters = append(ch.Characters, c.ID)
			} else {
				ch.Characters = slices.DeleteFunc(ch.Characters, func(id string) bool { return id == c.ID })
			}
			_ = a.Repo.SaveChapter(book.DirName, ch)
			a.Chapters.Set(slices.Clone(a.Chapters.Peek()))
		}
	}

	a.Characters.Set(slices.Clone(a.Characters.Peek()))
	a.reindexBook(book.DirName)
	a.toast("已保存角色「" + c.Name + "」")
	return true
}

func (a *App) DeleteSelectedCharacter() {
	book := a.currentBook()
	c := a.selectedCharacter()
	if book == nil || c == nil {
		return
	}
	fileName := c.FileName
	if fileName == "" {
		fileName = c.ID + ".md"
	}
	if err := a.Repo.DeleteCharacter(book.DirName, fileName); err != nil {
		a.toast("删除角色失败: " + err.Error())
		return
	}
	chars := slices.DeleteFunc(slices.Clone(a.Characters.Peek()), func(item *model.Character) bool {
		return item.ID == c.ID
	})
	a.Characters.Set(chars)
	if a.Index != nil {
		_ = a.Index.DeleteDoc(book.DirName + ":char:" + c.ID)
	}
	if len(chars) > 0 {
		a.selectCharacterByID(chars[0].ID)
	} else {
		a.selectCharacterByID("")
	}
	a.CharDialogOpen.Set(false)
	a.toast("已删除角色「" + c.Name + "」")
}

func (a *App) AppendSelectedCharStateLog() {
	book := a.currentBook()
	c := a.selectedCharacter()
	if book == nil || c == nil {
		return
	}
	lbl := strings.TrimSpace(a.CharNewStateText.Peek())
	if lbl == "" {
		return
	}
	_, byLabel := a.chapterSelectLabels()
	chID := byLabel[a.CharNewStateChapter.Peek()]
	if chID == "" {
		if ch := a.currentChapter(); ch != nil {
			chID = ch.ID
		}
	}
	seq := book.ChapterOrderMap()[chID]
	c.StateLog = append(c.StateLog, model.StateLogEntry{
		ChapterID:  chID,
		ChapterSeq: seq,
		Label:      lbl,
		UpdatedAt:  time.Now().Format(time.RFC3339),
	})
	c.CurrentState = lbl
	a.CharFormState.Set(lbl)
	if err := a.Repo.SaveCharacter(book.DirName, c); err != nil {
		a.toast("保存状态日志失败: " + err.Error())
		return
	}
	a.Characters.Set(slices.Clone(a.Characters.Peek()))
	a.CharNewStateText.Set("")
	a.reindexBook(book.DirName)
	a.toast("已追加角色「" + c.Name + "」的状态记录")
}

func (a *App) DeleteSelectedCharStateLog(idx int) {
	book := a.currentBook()
	c := a.selectedCharacter()
	if book == nil || c == nil || idx < 0 || idx >= len(c.StateLog) {
		return
	}
	c.StateLog = slices.Delete(c.StateLog, idx, idx+1)
	if err := a.Repo.SaveCharacter(book.DirName, c); err != nil {
		a.toast("删除状态记录失败: " + err.Error())
		return
	}
	a.Characters.Set(slices.Clone(a.Characters.Peek()))
	a.reindexBook(book.DirName)
	a.toast("已移除该条状态记录")
}

func (a *App) GenerateAICharacter() {
	book := a.currentBook()
	if book == nil {
		return
	}
	instruction := strings.TrimSpace(a.CharAIPrompt.Peek())
	if instruction == "" {
		instruction = "设计一位性格鲜明、与当前故事冲突强相关的重要角色。"
	}
	var base *model.Character
	if a.CharAIMode.Peek() == "expand" {
		base = a.selectedCharacter()
	}
	prov := a.activeProvider()
	req := ai.BuildCharacterGenPrompt(book, a.Characters.Peek(), a.WorldEntries.Peek(), base, instruction)

	call := a.startAICallForBook()
	a.CharAIBusy.Set(true)
	a.CharAIError.Set("")
	a.CharAIPreview.Set(nil)

	go func() {
		var sb strings.Builder
		err := prov.StreamChat(call.ctx, req, func(tok string) { sb.WriteString(tok) })
		a.postAI(call, true, func() {
			a.CharAIBusy.Set(false)
			if err != nil {
				a.CharAIError.Set("AI 生成失败：" + err.Error())
				return
			}
			parsed, parseErr := ai.ParseGeneratedCharacter(sb.String())
			if parseErr != nil {
				a.CharAIError.Set("解析 AI 结果失败：" + parseErr.Error())
				return
			}
			a.CharAIPreview.Set(parsed)
		})
	}()
}

func (a *App) ApplyAICharacter(asNew bool) {
	book := a.currentBook()
	gen := a.CharAIPreview.Peek()
	if book == nil || gen == nil {
		return
	}
	if !asNew {
		cur := a.selectedCharacter()
		if cur == nil {
			asNew = true
		} else {
			cur.Name = gen.Name
			cur.Realm = gen.Realm
			cur.Tags = slices.Clone(gen.Tags)
			cur.Weapons = slices.Clone(gen.Weapons)
			cur.CurrentState = gen.CurrentState
			cur.Bio = gen.Bio
			if err := a.Repo.SaveCharacter(book.DirName, cur); err != nil {
				a.toast("应用角色失败: " + err.Error())
				return
			}
			a.Characters.Set(slices.Clone(a.Characters.Peek()))
			a.selectCharacterByID(cur.ID)
			a.reindexBook(book.DirName)
			a.CharAIPanelOpen.Set(false)
			a.toast("已将 AI 生成内容应用到「" + cur.Name + "」")
			return
		}
	}
	ch := a.currentChapter()
	chID := ""
	seq := len(book.OrderedChapterIDs())
	if ch != nil {
		chID = ch.ID
		seq = book.ChapterOrderMap()[ch.ID]
	}
	id := "char_" + shortID()
	created := &model.Character{
		ID:           id,
		FileName:     id + ".md",
		Name:         gen.Name,
		Realm:        gen.Realm,
		Tags:         slices.Clone(gen.Tags),
		Weapons:      slices.Clone(gen.Weapons),
		CurrentState: gen.CurrentState,
		Bio:          gen.Bio,
	}
	if gen.CurrentState != "" {
		created.StateLog = []model.StateLogEntry{{ChapterID: chID, ChapterSeq: seq, Label: gen.CurrentState}}
	}
	if err := a.Repo.SaveCharacter(book.DirName, created); err != nil {
		a.toast("创建 AI 角色失败: " + err.Error())
		return
	}
	chars := append(slices.Clone(a.Characters.Peek()), created)
	a.Characters.Set(chars)
	a.selectCharacterByID(created.ID)
	a.reindexBook(book.DirName)
	a.CharAIPanelOpen.Set(false)
	a.toast("已将 AI 生成角色「" + created.Name + "」加入档案")
}

func (a *App) charactersView() {
	a.masterDetailShell(
		"角色档案与按章状态日志",
		"点击左侧角色卡片查看完整档案；新增或修改通过弹窗进行，支持 AI 生成与跨章节状态隔离",
		func() {
			m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				m.Button("✦ AI 生成角色").OnClick(func() {
					a.CharAIMode.Set("new")
					a.CharAIPanelOpen.Update(func(v bool) bool { return !v })
				})
				m.PrimaryButton("＋ 新增角色").OnClick(func() { a.OpenCreateCharacterDialog() })
			})
		},
		func() {
			m.Dynamic(func() {
				selID := a.SelectedCharID.Get()
				chars := a.Characters.Get()
				if len(chars) == 0 {
					m.Text("暂无角色，点击右上角「＋ 新增角色」或「✦ AI 生成角色」。").Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
					return
				}
				m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
					for _, char := range chars {
						cRef := char
						active := cRef.ID == selID
						preview := singleLinePreviewText(cRef.CurrentState, 36)
						if preview == "" {
							preview = singleLinePreviewText(cRef.Bio, 36)
						}
						if preview == "" {
							preview = "暂无状态描述"
						}
						m.Button("").OnClick(func() {
							a.selectCharacterByID(cRef.ID)
						}).Style(
							s.Width(s.Fill),
							s.Justify(s.Start),
							s.Padding(10, 12),
							s.Radius(8),
							s.Overflow(s.Clip),
							s.Background(a.colors.BgBase),
							s.BorderWidth(1),
							s.BorderColor(a.colors.BorderSubtle),
							s.When(active, s.BorderColor(a.colors.AccentPrimary), s.Background(a.colors.HighlightBg)),
						).Children(func() {
							m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
								m.Text(cRef.Name).Style(a.contentFontStyle(), s.FontWeight(s.Bold), s.Width(s.Fill), s.SingleLine(true))
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
									if cRef.Realm != "" {
										m.Badge(singleLinePreviewText(cRef.Realm, 14)).Style(s.NoShrink(true))
									}
									m.Text(fmt.Sprintf("状态 %d 条", len(cRef.StateLog))).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.NoShrink(true))
								})
								m.Text(preview).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.MaxLines(2))
							})
						})
					}
				})
			})
		},
		func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				// Optional AI Generation / Expansion Panel
				m.Show(a.CharAIPanelOpen.Get, func() {
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase), s.BorderColor(a.colors.AccentPrimary)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text("✦ AI 角色生成与扩写").Style(a.uiHeading(), s.Grow(1))
							m.Button("生成新角色").OnClick(func() { a.CharAIMode.Set("new") }).Style(
								s.When(a.CharAIMode.Get() == "new", s.BorderColor(a.colors.AccentPrimary)),
							)
							m.Button("扩写当前角色").Disabled(func() bool { return a.SelectedCharID.Get() == "" }).OnClick(func() {
								a.CharAIMode.Set("expand")
							}).Style(
								s.When(a.CharAIMode.Get() == "expand", s.BorderColor(a.colors.AccentPrimary)),
							)
							m.Button("收起").OnClick(func() { a.CharAIPanelOpen.Set(false) }).Style(a.uiSmall())
						})
						m.TextArea(a.CharAIPrompt).Placeholder("输入角色定位、性格、金手指或与主角的关系要求...").Lines(2, 5).Style(s.Width(s.Fill), a.inputFontStyle())
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Show(a.CharAIBusy.Get, func() {
								m.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									m.Spinner()
									m.Text("正在构思角色档案...").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
									m.Button("取消").OnClick(func() { a.CancelAICall() }).Style(a.uiSmall())
								})
							})
							m.Spacer()
							m.PrimaryButton(func() string {
								if a.CharAIBusy.Get() {
									return "生成中…"
								}
								return "开始生成"
							}).Disabled(a.CharAIBusy.Get).OnClick(func() { a.GenerateAICharacter() })
						})
						m.Show(func() bool { return a.CharAIError.Get() != "" }, func() {
							m.Text(a.CharAIError).Style(a.uiCaption(), s.TextColor(a.colors.AccentWarning)).Selectable()
						})
						m.Dynamic(func() {
							gen := a.CharAIPreview.Get()
							if gen == nil {
								return
							}
							m.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(6), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle)).Children(func() {
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
									m.Text(fmt.Sprintf("预览：%s（%s）", gen.Name, gen.Realm)).Style(a.contentFontStyle(), s.FontWeight(s.Bold), s.Grow(1)).Selectable()
									m.Button("复制").OnClick(func() {
										a.copyToClipboard(fmt.Sprintf("%s｜%s\n标签：%s\n器物：%s\n状态：%s\n\n%s",
											gen.Name, gen.Realm, strings.Join(gen.Tags, "、"), strings.Join(gen.Weapons, "、"), gen.CurrentState, gen.Bio), "角色预览")
									}).Style(a.uiSmall())
								})
								m.Text(fmt.Sprintf("标签：%s · 器物：%s · 初始状态：%s",
									strings.Join(gen.Tags, "、"), strings.Join(gen.Weapons, "、"), gen.CurrentState)).Style(a.contentFontStyle(), s.TextColor(a.colors.TextSecondary)).Selectable()
								a.markdownViewer(func() string { return gen.Bio }, "")
								m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
									m.Button("↻ 重新生成").OnClick(func() { a.GenerateAICharacter() })
									if a.SelectedCharID.Get() != "" {
										m.Button("覆盖当前角色").OnClick(func() { a.ApplyAICharacter(false) })
									}
									m.PrimaryButton("✓ 应用为新角色").OnClick(func() { a.ApplyAICharacter(true) })
								})
							})
						})
					})
				})

				// Read-only Character Detail View (Editing happens via Modal)
				m.Dynamic(func() {
					c := a.selectedCharacter()
					book := a.currentBook()
					ch := a.currentChapter()
					if c == nil || book == nil {
						m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
							m.Text("请在左侧选择一个角色查看详情，或点击右上角「＋ 新增角色」。").Style(a.uiBody(), s.TextColor(a.colors.TextSecondary))
						})
						return
					}
					order := book.ChapterOrderMap()
					curOrd := 0
					if ch != nil {
						curOrd = order[ch.ID]
					}
					isLinked := ch != nil && slices.Contains(ch.Characters, c.ID)

					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text(c.Name).Style(a.uiTitle(), s.Grow(1), s.MinWidth(0)).Selectable()
							m.Button("复制档案").OnClick(func() {
								a.copyToClipboard(fmt.Sprintf("%s（%s）\n标签：%s\n器物：%s\n当前状态：%s\n\n%s",
									c.Name, c.Realm, strings.Join(c.Tags, "、"), strings.Join(c.Weapons, "、"), c.CurrentState, c.Bio), "角色档案")
							}).Style(a.uiSmall())
							m.Button("✦ AI 扩写").OnClick(func() {
								a.CharAIMode.Set("expand")
								a.CharAIPanelOpen.Set(true)
							}).Style(a.uiSmall())
							m.Button("删除").OnClick(func() { a.DeleteSelectedCharacter() }).Style(a.uiSmall(), s.TextColor(a.colors.AccentWarning))
							m.PrimaryButton("编辑").OnClick(func() { a.OpenEditCharacterDialog() })
						})

						m.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
							m.Badge("ID: " + c.ID)
							for _, tag := range c.Tags {
								m.Badge(tag)
							}
							if isLinked {
								m.Badge("已关联当前章")
							}
						})

						m.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(6), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle)).Children(func() {
							if c.Realm != "" {
								m.Text("境界 / 定位："+c.Realm).Style(a.contentFontStyle())
							}
							if len(c.Weapons) > 0 {
								m.Text("随身器物："+strings.Join(c.Weapons, "、")).Style(a.contentFontStyle())
							}
							if c.CurrentState != "" {
								m.Text("当前状态："+c.CurrentState).Style(a.contentFontStyle())
							}
						}).Selectable()

						m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							m.Text("人物小传与设定细则").Style(a.uiCaption(), s.FontWeight(s.Bold), s.TextColor(a.colors.TextSecondary))
							m.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle)).Children(func() {
								a.markdownViewer(func() string { return c.Bio }, "暂无人物小传，点击右上角「编辑」补充。")
							})
						})

						m.Divider()

						m.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
							m.Text("按章状态日志（state_log）").Style(a.uiCaption(), s.FontWeight(s.Bold), s.Grow(1))
							m.Button("在编辑弹窗中管理状态").OnClick(func() { a.OpenEditCharacterDialog() }).Style(a.uiSmall())
						})
						if len(c.StateLog) == 0 {
							m.Text("暂无状态节点记录。").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
						} else {
							m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
								for _, st := range c.StateLog {
									isFuture := curOrd > 0 && order[st.ChapterID] > curOrd
									suffix := ""
									if isFuture {
										suffix = "（当前章节之后，校验时自动屏蔽）"
									}
									m.Row().Style(s.Width(s.Fill), s.Padding(6, 10), s.Radius(6), s.Background(a.colors.BgCard)).Children(func() {
										m.Text(fmt.Sprintf("• %s：%s%s", a.chapterDisplayNum(st.ChapterID), st.Label, suffix)).Style(
											a.contentFontStyle(), s.Grow(1), s.When(isFuture, s.TextColor(a.colors.TextSecondary)),
										).Selectable()
									})
								}
							})
						}
					})
				})
			})
		},
	)
}

func (a *App) characterFormDialog() {
	m.Dialog(a.CharDialogOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(860))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			m.Text(func() string {
				if a.CharDialogMode.Get() == "create" {
					return "新增角色档案"
				}
				return "编辑角色档案"
			}).Style(a.uiHeading(), s.Grow(1))
			m.Button("取消").OnClick(func() { a.CharDialogOpen.Set(false) })
		})

		m.ScrollView().Style(s.Grow(1), s.MinHeight(420), s.MaxHeight(640), s.Width(s.Fill)).Children(func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(10), s.Padding(2)).Children(func() {
				m.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					m.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						m.Text("姓名 *").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
						m.TextInput(a.CharFormName).MaxLength(40).Placeholder("例如：林渊").Style(s.Width(s.Fill), a.inputFontStyle())
					})
					m.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						m.Text("境界 / 身份定位").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
						m.TextInput(a.CharFormRealm).MaxLength(60).Placeholder("例如：筑基期大圆满").Style(s.Width(s.Fill), a.inputFontStyle())
					})
				})

				m.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					m.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						m.Text("角色标签（逗号或顿号分隔）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
						m.TextInput(a.CharFormTags).Placeholder("男主角、剑修").Style(s.Width(s.Fill), a.inputFontStyle())
					})
					m.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						m.Text("随身器物（逗号或顿号分隔）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
						m.TextInput(a.CharFormWeapons).Placeholder("断铁剑").Style(s.Width(s.Fill), a.inputFontStyle())
					})
				})

				m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					m.Text("当前状态摘要").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
					m.TextInput(a.CharFormState).MaxLength(120).Placeholder("例如：左手缺食指 / 初次登场").Style(s.Width(s.Fill), a.inputFontStyle())
				})

				m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					m.Text("人物小传与设定细则（支持 Markdown）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
					m.TextArea(a.CharFormBio).Lines(6, 18).Style(s.Width(s.Fill), a.inputFontStyle())
				})

				m.Dynamic(func() {
					if ch := a.currentChapter(); ch != nil {
						m.Checkbox(a.CharFormLinkedChapter, fmt.Sprintf("关联到当前写作章节（%s · %s）", a.chapterDisplayNum(ch.ID), ch.Title))
					}
				})

				// Edit mode: manage per-chapter state_log directly inside modal
				m.Dynamic(func() {
					if a.CharDialogMode.Get() != "edit" {
						return
					}
					c := a.selectedCharacter()
					book := a.currentBook()
					if c == nil || book == nil {
						return
					}
					_ = a.Characters.Get()
					chapLabels, _ := a.chapterSelectLabels()
					m.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(8, 0, 0, 0)).Children(func() {
						m.Divider()
						m.Text("按章状态日志（state_log）").Style(a.uiCaption(), s.FontWeight(s.Bold))
						for i, st := range c.StateLog {
							idx := i
							m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(4, 8), s.Radius(6), s.Background(a.colors.BgBase)).Children(func() {
								m.Text(fmt.Sprintf("• %s：%s", a.chapterDisplayNum(st.ChapterID), st.Label)).Style(a.contentFontStyle(), s.Grow(1))
								m.Button("删除").OnClick(func() { a.DeleteSelectedCharStateLog(idx) }).Style(a.uiSmall(), s.TextColor(a.colors.AccentWarning))
							})
						}
						m.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							if len(chapLabels) > 0 {
								m.Select(a.CharNewStateChapter, chapLabels).Label("所属章节").Style(s.Width(190))
							}
							m.TextInput(a.CharNewStateText).Placeholder("输入该章状态变化...").Style(s.Grow(1), a.inputFontStyle())
							m.Button("＋ 追加状态").OnClick(func() { a.AppendSelectedCharStateLog() })
						})
					})
				})
			})
		})

		m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			m.Show(func() bool { return a.CharDialogMode.Get() == "edit" }, func() {
				m.Button("删除角色").OnClick(func() { a.DeleteSelectedCharacter() }).Style(s.TextColor(a.colors.AccentWarning))
			})
			m.Spacer()
			m.Button("取消").OnClick(func() { a.CharDialogOpen.Set(false) })
			m.PrimaryButton(func() string {
				if a.CharDialogMode.Get() == "create" {
					return "确认创建"
				}
				return "保存修改"
			}).OnClick(func() { a.SubmitCharacterDialog() })
		})
	})
}

// ============================================================================
// 2. World Entries Master-Detail (Read-only Detail + Modal Create/Edit + AI)
// ============================================================================

func (a *App) selectWorldByID(id string) {
	a.SelectedWorldID.Set(id)
	a.WorldAIError.Set("")
	a.populateWorldForm(a.selectedWorldEntry())
}

func (a *App) populateWorldForm(found *model.WorldEntry) {
	if found == nil {
		a.WorldFormTitle.Set("")
		a.WorldFormCategory.Set("")
		a.WorldFormContent.Set("")
		return
	}
	a.WorldFormTitle.Set(found.Title)
	a.WorldFormCategory.Set(found.Category)
	a.WorldFormContent.Set(found.Content)
}

func (a *App) selectedWorldEntry() *model.WorldEntry {
	id := a.SelectedWorldID.Peek()
	for _, w := range a.WorldEntries.Peek() {
		if w.ID == id {
			return w
		}
	}
	return nil
}

func (a *App) OpenCreateWorldDialog() {
	a.WorldDialogMode.Set("create")
	a.WorldFormTitle.Set("")
	a.WorldFormCategory.Set("补充设定")
	a.WorldFormContent.Set("")
	a.WorldDialogOpen.Set(true)
}

func (a *App) OpenEditWorldDialog() {
	w := a.selectedWorldEntry()
	if w == nil {
		return
	}
	a.WorldDialogMode.Set("edit")
	a.populateWorldForm(w)
	a.WorldDialogOpen.Set(true)
}

func (a *App) SubmitWorldDialog() bool {
	if a.WorldDialogMode.Peek() == "create" {
		book := a.currentBook()
		if book == nil {
			return false
		}
		title := strings.TrimSpace(a.WorldFormTitle.Peek())
		if title == "" {
			a.toast("设定标题不能为空")
			return false
		}
		cat := strings.TrimSpace(a.WorldFormCategory.Peek())
		if cat == "" {
			cat = "补充设定"
		}
		id := "world_" + shortID()
		w := &model.WorldEntry{
			ID:       id,
			FileName: id + ".md",
			Title:    title,
			Category: cat,
			Content:  strings.TrimSpace(a.WorldFormContent.Peek()),
		}
		if err := a.Repo.SaveWorldEntry(book.DirName, w); err != nil {
			a.toast("创建世界观词条失败: " + err.Error())
			return false
		}
		list := append(slices.Clone(a.WorldEntries.Peek()), w)
		a.WorldEntries.Set(list)
		a.selectWorldByID(w.ID)
		a.reindexBook(book.DirName)
		a.WorldDialogOpen.Set(false)
		a.toast("已创建设定「" + w.Title + "」")
		return true
	}
	if a.SaveSelectedWorldEntry() {
		a.WorldDialogOpen.Set(false)
		return true
	}
	return false
}

func (a *App) CreateWorldEntry() {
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
	if err := a.Repo.SaveWorldEntry(book.DirName, w); err != nil {
		a.toast("创建世界观词条失败: " + err.Error())
		return
	}
	list = append(list, w)
	a.WorldEntries.Set(list)
	a.selectWorldByID(w.ID)
	a.reindexBook(book.DirName)
	a.toast("已创建设定「" + w.Title + "」")
}

func (a *App) SaveSelectedWorldEntry() bool {
	book := a.currentBook()
	w := a.selectedWorldEntry()
	if book == nil || w == nil {
		return false
	}
	title := strings.TrimSpace(a.WorldFormTitle.Peek())
	if title == "" {
		a.toast("设定标题不能为空")
		return false
	}
	cat := strings.TrimSpace(a.WorldFormCategory.Peek())
	if cat == "" {
		cat = "补充设定"
	}
	w.Title = title
	w.Category = cat
	w.Content = strings.TrimSpace(a.WorldFormContent.Peek())
	if err := a.Repo.SaveWorldEntry(book.DirName, w); err != nil {
		a.toast("保存世界观设定失败: " + err.Error())
		return false
	}
	a.WorldEntries.Set(slices.Clone(a.WorldEntries.Peek()))
	a.reindexBook(book.DirName)
	a.toast("已保存设定「" + w.Title + "」")
	return true
}

func (a *App) DeleteSelectedWorldEntry() {
	book := a.currentBook()
	w := a.selectedWorldEntry()
	if book == nil || w == nil {
		return
	}
	fileName := w.FileName
	if fileName == "" {
		fileName = w.ID + ".md"
	}
	if err := a.Repo.DeleteWorldEntry(book.DirName, fileName); err != nil {
		a.toast("删除世界观设定失败: " + err.Error())
		return
	}
	list := slices.DeleteFunc(slices.Clone(a.WorldEntries.Peek()), func(item *model.WorldEntry) bool {
		return item.ID == w.ID
	})
	a.WorldEntries.Set(list)
	if a.Index != nil {
		_ = a.Index.DeleteDoc(book.DirName + ":world:" + w.ID)
	}
	if len(list) > 0 {
		a.selectWorldByID(list[0].ID)
	} else {
		a.selectWorldByID("")
	}
	a.WorldDialogOpen.Set(false)
	a.toast("已删除设定「" + w.Title + "」")
}

func (a *App) GenerateAIWorldEntry() {
	book := a.currentBook()
	if book == nil {
		return
	}
	instruction := strings.TrimSpace(a.WorldAIPrompt.Peek())
	if instruction == "" {
		instruction = "结合本书核心设定，设计一个结构严谨、边界清晰的新体系设定词条。"
	}
	var base *model.WorldEntry
	if a.WorldAIMode.Peek() == "expand" {
		base = a.selectedWorldEntry()
	}
	prov := a.activeProvider()
	req := ai.BuildWorldGenPrompt(book, a.WorldEntries.Peek(), base, instruction)

	call := a.startAICallForBook()
	a.WorldAIBusy.Set(true)
	a.WorldAIError.Set("")
	a.WorldAIPreview.Set(nil)

	go func() {
		var sb strings.Builder
		err := prov.StreamChat(call.ctx, req, func(tok string) { sb.WriteString(tok) })
		a.postAI(call, true, func() {
			a.WorldAIBusy.Set(false)
			if err != nil {
				a.WorldAIError.Set("AI 生成失败：" + err.Error())
				return
			}
			parsed, parseErr := ai.ParseGeneratedWorldEntry(sb.String())
			if parseErr != nil {
				a.WorldAIError.Set("解析 AI 结果失败：" + parseErr.Error())
				return
			}
			a.WorldAIPreview.Set(parsed)
		})
	}()
}

func (a *App) ApplyAIWorldEntry(asNew bool) {
	book := a.currentBook()
	gen := a.WorldAIPreview.Peek()
	if book == nil || gen == nil {
		return
	}
	if !asNew {
		cur := a.selectedWorldEntry()
		if cur == nil {
			asNew = true
		} else {
			cur.Title = gen.Title
			cur.Category = gen.Category
			cur.Content = gen.Content
			if err := a.Repo.SaveWorldEntry(book.DirName, cur); err != nil {
				a.toast("应用设定失败: " + err.Error())
				return
			}
			a.WorldEntries.Set(slices.Clone(a.WorldEntries.Peek()))
			a.selectWorldByID(cur.ID)
			a.reindexBook(book.DirName)
			a.WorldAIPanelOpen.Set(false)
			a.toast("已更新词条「" + cur.Title + "」")
			return
		}
	}
	id := "world_" + shortID()
	created := &model.WorldEntry{
		ID:       id,
		FileName: id + ".md",
		Title:    gen.Title,
		Category: gen.Category,
		Content:  gen.Content,
	}
	if err := a.Repo.SaveWorldEntry(book.DirName, created); err != nil {
		a.toast("新增词条失败: " + err.Error())
		return
	}
	list := append(slices.Clone(a.WorldEntries.Peek()), created)
	a.WorldEntries.Set(list)
	a.selectWorldByID(created.ID)
	a.reindexBook(book.DirName)
	a.WorldAIPanelOpen.Set(false)
	a.toast("已新增词条「" + created.Title + "」")
}

func (a *App) worldView() {
	a.masterDetailShell(
		"世界观与体系设定",
		"点击左侧词条卡片查看详细规则；新增或编辑通过弹窗完成，支持 AI 生成及在写作时 @设定名 引用",
		func() {
			m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				m.Button("✦ AI 生成设定").OnClick(func() {
					a.WorldAIMode.Set("new")
					a.WorldAIPanelOpen.Update(func(v bool) bool { return !v })
				})
				m.PrimaryButton("＋ 新增词条").OnClick(func() { a.OpenCreateWorldDialog() })
			})
		},
		func() {
			m.Dynamic(func() {
				selID := a.SelectedWorldID.Get()
				list := a.WorldEntries.Get()
				if len(list) == 0 {
					m.Text("暂无设定词条，点击右上角「＋ 新增词条」或「✦ AI 生成设定」。").Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
					return
				}
				m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
					for _, w := range list {
						wRef := w
						active := wRef.ID == selID
						m.Button("").OnClick(func() {
							a.selectWorldByID(wRef.ID)
						}).Style(
							s.Width(s.Fill),
							s.Justify(s.Start),
							s.Padding(10, 12),
							s.Radius(8),
							s.Overflow(s.Clip),
							s.Background(a.colors.BgBase),
							s.BorderWidth(1),
							s.BorderColor(a.colors.BorderSubtle),
							s.When(active, s.BorderColor(a.colors.AccentPrimary), s.Background(a.colors.HighlightBg)),
						).Children(func() {
							m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
									m.Text(wRef.Title).Style(a.contentFontStyle(), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
									m.Badge(singleLinePreviewText(wRef.Category, 8)).Style(s.NoShrink(true))
								})
								m.Text(singleLinePreviewText(wRef.Content, 38)).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.MaxLines(2))
							})
						})
					}
				})
			})
		},
		func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				m.Show(a.WorldAIPanelOpen.Get, func() {
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase), s.BorderColor(a.colors.AccentPrimary)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text("✦ AI 世界观设定生成与扩写").Style(a.uiHeading(), s.Grow(1))
							m.Button("生成新词条").OnClick(func() { a.WorldAIMode.Set("new") }).Style(
								s.When(a.WorldAIMode.Get() == "new", s.BorderColor(a.colors.AccentPrimary)),
							)
							m.Button("扩写当前词条").Disabled(func() bool { return a.SelectedWorldID.Get() == "" }).OnClick(func() {
								a.WorldAIMode.Set("expand")
							}).Style(
								s.When(a.WorldAIMode.Get() == "expand", s.BorderColor(a.colors.AccentPrimary)),
							)
							m.Button("收起").OnClick(func() { a.WorldAIPanelOpen.Set(false) }).Style(a.uiSmall())
						})
						m.TextArea(a.WorldAIPrompt).Placeholder("输入设定方向（例如：设计宗门等级制度与晋升代价、高危禁地的法则限制...）").Lines(2, 5).Style(s.Width(s.Fill), a.inputFontStyle())
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Show(a.WorldAIBusy.Get, func() {
								m.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									m.Spinner()
									m.Text("正在推演世界观规则...").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
									m.Button("取消").OnClick(func() { a.CancelAICall() }).Style(a.uiSmall())
								})
							})
							m.Spacer()
							m.PrimaryButton(func() string {
								if a.WorldAIBusy.Get() {
									return "生成中…"
								}
								return "开始生成"
							}).Disabled(a.WorldAIBusy.Get).OnClick(func() { a.GenerateAIWorldEntry() })
						})
						m.Show(func() bool { return a.WorldAIError.Get() != "" }, func() {
							m.Text(a.WorldAIError).Style(a.uiCaption(), s.TextColor(a.colors.AccentWarning)).Selectable()
						})
						m.Dynamic(func() {
							gen := a.WorldAIPreview.Get()
							if gen == nil {
								return
							}
							m.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(6), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle)).Children(func() {
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
									m.Text(gen.Title).Style(a.contentFontStyle(), s.FontWeight(s.Bold), s.Grow(1)).Selectable()
									m.Badge(gen.Category)
									m.Button("复制").OnClick(func() {
										a.copyToClipboard(fmt.Sprintf("%s（%s）\n\n%s", gen.Title, gen.Category, gen.Content), "设定预览")
									}).Style(a.uiSmall())
								})
								a.markdownViewer(func() string { return gen.Content }, "")
								m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
									m.Button("↻ 重新生成").OnClick(func() { a.GenerateAIWorldEntry() })
									if a.SelectedWorldID.Get() != "" {
										m.Button("覆盖当前词条").OnClick(func() { a.ApplyAIWorldEntry(false) })
									}
									m.PrimaryButton("✓ 应用为新词条").OnClick(func() { a.ApplyAIWorldEntry(true) })
								})
							})
						})
					})
				})

				// Read-only World Detail View (Editing happens via Modal)
				m.Dynamic(func() {
					w := a.selectedWorldEntry()
					if w == nil {
						m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
							m.Text("请在左侧选择一个世界观设定词条查看详情，或点击右上角「＋ 新增词条」。").Style(a.uiBody(), s.TextColor(a.colors.TextSecondary))
						})
						return
					}
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							m.Text(w.Title).Style(a.uiTitle(), s.Grow(1), s.MinWidth(0)).Selectable()
							m.Badge(w.Category)
							m.Button("复制内容").OnClick(func() {
								a.copyToClipboard(fmt.Sprintf("%s（%s）\n\n%s", w.Title, w.Category, w.Content), "世界观设定")
							}).Style(a.uiSmall())
							m.Button("✦ AI 扩写").OnClick(func() {
								a.WorldAIMode.Set("expand")
								a.WorldAIPanelOpen.Set(true)
							}).Style(a.uiSmall())
							m.Button("删除").OnClick(func() { a.DeleteSelectedWorldEntry() }).Style(a.uiSmall(), s.TextColor(a.colors.AccentWarning))
							m.PrimaryButton("编辑").OnClick(func() { a.OpenEditWorldDialog() })
						})

						m.Text("ID: "+w.ID+" · 提问时可键入 @"+w.Title+" 引用本设定").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary)).Selectable()

						m.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle)).Children(func() {
							a.markdownViewer(func() string { return w.Content }, "暂无内容，点击右上角「编辑」补充世界观规则。")
						})
					})
				})
			})
		},
	)
}

func (a *App) worldFormDialog() {
	m.Dialog(a.WorldDialogOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(840))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			m.Text(func() string {
				if a.WorldDialogMode.Get() == "create" {
					return "新增世界观词条"
				}
				return "编辑世界观词条"
			}).Style(a.uiHeading(), s.Grow(1))
			m.Button("取消").OnClick(func() { a.WorldDialogOpen.Set(false) })
		})

		m.ScrollView().Style(s.Grow(1), s.MinHeight(400), s.MaxHeight(640), s.Width(s.Fill)).Children(func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(10), s.Padding(2)).Children(func() {
				m.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					m.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						m.Text("词条标题 *（可用于 @引用）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
						m.TextInput(a.WorldFormTitle).MaxLength(60).Placeholder("例如：天元魔力与神识探查").Style(s.Width(s.Fill), a.inputFontStyle())
					})
					m.Column().Style(s.Width(180), s.Gap(4)).Children(func() {
						m.Text("分类").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
						m.TextInput(a.WorldFormCategory).MaxLength(24).Placeholder("修炼体系").Style(s.Width(s.Fill), a.inputFontStyle())
					})
				})

				m.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, cat := range []string{"修炼体系", "势力地理", "法则禁器", "历史背景", "补充设定"} {
						cName := cat
						m.Button(cName).OnClick(func() { a.WorldFormCategory.Set(cName) }).Style(a.uiSmall())
					}
				})

				m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					m.Text("规则与体系细则（支持 Markdown）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
					m.TextArea(a.WorldFormContent).Lines(8, 22).Style(s.Width(s.Fill), a.inputFontStyle())
				})
			})
		})

		m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			m.Show(func() bool { return a.WorldDialogMode.Get() == "edit" }, func() {
				m.Button("删除词条").OnClick(func() { a.DeleteSelectedWorldEntry() }).Style(s.TextColor(a.colors.AccentWarning))
			})
			m.Spacer()
			m.Button("取消").OnClick(func() { a.WorldDialogOpen.Set(false) })
			m.PrimaryButton(func() string {
				if a.WorldDialogMode.Get() == "create" {
					return "确认创建"
				}
				return "保存修改"
			}).OnClick(func() { a.SubmitWorldDialog() })
		})
	})
}

// ============================================================================
// 3. Foreshadowing Master-Detail (Read-only Detail + Modal Create/Edit)
// ============================================================================

func (a *App) selectForeshadowByID(id string) {
	a.SelectedForeshadowID.Set(id)
	a.populateForeshadowForm(id)
}

func (a *App) populateForeshadowForm(id string) {
	for _, fs := range a.Foreshadows.Peek() {
		if fs.ID == id {
			a.FSFormTitle.Set(fs.Title)
			a.FSFormStatus.Set(foreshadowStatusToLabel(string(fs.Status)))
			a.FSFormPlantedChapter.Set(a.chapterSelectLabelByID(fs.PlantedChapter))
			a.FSFormRelatedIDs.Set(slices.Clone(fs.RelatedChapters))
			a.FSFormRule.Set(fs.Rule)
			return
		}
	}
	a.FSFormTitle.Set("")
	a.FSFormStatus.Set(FSFilterPlanted)
	a.FSFormPlantedChapter.Set("")
	a.FSFormRelatedIDs.Set(nil)
	a.FSFormRule.Set("")
}

func (a *App) selectedForeshadowIndex() int {
	id := a.SelectedForeshadowID.Peek()
	for i, fs := range a.Foreshadows.Peek() {
		if fs.ID == id {
			return i
		}
	}
	return -1
}

func (a *App) OpenCreateForeshadowDialog() {
	a.FSDialogMode.Set("create")
	a.FSFormTitle.Set("")
	a.FSFormStatus.Set(FSFilterPlanted)
	ch := a.currentChapter()
	if ch == nil && len(a.Chapters.Peek()) > 0 {
		ch = a.Chapters.Peek()[0]
	}
	if ch != nil {
		a.FSFormPlantedChapter.Set(a.chapterSelectLabelByID(ch.ID))
		a.FSFormRelatedIDs.Set([]string{ch.ID})
	} else {
		a.FSFormPlantedChapter.Set("")
		a.FSFormRelatedIDs.Set(nil)
	}
	a.FSFormRule.Set("")
	a.FSDialogOpen.Set(true)
}

func (a *App) OpenEditForeshadowDialog() {
	idx := a.selectedForeshadowIndex()
	if idx < 0 {
		return
	}
	a.FSDialogMode.Set("edit")
	a.populateForeshadowForm(a.SelectedForeshadowID.Peek())
	a.FSDialogOpen.Set(true)
}

func (a *App) SubmitForeshadowDialog() bool {
	if a.FSDialogMode.Peek() == "create" {
		book := a.currentBook()
		if book == nil {
			return false
		}
		title := strings.TrimSpace(a.FSFormTitle.Peek())
		if title == "" {
			a.toast("伏笔标题不能为空")
			return false
		}
		_, byLabel := a.chapterSelectLabels()
		chID := byLabel[a.FSFormPlantedChapter.Peek()]
		if chID == "" {
			if ch := a.currentChapter(); ch != nil {
				chID = ch.ID
			}
		}
		id := "fs_" + shortID()
		item := model.Foreshadowing{
			ID:              id,
			Title:           title,
			Status:          model.ForeshadowingStatus(labelToForeshadowStatus(a.FSFormStatus.Peek())),
			PlantedChapter:  chID,
			RelatedChapters: slices.Clone(a.FSFormRelatedIDs.Peek()),
			Rule:            strings.TrimSpace(a.FSFormRule.Peek()),
		}
		list := append(slices.Clone(a.Foreshadows.Peek()), item)
		if err := a.Repo.SaveForeshadowing(book.DirName, list); err != nil {
			a.toast("创建伏笔失败: " + err.Error())
			return false
		}
		a.Foreshadows.Set(list)
		a.selectForeshadowByID(id)
		a.reindexBook(book.DirName)
		a.FSDialogOpen.Set(false)
		a.toast("已创建伏笔「" + item.Title + "」")
		return true
	}
	if a.SaveSelectedForeshadowing() {
		a.FSDialogOpen.Set(false)
		return true
	}
	return false
}

func (a *App) CreateForeshadowing() {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil {
		return
	}
	list := slices.Clone(a.Foreshadows.Peek())
	chID := ""
	if ch != nil {
		chID = ch.ID
	} else if len(a.Chapters.Peek()) > 0 {
		chID = a.Chapters.Peek()[0].ID
	}
	id := "fs_" + shortID()
	item := model.Foreshadowing{
		ID:              id,
		Title:           fmt.Sprintf("新伏笔 %d", len(list)+1),
		Status:          model.ForeshadowPlanted,
		PlantedChapter:  chID,
		RelatedChapters: []string{chID},
		Rule:            "待补充伏笔硬性规则",
	}
	list = append(list, item)
	if err := a.Repo.SaveForeshadowing(book.DirName, list); err != nil {
		a.toast("创建伏笔失败: " + err.Error())
		return
	}
	a.Foreshadows.Set(list)
	a.selectForeshadowByID(id)
	a.reindexBook(book.DirName)
	a.toast("已创建伏笔「" + item.Title + "」")
}

func (a *App) SaveSelectedForeshadowing() bool {
	book := a.currentBook()
	idx := a.selectedForeshadowIndex()
	if book == nil || idx < 0 {
		return false
	}
	title := strings.TrimSpace(a.FSFormTitle.Peek())
	if title == "" {
		a.toast("伏笔标题不能为空")
		return false
	}
	_, byLabel := a.chapterSelectLabels()
	list := slices.Clone(a.Foreshadows.Peek())
	fs := list[idx]
	fs.Title = title
	fs.Status = model.ForeshadowingStatus(labelToForeshadowStatus(a.FSFormStatus.Peek()))
	if chID := byLabel[a.FSFormPlantedChapter.Peek()]; chID != "" {
		fs.PlantedChapter = chID
	}
	fs.RelatedChapters = slices.Clone(a.FSFormRelatedIDs.Peek())
	fs.Rule = strings.TrimSpace(a.FSFormRule.Peek())
	list[idx] = fs
	if err := a.Repo.SaveForeshadowing(book.DirName, list); err != nil {
		a.toast("保存伏笔失败: " + err.Error())
		return false
	}
	a.Foreshadows.Set(list)
	a.reindexBook(book.DirName)
	a.toast("已保存伏笔「" + fs.Title + "」")
	return true
}

func (a *App) DeleteSelectedForeshadowing() {
	book := a.currentBook()
	idx := a.selectedForeshadowIndex()
	if book == nil || idx < 0 {
		return
	}
	list := slices.Clone(a.Foreshadows.Peek())
	removed := list[idx]
	list = slices.Delete(list, idx, idx+1)
	if err := a.Repo.SaveForeshadowing(book.DirName, list); err != nil {
		a.toast("删除伏笔失败: " + err.Error())
		return
	}
	a.Foreshadows.Set(list)
	if a.Index != nil {
		_ = a.Index.DeleteDoc(book.DirName + ":fs:" + removed.ID)
	}
	if len(list) > 0 {
		a.selectForeshadowByID(list[0].ID)
	} else {
		a.selectForeshadowByID("")
	}
	a.FSDialogOpen.Set(false)
	a.toast("已删除伏笔「" + removed.Title + "」")
}

func (a *App) foreshadowingView() {
	a.masterDetailShell(
		"伏笔追踪表",
		"点击左侧伏笔卡片查看详情；新增或修改通过弹窗完成，未回收规则会自动注入校验上下文",
		func() {
			m.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				m.Select(a.FSFilter, foreshadowFilterOptions()).Label("状态筛选")
				m.PrimaryButton("＋ 新增伏笔").OnClick(func() { a.OpenCreateForeshadowDialog() })
			})
		},
		func() {
			m.Dynamic(func() {
				filterCode := labelToForeshadowStatus(a.FSFilter.Get())
				selID := a.SelectedForeshadowID.Get()
				list := a.Foreshadows.Get()
				m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
					shown := 0
					for _, fs := range list {
						if filterCode != "all" && string(fs.Status) != filterCode {
							continue
						}
						shown++
						fsRef := fs
						active := fsRef.ID == selID
						m.Button("").OnClick(func() {
							a.selectForeshadowByID(fsRef.ID)
						}).Style(
							s.Width(s.Fill),
							s.Justify(s.Start),
							s.Padding(10, 12),
							s.Radius(8),
							s.Overflow(s.Clip),
							s.Background(a.colors.BgBase),
							s.BorderWidth(1),
							s.BorderColor(a.colors.BorderSubtle),
							s.When(active, s.BorderColor(a.colors.AccentPrimary), s.Background(a.colors.HighlightBg)),
						).Children(func() {
							m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
									m.Text(fsRef.Title).Style(a.contentFontStyle(), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
									m.Badge(foreshadowStatusToLabel(string(fsRef.Status))).Style(s.NoShrink(true))
								})
								m.Text(fmt.Sprintf("埋设：%s · %s", a.chapterDisplayNum(fsRef.PlantedChapter), singleLinePreviewText(fsRef.Rule, 28))).Style(
									a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.MaxLines(2),
								)
							})
						})
					}
					if shown == 0 {
						m.Text("当前筛选条件下没有伏笔。").Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
					}
				})
			})
		},
		func() {
			m.Dynamic(func() {
				idx := a.selectedForeshadowIndex()
				list := a.Foreshadows.Get()
				if idx < 0 || idx >= len(list) {
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
						m.Text("请在左侧选择一个伏笔条目查看详情，或点击右上角「＋ 新增伏笔」。").Style(a.uiBody(), s.TextColor(a.colors.TextSecondary))
					})
					return
				}
				fs := list[idx]
				m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
					m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						m.Text(fs.Title).Style(a.uiTitle(), s.Grow(1), s.MinWidth(0)).Selectable()
						m.Badge(foreshadowStatusToLabel(string(fs.Status)))
						m.Button("复制规则").OnClick(func() {
							a.copyToClipboard(fmt.Sprintf("%s（%s）\n埋设：%s\n规则：%s",
								fs.Title, foreshadowStatusToLabel(string(fs.Status)), a.chapterDisplayNum(fs.PlantedChapter), fs.Rule), "伏笔规则")
						}).Style(a.uiSmall())
						m.Button("删除").OnClick(func() { a.DeleteSelectedForeshadowing() }).Style(a.uiSmall(), s.TextColor(a.colors.AccentWarning))
						m.PrimaryButton("编辑").OnClick(func() { a.OpenEditForeshadowDialog() })
					})

					m.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
						m.Badge("ID: " + fs.ID)
						m.Badge("埋设章节：" + a.chapterDisplayNum(fs.PlantedChapter))
						for _, rid := range fs.RelatedChapters {
							m.Badge("关联：" + a.chapterDisplayNum(rid))
						}
					})

					m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						m.Text("硬性规则与回收条件").Style(a.uiCaption(), s.FontWeight(s.Bold), s.TextColor(a.colors.TextSecondary))
						m.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle)).Children(func() {
							a.markdownViewer(func() string { return fs.Rule }, "暂无规则描述，点击右上角「编辑」补充。")
						})
					})
				})
			})
		},
	)
}

func (a *App) foreshadowFormDialog() {
	m.Dialog(a.FSDialogOpen, func(panel m.Element) {
		panel.Style(a.dialogPanelStyle(840))
		m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			m.Text(func() string {
				if a.FSDialogMode.Get() == "create" {
					return "新增伏笔"
				}
				return "编辑伏笔"
			}).Style(a.uiHeading(), s.Grow(1))
			m.Button("取消").OnClick(func() { a.FSDialogOpen.Set(false) })
		})

		m.ScrollView().Style(s.Grow(1), s.MinHeight(400), s.MaxHeight(640), s.Width(s.Fill)).Children(func() {
			m.Column().Style(s.Width(s.Fill), s.Gap(10), s.Padding(2)).Children(func() {
				m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					m.Text("伏笔标题 *").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
					m.TextInput(a.FSFormTitle).MaxLength(60).Placeholder("例如：断铁剑的魔力阻断").Style(s.Width(s.Fill), a.inputFontStyle())
				})

				m.Dynamic(func() {
					chapLabels, _ := a.chapterSelectLabels()
					m.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
						m.Column().Style(s.Width(170), s.Gap(4)).Children(func() {
							m.Text("追踪状态").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							m.Select(a.FSFormStatus, foreshadowStatusOptions()).Label("状态").Style(s.Width(s.Fill))
						})
						m.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
							m.Text("埋设章节").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							if len(chapLabels) > 0 {
								m.Select(a.FSFormPlantedChapter, chapLabels).Label("埋设章节").Style(s.Width(s.Fill))
							}
						})
					})
				})

				m.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					m.Text("关联章节（点击勾选）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
					m.Dynamic(func() {
						rel := a.FSFormRelatedIDs.Get()
						m.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
							for _, ch := range a.Chapters.Get() {
								cid := ch.ID
								checked := slices.Contains(rel, cid)
								prefix := "○ "
								if checked {
									prefix = "✓ "
								}
								m.Button(prefix + a.chapterDisplayNum(cid)).OnClick(func() {
									cur := slices.Clone(a.FSFormRelatedIDs.Peek())
									if slices.Contains(cur, cid) {
										cur = slices.DeleteFunc(cur, func(v string) bool { return v == cid })
									} else {
										cur = append(cur, cid)
									}
									a.FSFormRelatedIDs.Set(cur)
								}).Style(a.uiSmall(), s.When(checked, s.BorderColor(a.colors.AccentPrimary), s.TextColor(a.colors.AccentPrimary)))
							}
						})
					})
				})

				m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					m.Text("伏笔硬性规则与回收条件（支持 Markdown）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
					m.TextArea(a.FSFormRule).Lines(6, 18).Style(s.Width(s.Fill), a.inputFontStyle())
				})
			})
		})

		m.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			m.Show(func() bool { return a.FSDialogMode.Get() == "edit" }, func() {
				m.Button("删除伏笔").OnClick(func() { a.DeleteSelectedForeshadowing() }).Style(s.TextColor(a.colors.AccentWarning))
			})
			m.Spacer()
			m.Button("取消").OnClick(func() { a.FSDialogOpen.Set(false) })
			m.PrimaryButton(func() string {
				if a.FSDialogMode.Get() == "create" {
					return "确认创建"
				}
				return "保存修改"
			}).OnClick(func() { a.SubmitForeshadowDialog() })
		})
	})
}

// ============================================================================
// 4. Timeline Master-Detail
// ============================================================================

func (a *App) selectTimelineByID(id string) {
	a.SelectedTimelineID.Set(id)
	a.TimelineEditing.Set(false)
	for _, ev := range a.Timeline.Peek() {
		if ev.ID == id {
			a.TLFormAnchor.Set(ev.Anchor)
			a.TLFormEvent.Set(ev.Event)
			a.TLFormChapter.Set(a.chapterSelectLabelByID(ev.ChapterID))
			a.TLFormCharIDs.Set(slices.Clone(ev.Characters))
			return
		}
	}
	a.TLFormAnchor.Set("")
	a.TLFormEvent.Set("")
	a.TLFormChapter.Set("")
	a.TLFormCharIDs.Set(nil)
}

func (a *App) selectedTimelineIndex() int {
	id := a.SelectedTimelineID.Peek()
	for i, ev := range a.Timeline.Peek() {
		if ev.ID == id {
			return i
		}
	}
	return -1
}

func (a *App) CreateTimelineEvent() {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil {
		return
	}
	chID, anchor, title := "", "待定时间点", "新时间线事件"
	if ch != nil {
		chID = ch.ID
		if ch.TimelineAnchor != "" {
			anchor = ch.TimelineAnchor
		}
		title = ch.Title + " 关键节点"
	} else if len(a.Chapters.Peek()) > 0 {
		first := a.Chapters.Peek()[0]
		chID = first.ID
		if first.TimelineAnchor != "" {
			anchor = first.TimelineAnchor
		}
	}
	list := slices.Clone(a.Timeline.Peek())
	id := "tl_" + shortID()
	item := model.TimelineEvent{
		ID:        id,
		Anchor:    anchor,
		Event:     title,
		ChapterID: chID,
	}
	list = append(list, item)
	if err := a.Repo.SaveTimeline(book.DirName, list); err != nil {
		a.toast("创建时间节点失败: " + err.Error())
		return
	}
	a.Timeline.Set(list)
	a.selectTimelineByID(id)
	a.TimelineEditing.Set(true)
	a.toast("已新增时间线事件")
}

func (a *App) SaveSelectedTimelineEvent() {
	book := a.currentBook()
	idx := a.selectedTimelineIndex()
	if book == nil || idx < 0 {
		return
	}
	eventText := strings.TrimSpace(a.TLFormEvent.Peek())
	if eventText == "" {
		a.toast("事件描述不能为空")
		return
	}
	_, byLabel := a.chapterSelectLabels()
	list := slices.Clone(a.Timeline.Peek())
	ev := list[idx]
	ev.Anchor = strings.TrimSpace(a.TLFormAnchor.Peek())
	ev.Event = eventText
	if chID := byLabel[a.TLFormChapter.Peek()]; chID != "" {
		ev.ChapterID = chID
	}
	ev.Characters = slices.Clone(a.TLFormCharIDs.Peek())
	list[idx] = ev
	if err := a.Repo.SaveTimeline(book.DirName, list); err != nil {
		a.toast("保存时间节点失败: " + err.Error())
		return
	}
	a.Timeline.Set(list)
	a.TimelineEditing.Set(false)
	a.toast("已保存时间节点「" + ev.Anchor + "」")
}

func (a *App) MoveSelectedTimelineEvent(delta int) {
	book := a.currentBook()
	idx := a.selectedTimelineIndex()
	list := slices.Clone(a.Timeline.Peek())
	target := idx + delta
	if book == nil || idx < 0 || target < 0 || target >= len(list) {
		return
	}
	list[idx], list[target] = list[target], list[idx]
	if err := a.Repo.SaveTimeline(book.DirName, list); err != nil {
		a.toast("调整时间线顺序失败: " + err.Error())
		return
	}
	a.Timeline.Set(list)
}

func (a *App) DeleteSelectedTimelineEvent() {
	book := a.currentBook()
	idx := a.selectedTimelineIndex()
	if book == nil || idx < 0 {
		return
	}
	list := slices.Clone(a.Timeline.Peek())
	list = slices.Delete(list, idx, idx+1)
	if err := a.Repo.SaveTimeline(book.DirName, list); err != nil {
		a.toast("删除时间节点失败: " + err.Error())
		return
	}
	a.Timeline.Set(list)
	if len(list) > 0 {
		a.selectTimelineByID(list[0].ID)
	} else {
		a.selectTimelineByID("")
	}
	a.toast("已删除该时间节点")
}

func (a *App) timelineView() {
	a.masterDetailShell(
		"时间线事件表",
		"点击左侧时间节点即可编辑、调整先后顺序、关联角色或直接跳转对应章节正文；支持 @时间锚点 引用",
		func() {
			m.PrimaryButton("＋ 新增时间节点").OnClick(func() { a.CreateTimelineEvent() })
		},
		func() {
			m.Dynamic(func() {
				selID := a.SelectedTimelineID.Get()
				list := a.Timeline.Get()
				if len(list) == 0 {
					m.Text("暂无时间线事件，点击右上角「＋ 新增时间节点」。").Style(a.uiCaption(), s.TextColor(a.colors.TextSecondary))
					return
				}
				m.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
					for _, ev := range list {
						evRef := ev
						active := evRef.ID == selID
						m.Button("").OnClick(func() {
							a.selectTimelineByID(evRef.ID)
						}).Style(
							s.Width(s.Fill),
							s.Justify(s.Start),
							s.Padding(10, 12),
							s.Radius(8),
							s.Overflow(s.Clip),
							s.Background(a.colors.BgBase),
							s.BorderWidth(1),
							s.BorderColor(a.colors.BorderSubtle),
							s.When(active, s.BorderColor(a.colors.AccentPrimary), s.Background(a.colors.HighlightBg)),
						).Children(func() {
							m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
								m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
									m.Badge(singleLinePreviewText(evRef.Anchor, 14)).Style(s.NoShrink(true))
									m.Text(a.chapterDisplayNum(evRef.ChapterID)).Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary), s.NoShrink(true))
								})
								m.Text(singleLinePreviewText(evRef.Event, 40)).Style(a.contentFontStyle(), s.FontWeight(s.Semibold), s.MaxLines(2))
							})
						})
					}
				})
			})
		},
		func() {
			m.Dynamic(func() {
				idx := a.selectedTimelineIndex()
				list := a.Timeline.Get()
				if idx < 0 || idx >= len(list) {
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
						m.Text("请在左侧选择一个时间节点查看详情。").Style(a.uiBody(), s.TextColor(a.colors.TextSecondary))
					})
					return
				}
				ev := list[idx]
				editing := a.TimelineEditing.Get()
				charNameByID := make(map[string]string, len(a.Characters.Get()))
				for _, c := range a.Characters.Get() {
					charNameByID[c.ID] = c.Name
				}

				if !editing {
					m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
						m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
							title := ev.Anchor
							if title == "" {
								title = "时间线节点"
							}
							m.Text(title).Style(a.uiTitle(), s.Grow(1), s.MinWidth(0)).Selectable()
							m.Button("上移").Disabled(func() bool { return idx == 0 }).OnClick(func() { a.MoveSelectedTimelineEvent(-1) }).Style(a.uiSmall())
							m.Button("下移").Disabled(func() bool { return idx >= len(list)-1 }).OnClick(func() { a.MoveSelectedTimelineEvent(1) }).Style(a.uiSmall())
							m.Button("复制").OnClick(func() {
								a.copyToClipboard(fmt.Sprintf("[%s] %s（%s）", ev.Anchor, ev.Event, a.chapterDisplayNum(ev.ChapterID)), "时间节点")
							}).Style(a.uiSmall())
							m.Button("跳转正文 →").OnClick(func() {
								if ev.ChapterID != "" {
									a.selectChapter(ev.ChapterID, true)
									a.ActiveView.Set(ViewEditor)
								}
							}).Style(a.uiSmall())
							m.Button("删除").OnClick(func() { a.DeleteSelectedTimelineEvent() }).Style(a.uiSmall(), s.TextColor(a.colors.AccentWarning))
							m.PrimaryButton("编辑").OnClick(func() {
								a.selectTimelineByID(ev.ID)
								a.TimelineEditing.Set(true)
							})
						})

						m.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
							if ev.ChapterID != "" {
								m.Badge("关联章节：" + a.chapterDisplayNum(ev.ChapterID))
							}
							for _, cid := range ev.Characters {
								if name := charNameByID[cid]; name != "" {
									m.Badge("角色：" + name)
								}
							}
						})

						m.Column().Style(s.Width(s.Fill), s.Padding(12), s.Radius(6), s.Background(a.colors.BgCard), s.BorderWidth(1), s.BorderColor(a.colors.BorderSubtle)).Children(func() {
							a.markdownViewer(func() string { return ev.Event }, "暂无事件描述，点击右上角「编辑」补充。")
						})
					})
					return
				}

				chapLabels, _ := a.chapterSelectLabels()
				m.Column().Style(a.cardStyle(), s.Background(a.colors.BgBase)).Children(func() {
					m.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
						m.Text("编辑时间线节点").Style(a.uiHeading(), s.Grow(1))
						m.Button("取消").OnClick(func() {
							a.selectTimelineByID(ev.ID)
						}).Style(a.uiSmall())
						m.PrimaryButton("保存修改").OnClick(func() { a.SaveSelectedTimelineEvent() })
					})

					m.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
						m.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
							m.Text("时间锚点（可用于 @引用）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							m.TextInput(a.TLFormAnchor).Style(s.Width(s.Fill), a.inputFontStyle())
						})
						m.Column().Style(s.Width(240), s.Gap(4)).Children(func() {
							m.Text("关联章节").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
							if len(chapLabels) > 0 {
								m.Select(a.TLFormChapter, chapLabels).Label("关联章节").Style(s.Width(s.Fill))
							}
						})
					})

					m.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						m.Text("关键事件描述").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
						m.TextArea(a.TLFormEvent).Lines(4, 10).Style(s.Width(s.Fill), a.inputFontStyle())
					})

					m.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						m.Text("涉及角色（点击勾选）").Style(a.uiSmall(), s.TextColor(a.colors.TextSecondary))
						m.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
							selChars := a.TLFormCharIDs.Get()
							for _, c := range a.Characters.Get() {
								cid := c.ID
								checked := slices.Contains(selChars, cid)
								prefix := "○ "
								if checked {
									prefix = "✓ "
								}
								m.Button(prefix + c.Name).OnClick(func() {
									cur := slices.Clone(a.TLFormCharIDs.Peek())
									if slices.Contains(cur, cid) {
										cur = slices.DeleteFunc(cur, func(v string) bool { return v == cid })
									} else {
										cur = append(cur, cid)
									}
									a.TLFormCharIDs.Set(cur)
								}).Style(a.uiSmall(), s.When(checked, s.BorderColor(a.colors.AccentPrimary), s.TextColor(a.colors.AccentPrimary)))
							}
						})
					})
				})
			})
		},
	)
}

func singleLinePreviewText(s string, maxRunes int) string {
	clean := strings.Join(strings.Fields(s), " ")
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return string(runes[:maxRunes]) + "…"
}

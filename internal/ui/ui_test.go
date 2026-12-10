package ui

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/config"
	"github.com/gzp233/goWrite/internal/editor"
	"github.com/gzp233/goWrite/internal/model"
	"github.com/gzp233/goWrite/internal/store"
	"github.com/gzp233/goWrite/internal/updater"
)

func TestAppHeadlessRenderAndWorkflow(t *testing.T) {
	ws := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "GoWrite", "config.yaml")
	cfg := config.Default()
	cfg.WorkspaceDir = ws
	cfg.Updater.AutoCheckOnStartup = false

	repo := store.NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	idx, err := store.OpenSQLiteIndex(filepath.Join(ws, ".cache", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()

	app, err := NewApp(cfg, cfgPath, repo, idx, nil)
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	defer app.StopBackground()

	// Search & snapshot workflow
	app.RunSearch("断铁剑")
	if len(app.SearchResults.Peek()) == 0 {
		t.Fatalf("expected search hits for 断铁剑")
	}
	app.Bridge.Doc.InsertText("\n\n新增一段测试文字。")
	app.Dirty.Set(app.Bridge.MarkChanged())
	app.SaveCurrentChapter("单元测试保存")
	if app.SnapshotCount.Peek() == 0 {
		t.Fatalf("expected snapshot created after content change")
	}

	// Chapter display label must format as 第X章 instead of raw ID (in 《天道破晓》 order: ch_012=1, ch_040=2, ch_085=3)
	if got := app.chapterDisplayNum("ch_012"); got != "第1章" {
		t.Fatalf("expected 第1章 for ch_012, got %q", got)
	}
	if got := app.chapterDisplayNum("ch_092"); got != "第92章" {
		t.Fatalf("expected 第92章 fallback for ch_092, got %q", got)
	}

	// Move chapter relative via dialog signals
	app.OpenMoveChapterDialog("ch_085", "第85章", false)
	app.MoveTargetPos.Set("1")
	app.ConfirmMoveChapter()
	if app.currentBook().OrderedChapterIDs()[0] != "ch_085" {
		t.Fatalf("expected ch_085 moved before ch 1, got %v", app.currentBook().OrderedChapterIDs())
	}

	// Novel management: create new book via modal state
	app.NewBookOpen.Set(true)
	app.NewBookTitle.Set("沧澜剑录")
	app.NewBookDesc.Set("新书测试")
	app.NewBookGoal.Set("5000")
	app.CreateNewBook()
	if app.NewBookOpen.Peek() || len(app.Books.Peek()) != 2 || app.CurrentBookName.Peek() != "沧澜剑录" {
		t.Fatalf("expected new book created, dialog closed, and selected, got open=%v count=%d name=%q", app.NewBookOpen.Peek(), len(app.Books.Peek()), app.CurrentBookName.Peek())
	}

	// Toolbar font/size changes persist
	app.EditorFontLabel.Set("宋体 (Songti SC)")
	app.EditorFontSizeLabel.Set("20 号字")
	app.applyEditorTypographyFromToolbar()
	if app.FontSize.Peek() != 20 {
		t.Fatalf("expected editor font size 20, got %v", app.FontSize.Peek())
	}

	// In-app config save persists to user config path (including UI font/size)
	app.SettingSaveMode.Set(SaveLabelIntervalAndClose)
	app.SettingIntervalSec.Set("45")
	app.SettingUIFont.Set("苹方 (PingFang SC)")
	app.SettingUIFontSize.Set("15 号字")
	app.SettingDSAPIKey.Set("sk-ui-saved")
	app.SaveAppConfig()
	reloaded, err := config.Load(cfgPath)
	if err != nil || reloaded.AutoSaveIntervalSec != 45 || reloaded.UIFont != "PingFang SC" || reloaded.UIFontSize != 15 || reloaded.EditorFontSize != 20 || reloaded.AI.DeepSeek.APIKey != "sk-ui-saved" {
		t.Fatalf("expected in-app saved config persisted, got %+v err=%v", reloaded, err)
	}

	// Headless UI renders across key views and narrow width (toolbar wrapping) without writing signals in view body
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	for _, vk := range []ViewKind{ViewEditor, ViewBooks, ViewCharacters, ViewSettings} {
		app.ActiveView.Set(vk)
		img := m.Render(app.View, 980, 720, 1)
		if img == nil || img.Bounds().Dx() != 980 || img.Bounds().Dy() != 720 {
			t.Fatalf("unexpected headless render for view %s: %+v", vk, img)
		}
	}
	app.ActiveView.Set(ViewEditor)
	app.HistoryOpen.Set(true)
	if img := m.Render(app.View, 980, 720, 1); img == nil {
		t.Fatalf("expected history dialog render")
	}
	app.HistoryOpen.Set(false)

	if strings.Contains(logBuf.String(), "writes a signal") {
		t.Fatalf("unexpected mygo signal write warning during view render:\n%s", logBuf.String())
	}
}

// newHeadlessApp builds an App over a throwaway workspace with the sample book.
func newHeadlessApp(t *testing.T) (*App, *config.Config) {
	t.Helper()
	ws := t.TempDir()
	cfg := config.Default()
	cfg.WorkspaceDir = ws
	cfg.Updater.AutoCheckOnStartup = false
	repo := store.NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	idx, err := store.OpenSQLiteIndex(filepath.Join(ws, ".cache", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	app, err := NewApp(cfg, filepath.Join(t.TempDir(), "config.yaml"), repo, idx, nil)
	if err != nil {
		idx.Close()
		t.Fatalf("NewApp: %v", err)
	}
	t.Cleanup(func() {
		app.StopBackground()
	})
	return app, cfg
}

func TestDeleteLastBookClearsDataAndLeavesEmptyWorkspace(t *testing.T) {
	app, _ := newHeadlessApp(t)
	if !app.HasBooks.Peek() {
		t.Fatalf("expected a book from bootstrap")
	}
	book := app.currentBook()
	if book == nil {
		t.Fatalf("expected a current book")
	}

	app.OpenDeleteBookDialog(book)
	app.DeleteBookPermanently(book.DirName)

	if app.HasBooks.Peek() {
		t.Fatalf("expected HasBooks false after deleting the only novel")
	}
	if app.currentBook() != nil || app.currentChapter() != nil {
		t.Fatalf("expected no current book/chapter after deletion")
	}
	if app.ActiveChapterID.Peek() != "" || app.ChapterTitle.Peek() != "" {
		t.Fatalf("chapter state must be cleared, got id=%q title=%q", app.ActiveChapterID.Peek(), app.ChapterTitle.Peek())
	}
	if app.Bridge.PlainText() != "" {
		t.Fatalf("editor should be empty, got %q", app.Bridge.PlainText())
	}
	if _, err := os.Stat(app.Repo.BookDir(book.DirName)); !os.IsNotExist(err) {
		t.Fatalf("book directory must be gone, stat err=%v", err)
	}
	// Restarting over the same workspace must not recreate the sample book.
	repo := store.NewFSRepo(app.Repo.WorkspaceDir)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	if books, err := repo.ListBooks(); err != nil || len(books) != 0 {
		t.Fatalf("sample book must stay deleted across restarts, got %d err=%v", len(books), err)
	}
	// The empty workspace must still render.
	if img := m.Render(app.View, 980, 720, 1); img == nil {
		t.Fatalf("expected empty workspace to render")
	}
}

func TestExternalChangeReloadsCleanChapterAndBacksUpDirtyOne(t *testing.T) {
	app, _ := newHeadlessApp(t)
	book := app.currentBook()
	if book == nil {
		t.Fatal("expected book")
	}
	ch := app.currentChapter()
	if ch == nil {
		t.Fatal("expected chapter")
	}
	chapterPath := filepath.Join(app.Repo.BookDir(book.DirName), "chapters", ch.FileName)

	// 1. Clean editor: an external write is loaded into the UI.
	if err := os.WriteFile(chapterPath, []byte("---\nid: "+ch.ID+"\ntitle: 外部标题\n---\n\n外部改写的正文。"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.handleExternalChange(chapterPath)
	if got := app.Bridge.PlainText(); !strings.Contains(got, "外部改写的正文") {
		t.Fatalf("external body should be reloaded, got %q", got)
	}
	if app.ChapterTitle.Peek() != "外部标题" {
		t.Fatalf("external title should be reloaded, got %q", app.ChapterTitle.Peek())
	}

	// 2. Dirty editor: the disk version is preserved as a conflict copy on save.
	app.Bridge.Doc.InsertText("\n\n本地未保存段落。")
	app.Dirty.Set(app.Bridge.MarkChanged())
	if err := os.WriteFile(chapterPath, []byte("---\nid: "+ch.ID+"\ntitle: 又改一次\n---\n\n同步引擎写入的新正文。"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.handleExternalChange(chapterPath)
	app.SaveCurrentChapter("测试保存")

	entries, err := os.ReadDir(filepath.Dir(chapterPath))
	if err != nil {
		t.Fatal(err)
	}
	var conflict string
	for _, ent := range entries {
		if strings.Contains(ent.Name(), ".conflict-") {
			conflict = ent.Name()
		}
	}
	if conflict == "" {
		t.Fatalf("expected a conflict copy holding the external body, entries=%v", entries)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(chapterPath), conflict))
	if err != nil || !strings.Contains(string(raw), "同步引擎写入的新正文") {
		t.Fatalf("conflict copy must hold the external version, got %q err=%v", string(raw), err)
	}
	if body := app.Bridge.PlainText(); !strings.Contains(body, "本地未保存段落") {
		t.Fatalf("local unsaved text must survive, got %q", body)
	}
}

func TestManualOnlyModeAsksBeforeDiscardingEdits(t *testing.T) {
	app, cfg := newHeadlessApp(t)
	cfg.SaveMode = config.SaveModeManualOnly

	first := app.currentChapter()
	if first == nil || len(app.Chapters.Peek()) < 2 {
		t.Fatalf("expected at least two chapters")
	}
	other := app.Chapters.Peek()[0]
	if other.ID == first.ID {
		other = app.Chapters.Peek()[1]
	}

	app.Bridge.Doc.InsertText("\n\n尚未保存的段落。")
	app.Dirty.Set(true)

	app.selectChapter(other.ID, true)
	if !app.UnsavedOpen.Peek() {
		t.Fatalf("expected the unsaved-changes prompt, editor switched silently")
	}
	if app.ActiveChapterID.Peek() != first.ID {
		t.Fatalf("chapter must not switch before the user answers, got %q", app.ActiveChapterID.Peek())
	}

	// Save and continue keeps the text on disk and then switches.
	app.ResolveUnsaved("save")
	if app.UnsavedOpen.Peek() {
		t.Fatalf("prompt should be closed")
	}
	if app.ActiveChapterID.Peek() != other.ID {
		t.Fatalf("expected to switch after saving, got %q", app.ActiveChapterID.Peek())
	}
	saved, err := os.ReadFile(filepath.Join(app.Repo.BookDir(app.CurrentBookDir.Peek()), "chapters", first.FileName))
	if err != nil || !strings.Contains(string(saved), "尚未保存的段落") {
		t.Fatalf("saved chapter must contain the edits, got %q err=%v", string(saved), err)
	}
}

func TestManualOnlyDiscardLeavesDiskUntouched(t *testing.T) {
	app, cfg := newHeadlessApp(t)
	cfg.SaveMode = config.SaveModeManualOnly
	first := app.currentChapter()
	other := app.Chapters.Peek()[0]
	if other.ID == first.ID {
		other = app.Chapters.Peek()[1]
	}
	before, err := os.ReadFile(filepath.Join(app.Repo.BookDir(app.CurrentBookDir.Peek()), "chapters", first.FileName))
	if err != nil {
		t.Fatal(err)
	}

	app.Bridge.Doc.InsertText("\n\n丢弃这段。")
	app.Dirty.Set(true)
	app.selectChapter(other.ID, true)
	app.ResolveUnsaved("discard")

	if app.ActiveChapterID.Peek() != other.ID {
		t.Fatalf("expected to switch after discarding, got %q", app.ActiveChapterID.Peek())
	}
	after, err := os.ReadFile(filepath.Join(app.Repo.BookDir(app.CurrentBookDir.Peek()), "chapters", first.FileName))
	if err != nil || string(after) != string(before) {
		t.Fatalf("discard must not write the abandoned edit")
	}
}

func TestManualOnlyProtectsEditsWhenSwitchingBooks(t *testing.T) {
	app, cfg := newHeadlessApp(t)
	cfg.SaveMode = config.SaveModeManualOnly

	first := app.currentBook()
	if _, err := app.Repo.CreateBook("第二本小说", "", 3000); err != nil {
		t.Fatal(err)
	}
	if err := app.refreshBooks(); err != nil {
		t.Fatal(err)
	}
	second := ""
	for _, b := range app.Books.Peek() {
		if b.DirName != first.DirName {
			second = b.DirName
		}
	}
	if second == "" {
		t.Fatalf("expected a second book")
	}

	app.Bridge.Doc.InsertText("\n\n跨书切换前的草稿。")
	app.Dirty.Set(true)
	app.OpenBook(second)

	if !app.UnsavedOpen.Peek() {
		t.Fatalf("switching books must ask before discarding edits")
	}
	if app.CurrentBookDir.Peek() != first.DirName {
		t.Fatalf("book must not switch before the user answers")
	}
	app.ResolveUnsaved("save")
	if app.CurrentBookDir.Peek() != second {
		t.Fatalf("expected switch to %q after saving, got %q", second, app.CurrentBookDir.Peek())
	}
}

func TestExportFileNameCannotEscapeWorkspace(t *testing.T) {
	for _, title := range []string{"../../escape", `..\..\escape`, "a/b:c*?", "   ", "."} {
		name := exportFileName(title, store.ExportWebNovel)
		if strings.ContainsAny(name, `/\`) {
			t.Fatalf("title %q produced a path separator in %q", title, name)
		}
		if strings.Contains(name, "..") {
			t.Fatalf("title %q produced a traversal segment in %q", title, name)
		}
		if name == "" || strings.HasPrefix(name, ".") {
			t.Fatalf("title %q produced an unusable name %q", title, name)
		}
	}
}

func TestExportWritesInsideWorkspace(t *testing.T) {
	app, _ := newHeadlessApp(t)
	book := app.currentBook()
	book.Title = "../../escape_title"

	app.SaveExportToFile(store.ExportWebNovel)

	if _, err := os.Stat(filepath.Join(filepath.Dir(app.Cfg.WorkspaceDir), "escape_title_webnovel.txt")); err == nil {
		t.Fatalf("export escaped the workspace")
	}
	entries, err := os.ReadDir(app.Cfg.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ent := range entries {
		if strings.HasSuffix(ent.Name(), "_webnovel.txt") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected the export inside the workspace, entries=%v", entries)
	}
}

func TestEditorDiffStaysCheapOnLongChapters(t *testing.T) {
	base := strings.Repeat("残阳如血，天元山顶的罡风呼啸而过。", 300) // ~4800 runes
	edited := strings.Repeat("残阳如血，天元山巅的罡风呼啸而过。", 300)

	start := time.Now()
	segs := editor.ComputeRuneDiff(base, edited)
	elapsed := time.Since(start)

	if len(segs) == 0 {
		t.Fatalf("expected diff segments")
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("diff took %s, expected the bounded algorithm to stay fast", elapsed)
	}
	// Equal+Insert must reconstruct the new text, Equal+Delete the old one.
	var newText, oldText strings.Builder
	for _, seg := range segs {
		switch seg.Op {
		case editor.DiffEqual:
			newText.WriteString(seg.Text)
			oldText.WriteString(seg.Text)
		case editor.DiffInsert:
			newText.WriteString(seg.Text)
		case editor.DiffDelete:
			oldText.WriteString(seg.Text)
		}
	}
	if newText.String() != edited {
		t.Fatalf("diff must reconstruct the new text")
	}
	if oldText.String() != base {
		t.Fatalf("diff must reconstruct the old text")
	}
}

func TestConflictHintsUseBookRulesNotHardcodedNovel(t *testing.T) {
	app, _ := newHeadlessApp(t)
	book := app.currentBook()
	ch := app.currentChapter()
	if book == nil || ch == nil {
		t.Fatal("expected book and chapter")
	}

	// The sample book's shipped rule should fire on the seeded contradiction.
	app.ActiveChapterID.Set("ch_085")
	ch085 := app.currentChapter()
	hints := app.localRuleHints(book, ch085, "他左手食指轻轻敲击着剑鞘")
	if len(hints) == 0 {
		t.Fatalf("expected the book's own rule to fire")
	}

	// A different novel with no rules must produce no hints at all: nothing
	// about any particular story may be baked into the app.
	other, err := app.Repo.CreateBook("无规则小说", "", 3000)
	if err != nil {
		t.Fatal(err)
	}
	otherCh, err := app.Repo.CreateChapter(other, other.Volumes[0].ID, "第1章")
	if err != nil {
		t.Fatal(err)
	}
	otherCh.Characters = []string{"linyuan"}
	if hints := app.localRuleHints(other, otherCh, "他左手食指轻轻敲击着剑鞘"); len(hints) != 0 {
		t.Fatalf("a book without rules must not inherit sample logic, got %+v", hints)
	}
}

func TestConflictRuleRoundTrip(t *testing.T) {
	app, _ := newHeadlessApp(t)
	book := app.currentBook()
	rules := []model.ConflictRule{
		{ID: "r1", Title: "断剑不可复原", StateContains: "断剑", TextContains: "完好的剑"},
	}
	if err := app.Repo.SaveConflictRules(book.DirName, rules); err != nil {
		t.Fatal(err)
	}
	loaded, err := app.Repo.LoadConflictRules(book.DirName)
	if err != nil || len(loaded) != 1 || loaded[0].ID != "r1" {
		t.Fatalf("rules did not round-trip: %+v err=%v", loaded, err)
	}

	app.Characters.Set([]*model.Character{{
		ID: "c1", Name: "剑客",
		StateLog: []model.StateLogEntry{{ChapterID: "ch_012", Label: "断剑无法复原"}},
	}})
	hints := app.localRuleHints(book, app.Chapters.Peek()[0], "他抽出一柄完好的剑")
	if len(hints) != 1 {
		t.Fatalf("expected the custom rule to fire, got %+v", hints)
	}
}

func TestSaveFailurePreventsChapterChange(t *testing.T) {
	app, _ := newHeadlessApp(t)
	active := app.currentChapter()
	other := app.Chapters.Peek()[0]
	dir := filepath.Join(app.Repo.BookDir(app.currentBook().DirName), "chapters")
	if err := os.Rename(dir, dir+"-backup"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("cannot write chapter here"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.Bridge.Doc.InsertText("未保存正文")
	app.Dirty.Set(true)
	app.selectChapter(other.ID, true)
	if app.ActiveChapterID.Peek() != active.ID || !app.Dirty.Peek() {
		t.Fatal("editor left the chapter despite the save error")
	}
}

func TestWorkspaceSwitchSavesDraft(t *testing.T) {
	app, _ := newHeadlessApp(t)
	file := filepath.Join(app.Repo.BookDir(app.currentBook().DirName), "chapters", app.currentChapter().FileName)
	app.Bridge.Doc.InsertText("工作区切换前的正文")
	app.Dirty.Set(true)
	workspace := t.TempDir()
	app.SettingWorkspace.Set(workspace)
	app.SaveAppConfig()
	raw, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(raw), "工作区切换前的正文") || app.Cfg.WorkspaceDir != workspace {
		t.Fatalf("workspace switch did not save the current draft: %v", err)
	}
}

func TestRenamedChapterCannotOverwriteAnotherChapter(t *testing.T) {
	app, _ := newHeadlessApp(t)
	active := app.currentChapter()
	chapterDir := filepath.Join(app.Repo.BookDir(app.currentBook().DirName), "chapters")
	originalPath := filepath.Join(chapterDir, active.FileName)
	otherPath := filepath.Join(chapterDir, app.Chapters.Peek()[0].FileName)
	before, err := os.ReadFile(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	app.Bridge.Doc.InsertText("只属于当前章的未保存正文")
	app.Dirty.Set(true)
	if err := os.Rename(originalPath, originalPath+".backup"); err != nil {
		t.Fatal(err)
	}
	app.handleExternalChange(originalPath)
	if app.SaveCurrentChapter("测试") || !app.Dirty.Peek() {
		t.Fatal("save should stop while the active chapter is missing")
	}
	after, err := os.ReadFile(otherPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("another chapter changed: %v", err)
	}
	next := app.Chapters.Peek()[0]
	app.selectChapter(next.ID, true)
	app.ResolveUnsaved("recover")
	files, err := filepath.Glob(filepath.Join(filepath.Dir(app.CfgPath), "recovered-drafts", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("recovering a draft should create one local Markdown file: %v, %v", files, err)
	}
	recovered, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(recovered), "只属于当前章的未保存正文") || app.ActiveChapterID.Peek() != next.ID {
		t.Fatalf("draft was not recovered before navigating: %v", err)
	}
}

func TestFinishingOldAICallKeepsCurrentCall(t *testing.T) {
	app, _ := newHeadlessApp(t)
	old := app.startAICall()
	current := app.startAICall()
	app.finishAICall(old)

	applied := false
	app.postAI(old, true, func() { t.Error("obsolete response was applied") })
	app.postAI(current, true, func() {
		applied = true
		if current.ctx.Err() != nil {
			t.Error("request was canceled before its result was applied")
		}
	})
	if !applied || current.ctx.Err() == nil {
		t.Fatal("current AI result should be applied before the request is finalized")
	}
}

func TestUpdateInstallWaitsForUnsavedDraft(t *testing.T) {
	app, cfg := newHeadlessApp(t)
	cfg.SaveMode = config.SaveModeManualOnly
	book := app.currentBook()
	chapter := app.currentChapter()
	chapterFile := filepath.Join(app.Repo.BookDir(book.DirName), "chapters", chapter.FileName)
	app.Bridge.Doc.InsertText("安装更新前未保存的正文")
	app.Dirty.Set(true)
	staged := &updater.StagedUpdate{Version: "v1.0.0"}
	app.ReadyUpdate.Set(staged)
	app.UpdateConfirmOpen.Set(true)

	started := false
	app.StartUpdateInstall = func(update *updater.StagedUpdate) error {
		raw, err := os.ReadFile(chapterFile)
		if err != nil || !strings.Contains(string(raw), "安装更新前未保存的正文") || update != staged {
			t.Fatalf("install was called before the correct draft was saved: %v", err)
		}
		started = true
		return nil
	}
	app.ConfirmUpdateInstall()
	if app.UpdateConfirmOpen.Peek() || !app.UnsavedOpen.Peek() || started {
		t.Fatal("the update should pause while the draft still needs a decision")
	}
	app.ResolveUnsaved("cancel")
	if started || !app.Dirty.Peek() {
		t.Fatal("canceling the draft prompt should leave the draft and postpone the update")
	}
	app.UpdateConfirmOpen.Set(true)
	app.ConfirmUpdateInstall()
	app.ResolveUnsaved("save")
	if !started || app.Dirty.Peek() {
		t.Fatal("install should start after the draft is saved")
	}
}

func TestMentionDetectionFilterAndBlueHighlightRanges(t *testing.T) {
	cands := []MentionCandidate{
		{Kind: "character", KindLabel: "角色", Name: "林渊", Subtitle: "筑基期"},
		{Kind: "world", KindLabel: "设定", Name: "天元魔力与神识探查", Subtitle: "修炼体系"},
		{Kind: "timeline", KindLabel: "时间线", Name: "天元历三九一年冬", Subtitle: "拾得断铁剑"},
		{Kind: "chapter", KindLabel: "章节", Name: "第12章：破庙残剑", Subtitle: "第1章"},
	}

	prompt := "结合 @天元 看看"
	// Caret right after "@天元" (rune index 7: 结合 _@天元 -> 0结,1合,2 ,3@,4天,5元 -> caret=6)
	at, q, ok := detectActiveMention(prompt, 6)
	if !ok || at != 3 || q != "天元" {
		t.Fatalf("expected active mention at=3 q=天元, got ok=%v at=%d q=%q", ok, at, q)
	}
	filtered := filterMentionCandidates(cands, q, 8)
	if len(filtered) != 2 {
		t.Fatalf("expected 2 candidates matching 天元, got %+v", filtered)
	}

	confirmed := "请检查 @林渊 在 @天元历三九一年冬 与 @未匹配名字 的状态"
	app, _ := newHeadlessApp(t)
	ranges := computeMentionRanges(confirmed, cands, app.colors.MentionFg, app.colors.MentionBg)
	if len(ranges) != 2 {
		t.Fatalf("expected 2 blue highlight ranges for matched mentions only, got %+v", ranges)
	}
	runes := []rune(confirmed)
	if got := string(runes[ranges[0].Start:ranges[0].End]); got != "@林渊" {
		t.Fatalf("first range = %q, want @林渊", got)
	}
	if got := string(runes[ranges[1].Start:ranges[1].End]); got != "@天元历三九一年冬" {
		t.Fatalf("second range = %q, want @天元历三九一年冬", got)
	}
}

func TestMasterDetailCRUDTemplatesAndAllViewsHeadlessRender(t *testing.T) {
	app, _ := newHeadlessApp(t)

	// 1. Character create, edit, state_log append/delete, delete
	beforeChars := len(app.Characters.Peek())
	app.CreateCharacter()
	if len(app.Characters.Peek()) != beforeChars+1 {
		t.Fatalf("expected character created")
	}
	app.CharFormName.Set("苏玄测试")
	app.CharFormRealm.Set("元婴")
	app.CharFormBio.Set("测试小传")
	app.SaveSelectedCharacter()
	if app.selectedCharacter().Name != "苏玄测试" {
		t.Fatalf("expected updated character name")
	}
	app.CharNewStateText.Set("新状态节点")
	app.AppendSelectedCharStateLog()
	if len(app.selectedCharacter().StateLog) < 2 {
		t.Fatalf("expected appended state log entry")
	}
	app.DeleteSelectedCharStateLog(0)
	app.DeleteSelectedCharacter()
	if len(app.Characters.Peek()) != beforeChars {
		t.Fatalf("expected character deleted")
	}

	// 2. WorldEntry create, edit, delete
	beforeWorlds := len(app.WorldEntries.Peek())
	app.CreateWorldEntry()
	app.WorldFormTitle.Set("测试法宝")
	app.WorldFormCategory.Set("器物")
	app.WorldFormContent.Set("法宝设定")
	app.SaveSelectedWorldEntry()
	if app.selectedWorldEntry().Title != "测试法宝" {
		t.Fatalf("expected updated world entry")
	}
	app.DeleteSelectedWorldEntry()
	if len(app.WorldEntries.Peek()) != beforeWorlds {
		t.Fatalf("expected world entry deleted")
	}

	// 3. Foreshadowing & Timeline CRUD
	app.CreateForeshadowing()
	app.FSFormTitle.Set("新伏笔测试")
	app.SaveSelectedForeshadowing()
	app.DeleteSelectedForeshadowing()

	app.CreateTimelineEvent()
	if !app.TimelineEditing.Peek() {
		t.Fatal("expected TimelineEditing true right after CreateTimelineEvent")
	}
	app.TLFormAnchor.Set("测试纪年")
	app.TLFormEvent.Set("测试大事件")
	app.SaveSelectedTimelineEvent()
	if app.TimelineEditing.Peek() {
		t.Fatal("expected TimelineEditing false after SaveSelectedTimelineEvent")
	}
	app.DeleteSelectedTimelineEvent()

	// 4. Unified Rules (chapter & cross-chapter, read-only by default) + Global Template + Cross-Book Copy
	app.RuleScopeFilter.Set("章内规则")
	app.CreateRule()
	if !app.RuleEditing.Peek() {
		t.Fatal("expected RuleEditing true right after CreateRule")
	}
	app.RuleFormTitle.Set("短句节奏")
	app.RuleFormScope.Set("章内规则")
	app.RuleFormDesc.Set("打斗使用短句推进。")
	app.SaveSelectedRule()
	if app.RuleEditing.Peek() {
		t.Fatal("expected RuleEditing false after SaveSelectedRule")
	}

	app.RuleScopeFilter.Set("跨章规则")
	app.CreateRule()
	app.RuleFormTitle.Set("战力体系不崩坏")
	app.RuleFormScope.Set("跨章规则")
	app.RuleFormSeverity.Set("高危")
	app.RuleFormDesc.Set("不得无铺垫跨阶秒杀。")
	app.SaveSelectedRule()
	// Selecting an existing rule resets editing mode to read-only
	if len(app.Rules.Peek()) > 0 {
		app.RuleEditing.Set(true)
		app.selectRuleByID(app.Rules.Peek()[0].ID)
		if app.RuleEditing.Peek() {
			t.Fatal("expected RuleEditing reset to false when selecting a rule")
		}
	}

	// Save current book's rules to global templates and copy to a newly created book
	app.OpenTemplateSyncDialog()
	app.SaveCurrentToGlobalTemplates()
	app.TemplateSyncOpen.Set(false)

	app.NewBookTitle.Set("跨书模板测试")
	app.CreateNewBook()
	app.OpenTemplateSyncDialog()
	app.ImportSelectedTemplates(true)
	if len(app.Rules.Peek()) == 0 {
		t.Fatal("expected rules imported from global templates")
	}
	// Cross-book copy from seeded book
	titles := app.otherBookTitles()
	if len(titles) == 0 {
		t.Fatal("expected other book available for cross-book copy")
	}
	app.loadBookTemplateChoices(titles[0])
	app.ImportSelectedTemplates(false)
	app.TemplateSyncOpen.Set(false)

	// 5. Headless render across ALL views + inspector 3 tabs + review/mention/template states with zero signal-write warnings
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	app.AIQuickOutput.Set("### 灵感建议\n- 可以让**林渊**在茶馆试探。\n\n> 注意食指状态。")
	app.SingleCheckResult.Set(&store.CheckCacheEntry{
		Title:     "单章检查（全章）",
		Provider:  "DeepSeek",
		UpdatedAt: "2026-12-09 17:40:00",
		Pills:     []string{"章内规则 1 条"},
		Issues: []store.CheckCacheIssue{
			{Evidence: "短句节奏｜通过", Message: "动作场景已使用短句推进。"},
		},
	})
	app.MultiCheckResult.Set(&store.CheckCacheEntry{
		Title:     "多章检查（全章）",
		Provider:  "DeepSeek",
		UpdatedAt: "2026-12-09 17:41:00",
		Pills:     []string{"跨章规则 1 条", "前5章摘要"},
		Issues: []store.CheckCacheIssue{
			{Evidence: "战力体系｜需修改", Message: "建议补充境界反噬代价。"},
		},
	})
	app.persistChapterAICache()
	// Reloading same chapter must restore cached single/multi check results and assist output
	if cur := app.currentChapter(); cur != nil {
		app.SingleCheckResult.Set(nil)
		app.MultiCheckResult.Set(nil)
		app.AIQuickOutput.Set("")
		app.showChapter(cur)
		if app.SingleCheckResult.Peek() == nil || app.MultiCheckResult.Peek() == nil || app.AIQuickOutput.Peek() == "" {
			t.Fatalf("expected cached check results and AI assist output restored on chapter load")
		}
	}

	app.MentionItems.Set([]MentionCandidate{{Kind: "character", KindLabel: "角色", Name: "林渊", Subtitle: "筑基"}})
	app.MentionOpen.Set(true)

	// In-chapter Find & Replace workflow
	app.Bridge.LoadMarkdown("林渊看着断铁剑，林渊又擦了擦断铁剑。")
	app.OpenChapterFind()
	app.FindQuery.Set("断铁剑")
	app.RefreshChapterFind(true)
	if len(app.FindMatches.Peek()) != 2 {
		t.Fatalf("expected 2 in-chapter matches, got %d", len(app.FindMatches.Peek()))
	}
	app.FindNextMatch()
	app.ReplaceText.Set("玄铁剑")
	app.ReplaceCurrentMatch()
	if !strings.Contains(app.Bridge.PlainText(), "玄铁剑") {
		t.Fatalf("expected single match replaced, got %q", app.Bridge.PlainText())
	}
	app.FindQuery.Set("林渊")
	app.ReplaceText.Set("苏玄")
	app.ReplaceAllInChapter()
	if strings.Contains(app.Bridge.PlainText(), "林渊") || !strings.Contains(app.Bridge.PlainText(), "苏玄") {
		t.Fatalf("expected ReplaceAllInChapter to update all matches, got %q", app.Bridge.PlainText())
	}

	allViews := []ViewKind{
		ViewEditor, ViewBooks, ViewCharacters, ViewWorld,
		ViewForeshadowing, ViewTimeline, ViewOutline,
		ViewRules, ViewSettings,
	}
	for _, vk := range allViews {
		app.ActiveView.Set(vk)
		img := m.Render(app.View, 1280, 820, 1)
		if img == nil || img.Bounds().Dx() != 1280 || img.Bounds().Dy() != 820 {
			t.Fatalf("unexpected headless render for view %s: %+v", vk, img)
		}
	}
	app.ActiveView.Set(ViewEditor)
	for _, tab := range []int{0, 1, 2} {
		app.InspectorTab.Set(tab)
		if tab == 2 {
			app.CheckScope.Set(model.RuleScopeCrossChapter)
			app.CheckBusyScope.Set(model.RuleScopeCrossChapter)
			app.ReviewBusy.Set(true)
			if img := m.Render(app.View, 1280, 820, 1); img == nil {
				t.Fatalf("expected check tab loading render")
			}
			app.ReviewBusy.Set(false)
			app.CheckBusyScope.Set("")
			app.CheckScope.Set(model.RuleScopeChapter)
		}
		if img := m.Render(app.View, 1280, 820, 1); img == nil {
			t.Fatalf("expected inspector tab %d render", tab)
		}
	}

	app.TemplateSyncOpen.Set(true)
	if img := m.Render(app.View, 980, 720, 1); img == nil {
		t.Fatal("expected template sync dialog render at 980x720")
	}
	app.TemplateSyncOpen.Set(false)

	if strings.Contains(logBuf.String(), "writes a signal") {
		t.Fatalf("unexpected mygo signal write warning during view render:\n%s", logBuf.String())
	}
}

func TestSidebarFoldersCollapsedSummaryAndModalCRUD(t *testing.T) {
	app, _ := newHeadlessApp(t)

	// 1. Default folder states: only 卷章目录 expanded
	if app.FolderWorldOpen.Peek() || app.FolderCharsOpen.Peek() || app.FolderFSOpen.Peek() || !app.FolderChaptersOpen.Peek() {
		t.Fatalf("unexpected default folder states: world=%v chars=%v fs=%v chapters=%v",
			app.FolderWorldOpen.Peek(), app.FolderCharsOpen.Peek(), app.FolderFSOpen.Peek(), app.FolderChaptersOpen.Peek())
	}

	// 2. Inspector defaults to tab 0 (辅助), summary tab edits work cleanly
	if app.InspectorTab.Peek() != 0 {
		t.Fatalf("expected default inspector tab 0, got %d", app.InspectorTab.Peek())
	}
	app.InspectorTab.Set(1)
	if chs := app.Chapters.Peek(); len(chs) > 0 {
		app.selectChapter(chs[0].ID, false)
	}
	if app.SummaryEditing.Peek() {
		t.Fatal("expected summary editing reset when switching chapters")
	}

	// 3. Character modal create & edit (including ultra-long name/realm/bio)
	beforeChars := len(app.Characters.Peek())
	app.OpenCreateCharacterDialog()
	if !app.CharDialogOpen.Peek() || app.CharDialogMode.Peek() != "create" {
		t.Fatal("expected character create modal open")
	}
	app.CharFormName.Set("林恩·灰石（Lynn Greystone 超长测试名）")
	app.CharFormRealm.Set("一阶·青铜级冒险者（公会注册 F 级）；穿越者隐藏身份")
	app.CharFormState.Set("刚在边境城镇「灰渡口」的冒险者公会完成注册，领到一枚编号 4471 的铜牌徽章。")
	app.CharFormBio.Set("## 人物经历\n- 穿越后蛰伏观察镇子。\n- **核心目标**：稳健发育。")
	if !app.SubmitCharacterDialog() {
		t.Fatal("expected character modal create submit succeed")
	}
	if app.CharDialogOpen.Peek() || len(app.Characters.Peek()) != beforeChars+1 {
		t.Fatal("expected character modal closed and new character added")
	}
	app.OpenEditCharacterDialog()
	app.CharFormRealm.Set("二阶·白银级冒险者")
	if !app.SubmitCharacterDialog() || app.selectedCharacter().Realm != "二阶·白银级冒险者" {
		t.Fatal("expected character edit modal submit to update realm")
	}

	// 4. World modal create & edit
	beforeWorlds := len(app.WorldEntries.Peek())
	app.OpenCreateWorldDialog()
	app.WorldFormTitle.Set("灰渡口工会制度")
	app.WorldFormCategory.Set("势力地理")
	app.WorldFormContent.Set("- **F 级任务**：仅限采集与巡逻。")
	if !app.SubmitWorldDialog() || len(app.WorldEntries.Peek()) != beforeWorlds+1 {
		t.Fatal("expected world modal create succeed")
	}
	app.OpenEditWorldDialog()
	app.WorldFormCategory.Set("核心设定")
	if !app.SubmitWorldDialog() || app.selectedWorldEntry().Category != "核心设定" {
		t.Fatal("expected world edit modal update")
	}

	// 5. Foreshadow modal create & edit
	beforeFS := len(app.Foreshadows.Peek())
	app.OpenCreateForeshadowDialog()
	app.FSFormTitle.Set("编号 4471 铜牌秘密")
	app.FSFormRule.Set("铜牌背面刻有旧帝国密文。")
	if !app.SubmitForeshadowDialog() || len(app.Foreshadows.Peek()) != beforeFS+1 {
		t.Fatal("expected foreshadow modal create succeed")
	}
	app.OpenEditForeshadowDialog()
	app.FSFormStatus.Set(FSFilterProgressing)
	if !app.SubmitForeshadowDialog() || app.Foreshadows.Peek()[beforeFS].Status != model.ForeshadowProgressing {
		t.Fatal("expected foreshadow edit modal update")
	}

	// 6. Outline summary edit & Markdown display
	if ch := app.currentChapter(); ch != nil {
		app.selectOutlineChapter(ch.ID)
		app.OutlineSummaryDraft.Set("### 关键转折\n- **林恩**完成首次试探。")
		app.SaveOutlineChapterSummary()
		if !strings.Contains(app.ChapterSummary.Peek(), "关键转折") {
			t.Fatal("expected outline summary edit to sync to active chapter summary")
		}
	}

	// 7. Render all 4 folders expanded, collapsed/expanded summary, outline, and all 3 dialogs
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	app.FolderWorldOpen.Set(true)
	app.FolderCharsOpen.Set(true)
	app.FolderFSOpen.Set(true)
	app.FolderChaptersOpen.Set(true)

	app.ActiveView.Set(ViewCharacters)
	if img := m.Render(app.View, 1180, 760, 1); img == nil {
		t.Fatal("expected characters view render")
	}
	app.CharDialogOpen.Set(true)
	if img := m.Render(app.View, 980, 720, 1); img == nil {
		t.Fatal("expected character modal render at 980x720")
	}
	app.CharDialogOpen.Set(false)

	app.ActiveView.Set(ViewWorld)
	app.WorldDialogOpen.Set(true)
	if img := m.Render(app.View, 980, 720, 1); img == nil {
		t.Fatal("expected world modal render at 980x720")
	}
	app.WorldDialogOpen.Set(false)

	app.ActiveView.Set(ViewForeshadowing)
	app.FSDialogOpen.Set(true)
	if img := m.Render(app.View, 980, 720, 1); img == nil {
		t.Fatal("expected foreshadow modal render at 980x720")
	}
	app.FSDialogOpen.Set(false)

	app.ActiveView.Set(ViewOutline)
	if img := m.Render(app.View, 1180, 760, 1); img == nil {
		t.Fatal("expected outline view render")
	}

	app.ActiveView.Set(ViewEditor)
	app.InspectorTab.Set(1)
	app.SummaryEditing.Set(true)
	if img := m.Render(app.View, 1180, 760, 1); img == nil {
		t.Fatal("expected inspector summary editing render")
	}

	if strings.Contains(logBuf.String(), "writes a signal") {
		t.Fatalf("unexpected mygo signal write warning during view render:\n%s", logBuf.String())
	}
}

func TestApplyExternalChangeReloadsAllBookDataAndRespectsOpenEdits(t *testing.T) {
	app, _ := newHeadlessApp(t)
	book := app.currentBook()
	ch := app.currentChapter()
	if book == nil || ch == nil {
		t.Fatal("expected initial book and chapter")
	}
	dir := book.DirName
	newChapter, err := app.Repo.CreateChapter(book, book.Volumes[0].ID, "云端新增章")
	if err != nil {
		t.Fatal(err)
	}

	// Write external updates to rules, foreshadowing, character, world, timeline, book meta, and chapter history.
	if err := app.Repo.SaveRules(dir, []model.Rule{{
		ID: "r_sync", Title: "远端同步规则", Scope: model.RuleScopeCrossChapter, Severity: "high", Enabled: true, Description: "必须同步",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := app.Repo.SaveForeshadowing(dir, []model.Foreshadowing{{
		ID: "fs_sync", Title: "远端同步伏笔", Status: model.ForeshadowPlanted, PlantedChapter: newChapter.ID, Rule: "远端规则",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := app.Repo.SaveCharacter(dir, &model.Character{
		ID: "char_sync", FileName: "char_sync.md", Name: "远端角色", Bio: "同步测试",
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Repo.SaveWorldEntry(dir, &model.WorldEntry{
		ID: "world_sync", FileName: "world_sync.md", Title: "远端世界观", Category: "地理", Content: "同步设定",
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Repo.SaveTimeline(dir, []model.TimelineEvent{{
		ID: "tl_sync", Anchor: "新历元年", Event: "远端事件", ChapterID: newChapter.ID,
	}}); err != nil {
		t.Fatal(err)
	}
	updatedBook := *book
	updatedBook.Title = "《天道破晓·云端版》"
	if err := app.Repo.SaveBook(&updatedBook); err != nil {
		t.Fatal(err)
	}
	if _, _, err := app.Snaps.CreateIfChanged(dir, ch.FileName, "远端同步快照", "云端快照正文"); err != nil {
		t.Fatal(err)
	}

	// Open the rule form and simulate active editing; external reload must not clobber RuleFormTitle.
	app.RuleEditing.Set(true)
	app.RuleFormTitle.Set("正在编辑中的本地规则")

	app.applyExternalChange(dir)

	if app.CurrentBookName.Peek() != "《天道破晓·云端版》" {
		t.Fatalf("expected updated book title, got %q", app.CurrentBookName.Peek())
	}
	if got := app.Rules.Peek(); len(got) != 1 || got[0].ID != "r_sync" {
		t.Fatalf("expected reloaded rules, got %+v", got)
	}
	if app.RuleFormTitle.Peek() != "正在编辑中的本地规则" {
		t.Fatalf("open rule editing form must not be clobbered, got %q", app.RuleFormTitle.Peek())
	}
	if got := app.Foreshadows.Peek(); len(got) != 1 || got[0].ID != "fs_sync" {
		t.Fatalf("expected reloaded foreshadows, got %+v", got)
	}
	if app.FSFormTitle.Peek() != "远端同步伏笔" {
		t.Fatalf("expected foreshadow detail selection refreshed, got %q", app.FSFormTitle.Peek())
	}
	if !containsCharID(app.Characters.Peek(), "char_sync") {
		t.Fatalf("expected reloaded character char_sync, got %+v", app.Characters.Peek())
	}
	if !containsWorldID(app.WorldEntries.Peek(), "world_sync") {
		t.Fatalf("expected reloaded world entry world_sync, got %+v", app.WorldEntries.Peek())
	}
	if got := app.Timeline.Peek(); len(got) != 1 || got[0].ID != "tl_sync" {
		t.Fatalf("expected reloaded timeline, got %+v", got)
	}
	label := app.chapterSelectLabelByID(newChapter.ID)
	if label == "" || app.FSFormPlantedChapter.Peek() != label || app.TLFormChapter.Peek() != label {
		t.Fatalf("new chapter link %q missing: foreshadowing=%q timeline=%q", label, app.FSFormPlantedChapter.Peek(), app.TLFormChapter.Peek())
	}
	if app.SnapshotCount.Peek() != 1 || len(app.HistoryList.Peek()) != 1 || app.HistoryList.Peek()[0].Content != "云端快照正文" {
		t.Fatalf("expected chapter history refreshed even when chapter body is unchanged, count=%d list=%+v", app.SnapshotCount.Peek(), app.HistoryList.Peek())
	}
}

func TestSaveRuleMergesIndependentChangesAndKeepsConflictingDraft(t *testing.T) {
	app, _ := newHeadlessApp(t)
	dir := app.currentBook().DirName
	base := model.Rule{ID: "rule_sync", Title: "初稿标题", Description: "初稿细则", Scope: model.RuleScopeChapter, Severity: "warn", Enabled: true}
	if err := app.Repo.SaveRules(dir, []model.Rule{base}); err != nil {
		t.Fatal(err)
	}
	app.applyExternalChange(dir)
	app.selectRuleByID(base.ID)
	app.RuleEditing.Set(true)
	app.RuleFormTitle.Set("本地标题")

	remote := base
	remote.Description = "云端细则"
	if err := app.Repo.SaveRules(dir, []model.Rule{remote}); err != nil {
		t.Fatal(err)
	}
	app.applyExternalChange(dir)
	app.SaveSelectedRule()
	list, err := app.Repo.LoadRules(dir)
	if err != nil || len(list) != 1 || list[0].Title != "本地标题" || list[0].Description != remote.Description {
		t.Fatalf("independent changes were not merged: %+v, %v", list, err)
	}

	app.RuleEditing.Set(true)
	app.RuleFormTitle.Set("第二次本地修改")
	remote.Title = "同字段的云端修改"
	if err := app.Repo.SaveRules(dir, []model.Rule{remote}); err != nil {
		t.Fatal(err)
	}
	// Save can run before the sync completion notification reaches the UI.
	app.SaveSelectedRule()
	list, err = app.Repo.LoadRules(dir)
	if err != nil || len(list) != 1 || list[0].Title != remote.Title || !app.RuleEditing.Peek() || app.RuleFormTitle.Peek() != "第二次本地修改" {
		t.Fatalf("conflict lost an edit: disk=%+v err=%v draft=%q", list, err, app.RuleFormTitle.Peek())
	}
}

func TestPreSyncMigrationIncludesUnopenedChapterAndDoesNotResurrectHistory(t *testing.T) {
	app, _ := newHeadlessApp(t)
	book := app.currentBook()
	chapter, err := app.Repo.CreateChapter(book, book.Volumes[0].ID, "未打开的章节")
	if err != nil {
		t.Fatal(err)
	}
	legacy := store.NewSnapshotStore(app.Repo.WorkspaceDir, 10)
	if _, _, err := legacy.CreateIfChanged(book.ID, chapter.ID, "legacy", "旧版历史正文"); err != nil {
		t.Fatal(err)
	}
	if err := app.migrateLegacyBookHistories(); err != nil {
		t.Fatal(err)
	}
	list, err := app.Snaps.List(book.DirName, chapter.FileName)
	if err != nil || len(list) != 1 || list[0].Content != "旧版历史正文" {
		t.Fatalf("unopened chapter history was not migrated: %+v, %v", list, err)
	}
	archive := filepath.Join(app.Repo.BookDir(book.DirName), "history", chapter.FileName+".json.gz")
	if err := os.Remove(archive); err != nil {
		t.Fatal(err)
	}
	if err := app.migrateLegacyBookHistories(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(archive); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted archive reappeared after migration: %v", err)
	}
}

func containsCharID(list []*model.Character, id string) bool {
	for _, c := range list {
		if c.ID == id {
			return true
		}
	}
	return false
}

func containsWorldID(list []*model.WorldEntry, id string) bool {
	for _, w := range list {
		if w.ID == id {
			return true
		}
	}
	return false
}

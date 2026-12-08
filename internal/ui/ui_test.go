package ui

import (
	"bytes"
	"log"
	"path/filepath"
	"strings"
	"testing"

	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/config"
	"github.com/gzp233/goWrite/internal/store"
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

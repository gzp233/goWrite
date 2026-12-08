package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/ai"
	"github.com/gzp233/goWrite/internal/assets"
	"github.com/gzp233/goWrite/internal/config"
	"github.com/gzp233/goWrite/internal/editor"
	"github.com/gzp233/goWrite/internal/model"
	"github.com/gzp233/goWrite/internal/store"
	syncpkg "github.com/gzp233/goWrite/internal/sync"
	"github.com/gzp233/goWrite/internal/theme"
	"github.com/gzp233/goWrite/internal/updater"
)

type ViewKind string

const (
	ViewEditor        ViewKind = "editor"
	ViewBooks         ViewKind = "books"
	ViewCharacters    ViewKind = "characters"
	ViewWorld         ViewKind = "world"
	ViewForeshadowing ViewKind = "foreshadowing"
	ViewTimeline      ViewKind = "timeline"
	ViewOutline       ViewKind = "outline"
	ViewSettings      ViewKind = "settings"
)

// App holds reactive state and services for the GoWrite native UI window.
type App struct {
	Cfg        *config.Config
	CfgPath    string
	Repo       *store.FSRepo
	Snaps      *store.SnapshotStore
	Index      *store.SQLiteIndex
	Watcher    *store.Watcher
	Win        *mygo.Window
	UICtx      *m.Context
	IconBitmap *m.Bitmap

	// Core reactive state
	Books           *m.Signal[[]*model.Book]
	CurrentBookDir  *m.Signal[string]
	CurrentBookName *m.Signal[string]
	Chapters        *m.Signal[[]*model.Chapter]
	ActiveChapterID *m.Signal[string]
	Characters      *m.Signal[[]*model.Character]
	WorldEntries    *m.Signal[[]*model.WorldEntry]
	Foreshadows     *m.Signal[[]model.Foreshadowing]
	Timeline        *m.Signal[[]model.TimelineEvent]
	ActiveView      *m.Signal[ViewKind]

	// Editor & Toolbar signals
	ChapterTitle   *m.Signal[string]
	ChapterSummary *m.Signal[string]
	ChapterStatus  *m.Signal[string]
	CNIndent       *m.Signal[bool]
	HanOnlyCount   *m.Signal[bool]
	WordCount      *m.Signal[int]
	Dirty               *m.Signal[bool]
	SnapshotCount       *m.Signal[int]
	FontSize            *m.Signal[float32]
	EditorFontLabel     *m.Signal[string]
	EditorFontSizeLabel *m.Signal[string]
	UIFontFamily        *m.Signal[string]
	UIFontSize          *m.Signal[float32]
	ZenMode             *m.Signal[bool]
	SidebarOpen    *m.Signal[bool]
	IsDark         *m.Signal[bool]
	SyncStatus     *m.Signal[string]
	Conflicts      *m.Signal[[]syncpkg.ConflictCopy]

	// AI Review & Assistant signals
	AIProviderChoice *m.Signal[string] // DeepSeek | Agy CLI
	AIQuickPrompt    *m.Signal[string]
	AIQuickOutput    *m.Signal[string]
	AIQuickBusy      *m.Signal[bool]
	ReviewOpen       *m.Signal[bool]
	ReviewTitle      *m.Signal[string]
	ReviewProvider   *m.Signal[string]
	ReviewPills      *m.Signal[[]string]
	ReviewConflicts  *m.Signal[[]editor.ConflictItem]
	ReviewSegments   *m.Signal[[]editor.DiffSegment]
	ReviewProposed   *m.Signal[string]
	ReviewBusy       *m.Signal[bool]

	// Dialogs, Filters & Chapter Move
	SearchOpen     *m.Signal[bool]
	SearchQuery    *m.Signal[string]
	SearchResults  *m.Signal[[]store.SearchResult]
	HistoryOpen    *m.Signal[bool]
	HistoryList    *m.Signal[[]model.Snapshot]
	SelectedSnapID *m.Signal[string]
	ConflictOpen   *m.Signal[bool]
	ExportOpen     *m.Signal[bool]
	ExportPreview  *m.Signal[string]
	FSFilter       *m.Signal[string]

	MoveDialogOpen  *m.Signal[bool]
	MoveChapterID   *m.Signal[string]
	MoveChapterName *m.Signal[string]
	MoveAfter       *m.Signal[bool]
	MoveTargetPos   *m.Signal[string]

	// Novel Management signals
	NewBookOpen    *m.Signal[bool]
	NewBookTitle   *m.Signal[string]
	NewBookDesc    *m.Signal[string]
	NewBookGoal    *m.Signal[string]
	EditBookOpen   *m.Signal[bool]
	EditBookDir    *m.Signal[string]
	EditBookTitle  *m.Signal[string]
	EditBookDesc   *m.Signal[string]
	EditBookGoal   *m.Signal[string]
	NewVolumeInput *m.Signal[string]

	// In-App Settings signals (persisted to OS user config dir)
	SettingWorkspace    *m.Signal[string]
	SettingSaveMode     *m.Signal[string]
	SettingIntervalSec  *m.Signal[string]
	SettingMaxSnaps     *m.Signal[string]
	SettingThemeMode    *m.Signal[string]
	SettingUIFont       *m.Signal[string]
	SettingUIFontSize   *m.Signal[string]
	SettingAIProvider   *m.Signal[string]
	SettingDSBaseURL    *m.Signal[string]
	SettingDSAPIKey     *m.Signal[string]
	SettingDSModel      *m.Signal[string]
	SettingAgyBinary    *m.Signal[string]
	SettingAgyExtraArgs *m.Signal[string]
	SettingOSSEndpoint  *m.Signal[string]
	SettingOSSBucket    *m.Signal[string]
	SettingOSSRegion    *m.Signal[string]
	SettingOSSAK        *m.Signal[string]
	SettingOSSSK        *m.Signal[string]
	SettingUpdateRepo   *m.Signal[string]
	SettingAutoUpdate   *m.Signal[bool]
	UpdateStatus        *m.Signal[string]
	LatestRelease       *m.Signal[*updater.ReleaseInfo]

	// Non-signal state guarded by main thread / mutex
	Bridge        *editor.Bridge
	ReviewSession *editor.ReviewSession
	colors        theme.ColorSet
	startupOnce   sync.Once
	tickerMu      sync.Mutex
	autoTicker    *time.Ticker
	stopTicker    chan struct{}
}

func NewApp(cfg *config.Config, cfgPath string, repo *store.FSRepo, idx *store.SQLiteIndex, watcher *store.Watcher) (*App, error) {
	books, err := repo.ListBooks()
	if err != nil {
		return nil, err
	}
	if len(books) == 0 {
		if err := repo.EnsureBootstrap(); err != nil {
			return nil, err
		}
		books, err = repo.ListBooks()
		if err != nil {
			return nil, err
		}
	}

	var iconBmp *m.Bitmap
	if len(assets.AppIconPNG) > 0 {
		iconBmp, _ = m.DecodeBitmapScaled(assets.AppIconPNG, 64)
	}

	a := &App{
		Cfg:                cfg,
		CfgPath:            cfgPath,
		Repo:               repo,
		Snaps:              store.NewSnapshotStore(cfg.WorkspaceDir, cfg.MaxSnapshots),
		Index:              idx,
		Watcher:            watcher,
		IconBitmap:         iconBmp,
		colors:             theme.Colors(),
		Books:              m.NewSignalFunc(books, func(x, y []*model.Book) bool { return false }),
		CurrentBookDir:     m.NewSignal(books[0].DirName),
		CurrentBookName:    m.NewSignal(books[0].Title),
		Chapters:           m.NewSignalFunc([]*model.Chapter(nil), func(x, y []*model.Chapter) bool { return false }),
		ActiveChapterID:    m.NewSignal(""),
		Characters:         m.NewSignalFunc([]*model.Character(nil), func(x, y []*model.Character) bool { return false }),
		WorldEntries:       m.NewSignalFunc([]*model.WorldEntry(nil), func(x, y []*model.WorldEntry) bool { return false }),
		Foreshadows:        m.NewSignalFunc([]model.Foreshadowing(nil), func(x, y []model.Foreshadowing) bool { return false }),
		Timeline:           m.NewSignalFunc([]model.TimelineEvent(nil), func(x, y []model.TimelineEvent) bool { return false }),
		ActiveView:         m.NewSignal(ViewEditor),
		ChapterTitle:       m.NewSignal(""),
		ChapterSummary:     m.NewSignal(""),
		ChapterStatus:      m.NewSignal(string(model.ChapterDrafting)),
		CNIndent:           m.NewSignal(true),
		HanOnlyCount:       m.NewSignal(false),
		WordCount:          m.NewSignal(0),
		Dirty:               m.NewSignal(false),
		SnapshotCount:       m.NewSignal(0),
		FontSize:            m.NewSignal(float32(cfg.EditorFontSize)),
		EditorFontLabel:     m.NewSignal(fontFamilyToLabel(cfg.EditorFont)),
		EditorFontSizeLabel: m.NewSignal(fontSizeToLabel(cfg.EditorFontSize)),
		UIFontFamily:        m.NewSignal(cfg.UIFont),
		UIFontSize:          m.NewSignal(float32(cfg.UIFontSize)),
		ZenMode:             m.NewSignal(false),
		SidebarOpen:        m.NewSignal(true),
		IsDark:             m.NewSignal(cfg.ThemeMode == "dark"),
		SyncStatus:         m.NewSignal("云同步就绪"),
		Conflicts:          m.NewSignalFunc([]syncpkg.ConflictCopy(nil), func(x, y []syncpkg.ConflictCopy) bool { return false }),
		AIProviderChoice:   m.NewSignal(providerToLabel(cfg.AI.DefaultProvider)),
		AIQuickPrompt:      m.NewSignal("结合 @林渊 当前状态与 @fs_001 规则，检查本章描写是否有矛盾？"),
		AIQuickOutput:      m.NewSignal(""),
		AIQuickBusy:        m.NewSignal(false),
		ReviewOpen:         m.NewSignal(false),
		ReviewTitle:        m.NewSignal(""),
		ReviewProvider:     m.NewSignal(""),
		ReviewPills:        m.NewSignalFunc([]string(nil), func(x, y []string) bool { return false }),
		ReviewConflicts:    m.NewSignalFunc([]editor.ConflictItem(nil), func(x, y []editor.ConflictItem) bool { return false }),
		ReviewSegments:     m.NewSignalFunc([]editor.DiffSegment(nil), func(x, y []editor.DiffSegment) bool { return false }),
		ReviewProposed:     m.NewSignal(""),
		ReviewBusy:         m.NewSignal(false),
		SearchOpen:         m.NewSignal(false),
		SearchQuery:        m.NewSignal(""),
		SearchResults:      m.NewSignalFunc([]store.SearchResult(nil), func(x, y []store.SearchResult) bool { return false }),
		HistoryOpen:        m.NewSignal(false),
		HistoryList:        m.NewSignalFunc([]model.Snapshot(nil), func(x, y []model.Snapshot) bool { return false }),
		SelectedSnapID:     m.NewSignal(""),
		ConflictOpen:       m.NewSignal(false),
		ExportOpen:         m.NewSignal(false),
		ExportPreview:      m.NewSignal(""),
		FSFilter:           m.NewSignal(FSFilterAll),
		MoveDialogOpen:     m.NewSignal(false),
		MoveChapterID:      m.NewSignal(""),
		MoveChapterName:    m.NewSignal(""),
		MoveAfter:          m.NewSignal(true),
		MoveTargetPos:      m.NewSignal("1"),
		NewBookOpen:        m.NewSignal(false),
		NewBookTitle:       m.NewSignal(""),
		NewBookDesc:        m.NewSignal(""),
		NewBookGoal:        m.NewSignal("4000"),
		EditBookOpen:       m.NewSignal(false),
		EditBookDir:        m.NewSignal(""),
		EditBookTitle:      m.NewSignal(""),
		EditBookDesc:       m.NewSignal(""),
		EditBookGoal:       m.NewSignal("4000"),
		NewVolumeInput:     m.NewSignal(""),
		SettingWorkspace:   m.NewSignal(cfg.WorkspaceDir),
		SettingSaveMode:    m.NewSignal(saveModeToLabel(cfg.SaveMode)),
		SettingIntervalSec: m.NewSignal(strconv.Itoa(cfg.AutoSaveIntervalSec)),
		SettingMaxSnaps:    m.NewSignal(strconv.Itoa(cfg.MaxSnapshots)),
		SettingThemeMode:   m.NewSignal(themeModeToLabel(cfg.ThemeMode)),
		SettingUIFont:      m.NewSignal(fontFamilyToLabel(cfg.UIFont)),
		SettingUIFontSize:  m.NewSignal(uiFontSizeToLabel(cfg.UIFontSize)),
		SettingAIProvider:  m.NewSignal(providerToLabel(cfg.AI.DefaultProvider)),
		SettingDSBaseURL:   m.NewSignal(cfg.AI.DeepSeek.BaseURL),
		SettingDSAPIKey:    m.NewSignal(cfg.AI.DeepSeek.APIKey),
		SettingDSModel:     m.NewSignal(cfg.AI.DeepSeek.Model),
		SettingAgyBinary:   m.NewSignal(cfg.AI.AgyCLI.BinaryPath),
		SettingAgyExtraArgs: m.NewSignal(strings.Join(cfg.AI.AgyCLI.ExtraArgs, " ")),
		SettingOSSEndpoint: m.NewSignal(cfg.Sync.OSS.Endpoint),
		SettingOSSBucket:   m.NewSignal(cfg.Sync.OSS.Bucket),
		SettingOSSRegion:   m.NewSignal(cfg.Sync.OSS.Region),
		SettingOSSAK:       m.NewSignal(cfg.Sync.OSS.AccessKeyID),
		SettingOSSSK:       m.NewSignal(cfg.Sync.OSS.AccessKeySecret),
		SettingUpdateRepo:  m.NewSignal(cfg.Updater.GitHubRepo),
		SettingAutoUpdate:  m.NewSignal(cfg.Updater.AutoCheckOnStartup),
		UpdateStatus:       m.NewSignal(fmt.Sprintf("当前版本 %s（仓库 %s）", updater.CurrentVersion, cfg.Updater.GitHubRepo)),
		LatestRelease:      m.NewSignal[*updater.ReleaseInfo](nil),
	}

	a.Bridge = editor.NewBridge("", true, float32(cfg.EditorFontSize))
	if err := a.loadBook(books[0].DirName); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *App) currentBook() *model.Book {
	dir := a.CurrentBookDir.Peek()
	for _, b := range a.Books.Peek() {
		if b.DirName == dir {
			return b
		}
	}
	books := a.Books.Peek()
	if len(books) > 0 {
		return books[0]
	}
	return nil
}

func (a *App) currentChapter() *model.Chapter {
	id := a.ActiveChapterID.Peek()
	for _, ch := range a.Chapters.Peek() {
		if ch.ID == id {
			return ch
		}
	}
	chs := a.Chapters.Peek()
	if len(chs) > 0 {
		return chs[0]
	}
	return nil
}

func (a *App) refreshBooks() error {
	books, err := a.Repo.ListBooks()
	if err != nil {
		return err
	}
	a.Books.Set(books)
	return nil
}

func (a *App) loadBook(dirName string) error {
	book, err := a.Repo.LoadBook(dirName)
	if err != nil {
		return err
	}
	chapters, err := a.Repo.LoadChapters(book)
	if err != nil {
		return err
	}
	chars, err := a.Repo.LoadCharacters(dirName)
	if err != nil {
		return err
	}
	worlds, err := a.Repo.LoadWorldEntries(dirName)
	if err != nil {
		return err
	}
	fss, err := a.Repo.LoadForeshadowing(dirName)
	if err != nil {
		return err
	}
	tl, err := a.Repo.LoadTimeline(dirName)
	if err != nil {
		return err
	}

	a.CurrentBookDir.Set(dirName)
	a.CurrentBookName.Set(book.Title)
	a.Chapters.Set(chapters)
	a.Characters.Set(chars)
	a.WorldEntries.Set(worlds)
	a.Foreshadows.Set(fss)
	a.Timeline.Set(tl)

	if a.Index != nil {
		_ = a.Index.Rebuild(a.Repo, dirName)
	}
	if len(chapters) > 0 {
		a.selectChapter(chapters[len(chapters)-1].ID, false)
	} else {
		a.ActiveChapterID.Set("")
		a.ChapterTitle.Set("")
		a.ChapterSummary.Set("")
		a.Bridge.LoadMarkdown("")
		a.Dirty.Set(false)
		a.recomputeWordCount()
	}
	return nil
}

func (a *App) selectBookByTitle(title string) {
	for _, b := range a.Books.Peek() {
		if b.Title == title {
			if a.Dirty.Peek() && a.Cfg.SaveMode != config.SaveModeManualOnly {
				a.SaveCurrentChapter("切换书籍自动保存")
			}
			_ = a.loadBook(b.DirName)
			return
		}
	}
}

func (a *App) selectChapter(chapterID string, savePrevious bool) {
	if savePrevious && a.Dirty.Peek() && a.Cfg.SaveMode != config.SaveModeManualOnly {
		a.SaveCurrentChapter("关闭章节页自动保存")
	}
	var target *model.Chapter
	for _, ch := range a.Chapters.Peek() {
		if ch.ID == chapterID {
			target = ch
			break
		}
	}
	if target == nil {
		return
	}
	a.ActiveChapterID.Set(target.ID)
	a.ChapterTitle.Set(target.Title)
	a.ChapterSummary.Set(target.Summary)
	a.ChapterStatus.Set(string(target.Status))
	a.Bridge.LoadMarkdown(target.Body)
	a.Dirty.Set(false)
	a.ReviewOpen.Set(false)
	a.recomputeWordCount()
	a.refreshSnapshotCount()
}

func (a *App) recomputeWordCount() {
	plain := a.Bridge.PlainText()
	a.WordCount.Set(model.CountWords(plain, a.HanOnlyCount.Peek()))
}

func (a *App) refreshSnapshotCount() {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil {
		a.SnapshotCount.Set(0)
		a.HistoryList.Set(nil)
		return
	}
	list, err := a.Snaps.List(book.ID, ch.ID)
	if err == nil {
		a.SnapshotCount.Set(len(list))
		a.HistoryList.Set(list)
	}
}

// SaveCurrentChapter writes the active chapter Markdown atomically and creates
// a diff-only history snapshot if content changed.
func (a *App) SaveCurrentChapter(reason string) {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil {
		return
	}
	ch.Title = strings.TrimSpace(a.ChapterTitle.Peek())
	if ch.Title == "" {
		ch.Title = ch.ID
	}
	ch.Summary = strings.TrimSpace(a.ChapterSummary.Peek())
	ch.Status = model.ChapterStatus(a.ChapterStatus.Peek())
	ch.Body = a.Bridge.Markdown()

	if err := a.Repo.SaveChapter(book.DirName, ch); err != nil {
		a.toast("保存失败: " + err.Error())
		return
	}
	_, created, err := a.Snaps.CreateIfChanged(book.ID, ch.ID, reason, ch.Body)
	if err == nil && created {
		a.refreshSnapshotCount()
	}
	a.Bridge.MarkSaved()
	a.Dirty.Set(false)
	a.Chapters.Set(slices.Clone(a.Chapters.Peek()))
	if a.Index != nil {
		_ = a.Index.UpsertDoc(book.DirName+":"+ch.ID, book.DirName, store.KindChapter, ch.Title, ch.Summary+"\n"+ch.Body)
	}
	a.toast(fmt.Sprintf("已保存《%s》（%s）", ch.Title, reason))
}

func (a *App) StartAutoSaveTimer() {
	a.tickerMu.Lock()
	defer a.tickerMu.Unlock()
	if a.stopTicker != nil {
		close(a.stopTicker)
		a.stopTicker = nil
	}
	if a.autoTicker != nil {
		a.autoTicker.Stop()
		a.autoTicker = nil
	}
	if a.Cfg.SaveMode != config.SaveModeIntervalAndClose {
		return
	}
	interval := time.Duration(max(5, a.Cfg.AutoSaveIntervalSec)) * time.Second
	ticker := time.NewTicker(interval)
	stop := make(chan struct{})
	a.autoTicker = ticker
	a.stopTicker = stop

	go func() {
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if a.UICtx != nil && a.Dirty.Peek() {
					a.UICtx.Post(func() {
						if a.Dirty.Peek() {
							a.SaveCurrentChapter(fmt.Sprintf("定时自动保存（每 %d 秒）", a.Cfg.AutoSaveIntervalSec))
						}
					})
				}
			}
		}
	}()
}

func (a *App) StopBackground() {
	a.tickerMu.Lock()
	if a.stopTicker != nil {
		close(a.stopTicker)
		a.stopTicker = nil
	}
	if a.autoTicker != nil {
		a.autoTicker.Stop()
		a.autoTicker = nil
	}
	a.tickerMu.Unlock()
	if a.Watcher != nil {
		_ = a.Watcher.Close()
	}
	if a.Index != nil {
		_ = a.Index.Close()
	}
}

func (a *App) toast(msg string) {
	if a.UICtx != nil {
		a.UICtx.Toast(msg)
	}
}

// syncWindowThemeAndSource applies window themes and OS theme source without writing any UI signals,
// so it is safe to invoke inside View().
func (a *App) syncWindowThemeAndSource() {
	if a.UICtx != nil {
		a.UICtx.SetThemes(
			theme.ToUIThemeWithTypography(theme.WarmStone, a.Cfg.UIFont, float32(a.Cfg.UIFontSize)),
			theme.ToUIThemeWithTypography(theme.DarkLayered, a.Cfg.UIFont, float32(a.Cfg.UIFontSize)),
		)
	}
	if a.Win != nil {
		switch a.Cfg.ThemeMode {
		case "dark":
			mygo.Theme.SetSource(mygo.ThemeDark)
		case "light":
			mygo.Theme.SetSource(mygo.ThemeLight)
		default:
			mygo.Theme.SetSource(mygo.ThemeSystem)
		}
	}
}

func (a *App) applyUITypography() {
	a.UIFontFamily.Set(a.Cfg.UIFont)
	a.UIFontSize.Set(float32(a.Cfg.UIFontSize))
	a.syncWindowThemeAndSource()
}

func (a *App) applyEditorTypographyFromToolbar() {
	a.Cfg.EditorFont = labelToFontFamily(a.EditorFontLabel.Peek())
	sz := labelToFontSize(a.EditorFontSizeLabel.Peek())
	a.Cfg.EditorFontSize = sz
	a.FontSize.Set(float32(sz))
	if a.CfgPath != "" {
		_ = a.Cfg.Save(a.CfgPath)
	}
}

// chapterDisplayNum formats a chapter ID as "第X章" using book.yaml order,
// falling back to trailing digits in chapterID (e.g. ch_092 -> 第92章).
func (a *App) chapterDisplayNum(chapterID string) string {
	if chapterID == "" {
		return "未知章节"
	}
	if b := a.currentBook(); b != nil {
		if seq, ok := b.ChapterOrderMap()[chapterID]; ok && seq > 0 {
			return fmt.Sprintf("第%d章", seq)
		}
	}
	digits := strings.TrimLeft(strings.TrimPrefix(chapterID, "ch_"), "0")
	if digits == "" {
		if strings.Contains(chapterID, "0") {
			return "第1章"
		}
		return chapterID
	}
	if n, err := strconv.Atoi(digits); err == nil && n > 0 {
		return fmt.Sprintf("第%d章", n)
	}
	return chapterID
}

func (a *App) applyThemeMode(dark bool) {
	a.IsDark.Set(dark)
	if a.Win != nil {
		if dark {
			mygo.Theme.SetSource(mygo.ThemeDark)
		} else {
			mygo.Theme.SetSource(mygo.ThemeLight)
		}
	}
	if dark {
		a.Cfg.ThemeMode = "dark"
	} else {
		a.Cfg.ThemeMode = "light"
	}
	a.SettingThemeMode.Set(themeModeToLabel(a.Cfg.ThemeMode))
}

func (a *App) applyThemePreference(mode string) {
	a.Cfg.ThemeMode = mode
	switch mode {
	case "dark":
		a.IsDark.Set(true)
		if a.Win != nil {
			mygo.Theme.SetSource(mygo.ThemeDark)
		}
	case "light":
		a.IsDark.Set(false)
		if a.Win != nil {
			mygo.Theme.SetSource(mygo.ThemeLight)
		}
	default:
		if a.Win != nil {
			mygo.Theme.SetSource(mygo.ThemeSystem)
			a.IsDark.Set(mygo.Theme.IsDark())
		}
	}
}

func (a *App) activeProvider() ai.Provider {
	choice := labelToProvider(a.AIProviderChoice.Peek())
	if choice == "agy" {
		return ai.NewAgyCLIProvider(a.Cfg.AI.AgyCLI.BinaryPath, a.Cfg.AI.AgyCLI.ExtraArgs)
	}
	return ai.NewDeepSeekProvider(a.Cfg.AI.DeepSeek.BaseURL, a.Cfg.AI.DeepSeek.APIKey, a.Cfg.AI.DeepSeek.Model)
}

func (a *App) RunConflictCheck(selection string) {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil {
		return
	}
	ch.Body = a.Bridge.Markdown()
	target := selection
	start, end := 0, 0
	if sel, st, en := a.Bridge.SelectedText(); sel != "" && target == "" {
		target = sel
		start, end = st, en
	}
	if strings.TrimSpace(target) == "" {
		target = ch.Body
	}
	bundle := ai.AssembleContext(book, a.Chapters.Peek(), ch, a.Characters.Peek(), a.WorldEntries.Peek(), a.Foreshadows.Peek(), target)
	prov := a.activeProvider()

	sess := editor.NewReviewSession("逻辑冲突检查", prov.Name(), bundle.Pills, start, end, target)
	a.ReviewSession = sess
	a.ReviewTitle.Set(sess.Title)
	a.ReviewProvider.Set(prov.Name())
	a.ReviewPills.Set(bundle.Pills)
	a.ReviewConflicts.Set(nil)
	a.ReviewSegments.Set(nil)
	a.ReviewProposed.Set("")
	a.ReviewBusy.Set(true)
	a.ReviewOpen.Set(true)

	req := ai.BuildConflictCheckPrompt(bundle, ch, target)
	go func() {
		var buf strings.Builder
		err := prov.StreamChat(context.Background(), req, func(tok string) {
			buf.WriteString(tok)
		})
		a.postUI(func() {
			a.ReviewBusy.Set(false)
			if err != nil {
				conflicts := a.localRuleHints(book, ch, target)
				proposed := target
				if len(conflicts) > 0 {
					proposed = strings.ReplaceAll(target, "双手十指完整地扣住剑柄，左手食指轻轻敲击着剑鞘", "垂下微残的左手，仅用尚存的四指稳稳压住鞘口")
				}
				sess.SetProposal(conflicts, proposed)
				a.ReviewConflicts.Set(append(conflicts, editor.ConflictItem{
					Evidence: "提示",
					Message:  "远端服务未就绪（" + err.Error() + "），已展示本地状态日志校验结果",
				}))
				a.ReviewSegments.Set(sess.Segments)
				a.ReviewProposed.Set(sess.ProposedText)
				return
			}
			proposed := strings.TrimSpace(buf.String())
			sess.SetProposal(a.localRuleHints(book, ch, target), proposed)
			a.ReviewConflicts.Set(sess.Conflicts)
			a.ReviewSegments.Set(sess.Segments)
			a.ReviewProposed.Set(sess.ProposedText)
		})
	}()
}

func (a *App) localRuleHints(book *model.Book, ch *model.Chapter, target string) []editor.ConflictItem {
	order := book.ChapterOrderMap()
	var items []editor.ConflictItem
	for _, char := range a.Characters.Peek() {
		for _, st := range char.StatesUpTo(order, ch.ID) {
			if strings.Contains(st.Label, "缺食指") && strings.Contains(target, "食指") {
				items = append(items, editor.ConflictItem{
					Evidence: fmt.Sprintf("%s 状态日志（%s）", char.Name, a.chapterDisplayNum(st.ChapterID)),
					Message:  fmt.Sprintf("%s 在%s已记录「%s」，正文出现「食指」描写疑似冲突。", char.Name, a.chapterDisplayNum(st.ChapterID), st.Label),
				})
			}
		}
	}
	return items
}

func (a *App) AcceptReviewProposal() {
	if a.ReviewSession == nil {
		return
	}
	ch := a.currentChapter()
	if ch == nil {
		return
	}
	current := a.Bridge.Markdown()
	updated, ok := a.ReviewSession.Accept(current)
	if !ok {
		return
	}
	book := a.currentBook()
	if book != nil {
		_, _, _ = a.Snaps.CreateIfChanged(book.ID, ch.ID, "智能润色采纳前备份", current)
	}
	a.Bridge.LoadMarkdown(updated)
	a.Dirty.Set(true)
	a.recomputeWordCount()
	a.refreshSnapshotCount()
	a.ReviewOpen.Set(false)
	a.toast("已采纳优化，采纳前版本已存入历史副本")
}

func (a *App) RunQuickAI() {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil {
		return
	}
	prompt := strings.TrimSpace(a.AIQuickPrompt.Peek())
	if prompt == "" {
		return
	}
	ch.Body = a.Bridge.Markdown()
	bundle := ai.AssembleContext(book, a.Chapters.Peek(), ch, a.Characters.Peek(), a.WorldEntries.Peek(), a.Foreshadows.Peek(), prompt)
	prov := a.activeProvider()

	a.AIQuickBusy.Set(true)
	a.AIQuickOutput.Set("")
	req := ai.ChatRequest{
		SystemPrompt: "你是长篇小说创作助手，仅依据拼装的设定与状态日志回答。",
		Messages:     []ai.ChatMessage{{Role: "user", Content: bundle.PromptText + "\n## 用户指令\n" + prompt}},
		Temperature:  0.4,
	}
	go func() {
		err := prov.StreamChat(context.Background(), req, func(tok string) {
			a.postUI(func() {
				a.AIQuickOutput.Update(func(v string) string { return v + tok })
			})
		})
		a.postUI(func() {
			a.AIQuickBusy.Set(false)
			if err != nil {
				a.AIQuickOutput.Set("已拼装上下文：\n" + strings.Join(bundle.Pills, " · ") + "\n\n调用未完成：" + err.Error())
			}
		})
	}()
}

func (a *App) GenerateChapterSummary() {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil {
		return
	}
	ch.Body = a.Bridge.Markdown()
	bundle := ai.AssembleContext(book, a.Chapters.Peek(), ch, a.Characters.Peek(), a.WorldEntries.Peek(), a.Foreshadows.Peek(), "")
	prov := a.activeProvider()
	req := ai.BuildChapterSummaryPrompt(bundle, ch)

	a.toast("正在生成本章摘要...")
	go func() {
		var sb strings.Builder
		err := prov.StreamChat(context.Background(), req, func(tok string) { sb.WriteString(tok) })
		a.postUI(func() {
			if err != nil || strings.TrimSpace(sb.String()) == "" {
				runes := []rune(strings.Join(strings.Fields(a.Bridge.PlainText()), ""))
				if len(runes) > 48 {
					ch.Summary = string(runes[:48]) + "……"
				} else {
					ch.Summary = string(runes)
				}
			} else {
				ch.Summary = strings.TrimSpace(sb.String())
			}
			a.ChapterSummary.Set(ch.Summary)
			a.Dirty.Set(true)
			a.toast("已更新本章摘要（保存后将写入章节元数据）")
		})
	}()
}

func (a *App) RunSearch(query string) {
	a.SearchQuery.Set(query)
	if a.Index == nil || strings.TrimSpace(query) == "" {
		a.SearchResults.Set(nil)
		return
	}
	res, err := a.Index.Search(query, 20)
	if err != nil {
		a.SearchResults.Set(nil)
		return
	}
	a.SearchResults.Set(res)
}

func (a *App) TriggerOSSSync() {
	oss := a.Cfg.Sync.OSS
	if oss.Endpoint == "" || oss.Bucket == "" || oss.AccessKeyID == "" || oss.AccessKeySecret == "" {
		a.SyncStatus.Set("云同步未配置（前往系统配置）")
		a.toast("请先在「系统配置」页面填写 OSS 参数并保存")
		return
	}
	client := syncpkg.NewS3Client(oss.Endpoint, oss.Bucket, oss.Region, oss.AccessKeyID, oss.AccessKeySecret)
	eng := syncpkg.NewEngine(a.Cfg.WorkspaceDir, client)
	if a.Watcher != nil {
		eng.OnWrite = a.Watcher.MarkSelfWrite
	}
	a.SyncStatus.Set("同步中...")
	go func() {
		rep, err := eng.Sync(context.Background())
		a.postUI(func() {
			if err != nil {
				a.SyncStatus.Set("同步失败")
				a.toast("云同步出错: " + err.Error())
				return
			}
			a.Conflicts.Set(rep.Conflicts)
			if len(rep.Conflicts) > 0 {
				a.SyncStatus.Set(fmt.Sprintf("⚠ %d 个冲突副本", len(rep.Conflicts)))
				a.ConflictOpen.Set(true)
			} else {
				a.SyncStatus.Set(fmt.Sprintf("● 云端已同步 (↑%d ↓%d)", len(rep.Uploaded), len(rep.Downloaded)))
			}
		})
	}()
}

func (a *App) CheckForUpdates(autoDownload bool) {
	up := updater.New(a.Cfg.Updater.GitHubRepo)
	a.UpdateStatus.Set("正在检查 GitHub Releases...")
	go func() {
		info, hasNew, err := up.Check(context.Background(), updater.CurrentVersion)
		a.postUI(func() {
			if err != nil {
				a.UpdateStatus.Set("检查更新失败: " + err.Error())
				return
			}
			if !hasNew {
				a.UpdateStatus.Set("已是最新版本 (" + updater.CurrentVersion + ")")
				return
			}
			a.LatestRelease.Set(info)
			a.UpdateStatus.Set(fmt.Sprintf("发现新版本 %s（%s）", info.Version, info.AssetName))
			if autoDownload {
				a.DownloadUpdate(info)
			}
		})
	}()
}

func (a *App) DownloadUpdate(info *updater.ReleaseInfo) {
	if info == nil {
		return
	}
	up := updater.New(a.Cfg.Updater.GitHubRepo)
	staging := filepath.Join(a.Cfg.WorkspaceDir, ".cache", "updates")
	a.UpdateStatus.Set("正在下载更新包 " + info.Version + "...")
	go func() {
		dest, err := up.DownloadToStaging(context.Background(), info, staging)
		a.postUI(func() {
			if err != nil {
				a.UpdateStatus.Set("下载失败: " + err.Error())
				return
			}
			a.UpdateStatus.Set("已下载更新包至: " + dest)
			a.toast("更新包已就绪: " + filepath.Base(dest))
		})
	}()
}

func (a *App) postUI(fn func()) {
	if a.UICtx != nil {
		a.UICtx.Post(fn)
	} else {
		fn()
	}
}

// OpenMoveChapterDialog opens the dialog to move chapterID before/after chapter X.
func (a *App) OpenMoveChapterDialog(chapterID, title string, after bool) {
	a.MoveChapterID.Set(chapterID)
	a.MoveChapterName.Set(title)
	a.MoveAfter.Set(after)
	a.MoveTargetPos.Set("1")
	a.MoveDialogOpen.Set(true)
}

// ConfirmMoveChapter executes MoveChapterRelative and refreshes the sidebar & outline.
func (a *App) ConfirmMoveChapter() {
	book := a.currentBook()
	if book == nil {
		return
	}
	pos, err := strconv.Atoi(strings.TrimSpace(a.MoveTargetPos.Peek()))
	if err != nil {
		a.toast("请输入有效的正整数章节序号")
		return
	}
	chID := a.MoveChapterID.Peek()
	after := a.MoveAfter.Peek()
	moved, err := a.Repo.MoveChapterRelative(book, chID, pos, after)
	if err != nil {
		a.toast(err.Error())
		return
	}
	a.MoveDialogOpen.Set(false)
	if !moved {
		a.toast("目标位置与当前章节相同，无需移动")
		return
	}
	chs, err := a.Repo.LoadChapters(book)
	if err == nil {
		a.Chapters.Set(chs)
		a.Books.Set(slices.Clone(a.Books.Peek()))
		posWord := "前"
		if after {
			posWord = "后"
		}
		a.toast(fmt.Sprintf("已移动到第 %d 章%s（稳定编号未变）", pos, posWord))
	}
}

func (a *App) AddNewChapter() {
	book := a.currentBook()
	if book == nil || len(book.Volumes) == 0 {
		return
	}
	title := fmt.Sprintf("第%d章：未命名新章", len(a.Chapters.Peek())+1)
	ch, err := a.Repo.CreateChapter(book, book.Volumes[0].ID, title)
	if err != nil {
		a.toast("新建章节失败: " + err.Error())
		return
	}
	chs, err := a.Repo.LoadChapters(book)
	if err == nil {
		a.Chapters.Set(chs)
		a.selectChapter(ch.ID, true)
		a.ActiveView.Set(ViewEditor)
	}
}

func (a *App) CreateNewBook() {
	title := strings.TrimSpace(a.NewBookTitle.Peek())
	if title == "" {
		a.toast("请先填写小说名称")
		return
	}
	goal, _ := strconv.Atoi(strings.TrimSpace(a.NewBookGoal.Peek()))
	if goal <= 0 {
		goal = 4000
	}
	desc := strings.TrimSpace(a.NewBookDesc.Peek())
	nb, err := a.Repo.CreateBook(title, desc, goal)
	if err != nil {
		a.toast("创建小说失败: " + err.Error())
		return
	}
	if err := a.refreshBooks(); err != nil {
		a.toast("刷新书目失败: " + err.Error())
		return
	}
	a.NewBookTitle.Set("")
	a.NewBookDesc.Set("")
	a.NewBookGoal.Set("4000")
	a.NewBookOpen.Set(false)
	if err := a.loadBook(nb.DirName); err == nil {
		a.ActiveView.Set(ViewEditor)
	}
	a.toast(fmt.Sprintf("已创建小说《%s》并打开", nb.Title))
}

func (a *App) OpenEditBookDialog(b *model.Book) {
	if b == nil {
		return
	}
	a.EditBookDir.Set(b.DirName)
	a.EditBookTitle.Set(b.Title)
	a.EditBookDesc.Set(b.Description)
	a.EditBookGoal.Set(strconv.Itoa(b.DailyGoal))
	a.EditBookOpen.Set(true)
}

func (a *App) SaveEditedBook() {
	dir := a.EditBookDir.Peek()
	var target *model.Book
	for _, b := range a.Books.Peek() {
		if b.DirName == dir {
			target = b
			break
		}
	}
	if target == nil {
		return
	}
	goal, _ := strconv.Atoi(strings.TrimSpace(a.EditBookGoal.Peek()))
	if err := a.Repo.UpdateBookMeta(target, a.EditBookTitle.Peek(), a.EditBookDesc.Peek(), goal); err != nil {
		a.toast("更新小说信息失败: " + err.Error())
		return
	}
	_ = a.refreshBooks()
	if a.CurrentBookDir.Peek() == dir {
		a.CurrentBookName.Set(target.Title)
	}
	a.EditBookOpen.Set(false)
	a.toast("已保存小说信息")
}

func (a *App) AddVolumeToCurrentBook(volName string) {
	book := a.currentBook()
	if book == nil {
		return
	}
	if _, err := a.Repo.AddVolume(book, volName); err != nil {
		a.toast("新增分卷失败: " + err.Error())
		return
	}
	_ = a.refreshBooks()
	a.NewVolumeInput.Set("")
	a.toast("已新增分卷")
}

func (a *App) ArchiveBookByDir(dirName string) {
	books := a.Books.Peek()
	if len(books) <= 1 {
		a.toast("至少需要保留一本小说")
		return
	}
	if err := a.Repo.ArchiveBook(dirName); err != nil {
		a.toast("归档失败: " + err.Error())
		return
	}
	_ = a.refreshBooks()
	remaining := a.Books.Peek()
	if a.CurrentBookDir.Peek() == dirName && len(remaining) > 0 {
		_ = a.loadBook(remaining[0].DirName)
	}
	a.toast("已安全归档至工作区回收站目录")
}

// SaveAppConfig saves all user settings (including API keys and OSS credentials)
// to the per-user configuration directory path (outside Git and OSS workspace).
func (a *App) SaveAppConfig() {
	newWS := strings.TrimSpace(a.SettingWorkspace.Peek())
	wsChanged := newWS != "" && newWS != a.Cfg.WorkspaceDir
	if newWS != "" {
		a.Cfg.WorkspaceDir = newWS
	}
	a.Cfg.SaveMode = labelToSaveMode(a.SettingSaveMode.Peek())
	if sec, err := strconv.Atoi(strings.TrimSpace(a.SettingIntervalSec.Peek())); err == nil {
		a.Cfg.AutoSaveIntervalSec = sec
	}
	if mx, err := strconv.Atoi(strings.TrimSpace(a.SettingMaxSnaps.Peek())); err == nil {
		a.Cfg.MaxSnapshots = mx
	}

	themeMode := labelToThemeMode(a.SettingThemeMode.Peek())
	a.applyThemePreference(themeMode)

	a.Cfg.UIFont = labelToFontFamily(a.SettingUIFont.Peek())
	a.Cfg.UIFontSize = labelToUIFontSize(a.SettingUIFontSize.Peek())

	prov := labelToProvider(a.SettingAIProvider.Peek())
	a.Cfg.AI.DefaultProvider = prov
	a.AIProviderChoice.Set(providerToLabel(prov))

	a.Cfg.AI.DeepSeek.BaseURL = strings.TrimSpace(a.SettingDSBaseURL.Peek())
	a.Cfg.AI.DeepSeek.APIKey = strings.TrimSpace(a.SettingDSAPIKey.Peek())
	a.Cfg.AI.DeepSeek.Model = strings.TrimSpace(a.SettingDSModel.Peek())
	a.Cfg.AI.AgyCLI.BinaryPath = strings.TrimSpace(a.SettingAgyBinary.Peek())
	extraFields := strings.Fields(a.SettingAgyExtraArgs.Peek())
	a.Cfg.AI.AgyCLI.ExtraArgs = extraFields

	a.Cfg.Sync.OSS.Endpoint = strings.TrimSpace(a.SettingOSSEndpoint.Peek())
	a.Cfg.Sync.OSS.Bucket = strings.TrimSpace(a.SettingOSSBucket.Peek())
	a.Cfg.Sync.OSS.Region = strings.TrimSpace(a.SettingOSSRegion.Peek())
	a.Cfg.Sync.OSS.AccessKeyID = strings.TrimSpace(a.SettingOSSAK.Peek())
	a.Cfg.Sync.OSS.AccessKeySecret = strings.TrimSpace(a.SettingOSSSK.Peek())

	a.Cfg.Updater.GitHubRepo = strings.TrimSpace(a.SettingUpdateRepo.Peek())
	a.Cfg.Updater.AutoCheckOnStartup = a.SettingAutoUpdate.Peek()
	a.Cfg.Normalize()

	if a.CfgPath == "" {
		if p, err := config.UserConfigPath(); err == nil {
			a.CfgPath = p
		}
	}
	if a.CfgPath != "" {
		if err := a.Cfg.Save(a.CfgPath); err != nil {
			a.toast("保存配置失败: " + err.Error())
			return
		}
	}

	a.Snaps.MaxSnapshots = a.Cfg.MaxSnapshots
	a.applyUITypography()
	a.StartAutoSaveTimer()

	if wsChanged {
		a.Repo.WorkspaceDir = a.Cfg.WorkspaceDir
		a.Snaps.WorkspaceDir = a.Cfg.WorkspaceDir
		if err := a.Repo.EnsureBootstrap(); err == nil {
			_ = a.refreshBooks()
			if len(a.Books.Peek()) > 0 {
				_ = a.loadBook(a.Books.Peek()[0].DirName)
			}
		}
	}

	a.toast("配置已保存至用户目录：" + a.CfgPath)
}

func (a *App) RestoreSnapshot(snapID string) {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil {
		return
	}
	content, err := a.Snaps.Restore(book.ID, ch.ID, snapID, a.Bridge.Markdown())
	if err != nil {
		a.toast("恢复失败: " + err.Error())
		return
	}
	a.Bridge.LoadMarkdown(content)
	a.Dirty.Set(true)
	a.recomputeWordCount()
	a.refreshSnapshotCount()
	a.HistoryOpen.Set(false)
	a.toast("已恢复所选历史副本")
}

func (a *App) OpenExport(format store.ExportFormat) {
	book := a.currentBook()
	if book == nil {
		return
	}
	a.ExportPreview.Set(store.ExportBook(book, a.Chapters.Peek(), format))
	a.ExportOpen.Set(true)
}

func (a *App) SaveExportToFile(format store.ExportFormat) {
	book := a.currentBook()
	if book == nil {
		return
	}
	ext := ".txt"
	if format == store.ExportMarkdown {
		ext = ".md"
	}
	outPath := filepath.Join(a.Cfg.WorkspaceDir, book.Title+"_"+string(format)+ext)
	content := store.ExportBook(book, a.Chapters.Peek(), format)
	if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
		a.toast("导出失败: " + err.Error())
		return
	}
	a.toast("已导出至 " + outPath)
}

func (a *App) cardStyle() s.Attr {
	return s.Of(
		s.Background(a.colors.BgCard),
		s.BorderWidth(1),
		s.BorderColor(a.colors.BorderSubtle),
		s.Radius(theme.RadiusCard),
		s.Padding(14),
		s.Gap(10),
	)
}

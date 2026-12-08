package ui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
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
	"github.com/egoist/mygo/ui/richtext"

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
	ChapterTitle        *m.Signal[string]
	ChapterSummary      *m.Signal[string]
	ChapterStatus       *m.Signal[string]
	CNIndent            *m.Signal[bool]
	HanOnlyCount        *m.Signal[bool]
	WordCount           *m.Signal[int]
	Dirty               *m.Signal[bool]
	SnapshotCount       *m.Signal[int]
	FontSize            *m.Signal[float32]
	EditorFontLabel     *m.Signal[string]
	EditorFontSizeLabel *m.Signal[string]
	UIFontFamily        *m.Signal[string]
	UIFontSize          *m.Signal[float32]
	ZenMode             *m.Signal[bool]
	SidebarOpen         *m.Signal[bool]
	IsDark              *m.Signal[bool]
	SyncStatus          *m.Signal[string]
	Conflicts           *m.Signal[[]syncpkg.ConflictCopy]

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
	DeleteBookOpen *m.Signal[bool]
	DeleteBookDir  *m.Signal[string]
	DeleteBookName *m.Signal[string]
	HasBooks       *m.Signal[bool]
	UnsavedOpen    *m.Signal[bool]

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

	// diskMu guards the last body content this app saw on disk, keyed by
	// "<bookDir>/<fileName>". It is how an external edit is detected at save
	// time instead of being overwritten blindly.
	diskMu       sync.Mutex
	diskBaseline map[string]string

	// wsMu guards the workspace root the fsnotify goroutine compares paths
	// against. The UI thread may change the workspace at runtime, so the
	// watcher may not read the repo field directly.
	wsMu   sync.Mutex
	wsRoot string

	// historyDiffMu caches the history dialog diff so a repaint (scroll, hover,
	// any signal read) does not recompute it. Keyed by snapshot ID plus both
	// texts' sizes, which is enough to notice an edit.
	historyDiffMu    sync.Mutex
	historyDiffKey   string
	historyDiffValue []editor.DiffSegment

	// aiCancel cancels the AI call in flight, if any, so switching chapters or
	// pressing 取消 stops it instead of streaming into a stale panel.
	aiMu     sync.Mutex
	aiCancel context.CancelFunc

	// pendingNav is the navigation waiting on the unsaved-changes prompt.
	pendingNavMu sync.Mutex
	pendingNav   func()

	// bookStats caches per-book chapter/word totals for the management view.
	bookStatsMu sync.Mutex
	bookStats   map[string]BookStats
}

// startAICall registers a cancellable AI request. The returned stop must be
// called by the caller when the request finishes.
func (a *App) startAICall() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	a.aiMu.Lock()
	if a.aiCancel != nil {
		a.aiCancel()
	}
	a.aiCancel = cancel
	a.aiMu.Unlock()
	return ctx, cancel
}

// finishAICall clears the registration if it still belongs to cancel.
func (a *App) finishAICall(cancel context.CancelFunc) {
	a.aiMu.Lock()
	if a.aiCancel != nil {
		a.aiCancel = nil
	}
	a.aiMu.Unlock()
	cancel()
}

// CancelAICall aborts the AI request in flight, if any.
func (a *App) CancelAICall() {
	a.aiMu.Lock()
	cancel := a.aiCancel
	a.aiCancel = nil
	a.aiMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

var (
	externalHandlerMu sync.Mutex
	externalHandler   *App
)

// SetExternalChangeHandler tells the watcher bridge which App receives
// external filesystem events. Without it, notifications are dropped.
func SetExternalChangeHandler(a *App) {
	externalHandlerMu.Lock()
	externalHandler = a
	externalHandlerMu.Unlock()
}

// NotifyExternalChange is safe to call from any goroutine, including the
// fsnotify watcher goroutine that exists before the App is constructed.
func NotifyExternalChange(path string) {
	externalHandlerMu.Lock()
	a := externalHandler
	externalHandlerMu.Unlock()
	if a != nil {
		a.handleExternalChange(path)
	}
}

func baselineKey(bookDir, fileName string) string {
	return bookDir + "/" + fileName
}

func sumBody(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// rememberDiskBodies records what is currently on disk for every chapter of a book.
func (a *App) rememberDiskBodies(bookDir string, chapters []*model.Chapter) {
	a.diskMu.Lock()
	defer a.diskMu.Unlock()
	if a.diskBaseline == nil {
		a.diskBaseline = make(map[string]string)
	}
	for _, ch := range chapters {
		if ch == nil || ch.FileName == "" {
			continue
		}
		a.diskBaseline[baselineKey(bookDir, ch.FileName)] = sumBody(ch.Body)
	}
}

func (a *App) diskBaselineOf(bookDir, fileName string) (string, bool) {
	a.diskMu.Lock()
	defer a.diskMu.Unlock()
	v, ok := a.diskBaseline[baselineKey(bookDir, fileName)]
	return v, ok
}

func (a *App) setDiskBaseline(bookDir, fileName, body string) {
	a.diskMu.Lock()
	defer a.diskMu.Unlock()
	if a.diskBaseline == nil {
		a.diskBaseline = make(map[string]string)
	}
	a.diskBaseline[baselineKey(bookDir, fileName)] = sumBody(body)
}

// handleExternalChange reacts to a file written by another program (an editor,
// git checkout, or the cloud sync engine). It must never run on the watcher
// goroutine, because it reads and writes UI signals.
func (a *App) handleExternalChange(path string) {
	a.wsMu.Lock()
	root := a.wsRoot
	a.wsMu.Unlock()
	if root == "" {
		return
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 2 || strings.HasPrefix(parts[0], ".") {
		return
	}
	bookDir := parts[0]
	// In a running window this hops to the UI thread; a headless App (tests,
	// future CLI) has no thread to hop to and applies it inline.
	a.postUI(func() { a.applyExternalChange(bookDir, path) })
}

func (a *App) applyExternalChange(bookDir, path string) {
	if a.Index != nil {
		_ = a.Index.Rebuild(a.Repo, bookDir)
	}
	// Book list changed (new or removed novel directory).
	if err := a.refreshBooks(); err != nil {
		return
	}
	if a.CurrentBookDir.Peek() != bookDir {
		return
	}
	book := a.currentBook()
	if book == nil {
		return
	}
	chapters, err := a.Repo.LoadChapters(book)
	if err != nil {
		return
	}
	activeID := a.ActiveChapterID.Peek()
	var active *model.Chapter
	for _, ch := range chapters {
		if ch.ID == activeID {
			active = ch
			break
		}
	}
	// Chapters that appeared or vanished must show up in the sidebar.
	a.Chapters.Set(chapters)
	a.rememberDiskBodies(bookDir, chapters)

	if active == nil {
		return
	}
	if a.Dirty.Peek() {
		// The user has unsaved text: keep it, and let SaveCurrentChapter
		// notice the disk divergence and write a conflict copy.
		a.toast("检测到磁盘上的章节被外部修改；当前未保存内容将保留，保存时会生成冲突副本")
		return
	}
	a.activeChapterIDStillValid(active, chapters)
	a.Bridge.LoadMarkdown(active.Body)
	a.ChapterTitle.Set(active.Title)
	a.ChapterSummary.Set(active.Summary)
	a.ChapterStatus.Set(string(active.Status))
	a.Dirty.Set(false)
	a.recomputeWordCount()
	a.refreshSnapshotCount()
}

func (a *App) activeChapterIDStillValid(active *model.Chapter, chapters []*model.Chapter) {
	if active == nil {
		return
	}
	for _, ch := range chapters {
		if ch.ID == active.ID {
			a.ActiveChapterID.Set(ch.ID)
			return
		}
	}
}

// readDiskBody returns the body currently stored in a chapter file.
func (a *App) readDiskBody(bookDir, fileName string) (string, bool) {
	raw, err := os.ReadFile(filepath.Join(a.Repo.BookDir(bookDir), "chapters", fileName))
	if err != nil {
		return "", false
	}
	_, body, _ := store.ParseFrontmatter(string(raw))
	return body, true
}

// backupExternalBody keeps a chapter body that another program wrote while the
// user was editing, so saving cannot destroy it.
func (a *App) backupExternalBody(bookDir, fileName, body string) (string, error) {
	stem := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	stamp := time.Now().Format("20060102-150405")
	name := fmt.Sprintf("%s.conflict-%s%s", stem, stamp, filepath.Ext(fileName))
	for seq := 1; seq < 1000; seq++ {
		full := filepath.Join(a.Repo.BookDir(bookDir), "chapters", name)
		if _, err := os.Stat(full); errors.Is(err, os.ErrNotExist) {
			break
		}
		name = fmt.Sprintf("%s.conflict-%s-%d%s", stem, stamp, seq, filepath.Ext(fileName))
	}
	ch := &model.Chapter{FileName: name, Body: body}
	if err := a.Repo.SaveChapter(bookDir, ch); err != nil {
		return "", err
	}
	return name, nil
}

func NewApp(cfg *config.Config, cfgPath string, repo *store.FSRepo, idx *store.SQLiteIndex, watcher *store.Watcher) (*App, error) {
	books, err := repo.ListBooks()
	if err != nil {
		return nil, err
	}
	if err := repo.EnsureBootstrap(); err != nil {
		return nil, err
	}
	// A workspace without any book is a valid state: the user deleted them all.
	if len(books) == 0 {
		books, err = repo.ListBooks()
		if err != nil {
			return nil, err
		}
	}

	initialDir, initialName := "", ""
	if len(books) > 0 {
		initialDir, initialName = books[0].DirName, books[0].Title
	}

	var iconBmp *m.Bitmap
	if len(assets.AppIconPNG) > 0 {
		iconBmp, _ = m.DecodeBitmapScaled(assets.AppIconPNG, 64)
	}

	a := &App{
		Cfg:                 cfg,
		CfgPath:             cfgPath,
		Repo:                repo,
		Snaps:               store.NewSnapshotStore(cfg.WorkspaceDir, cfg.MaxSnapshots),
		Index:               idx,
		Watcher:             watcher,
		IconBitmap:          iconBmp,
		colors:              theme.Colors(),
		Books:               m.NewSignalFunc(books, func(x, y []*model.Book) bool { return false }),
		CurrentBookDir:      m.NewSignal(initialDir),
		CurrentBookName:     m.NewSignal(initialName),
		Chapters:            m.NewSignalFunc([]*model.Chapter(nil), func(x, y []*model.Chapter) bool { return false }),
		ActiveChapterID:     m.NewSignal(""),
		Characters:          m.NewSignalFunc([]*model.Character(nil), func(x, y []*model.Character) bool { return false }),
		WorldEntries:        m.NewSignalFunc([]*model.WorldEntry(nil), func(x, y []*model.WorldEntry) bool { return false }),
		Foreshadows:         m.NewSignalFunc([]model.Foreshadowing(nil), func(x, y []model.Foreshadowing) bool { return false }),
		Timeline:            m.NewSignalFunc([]model.TimelineEvent(nil), func(x, y []model.TimelineEvent) bool { return false }),
		ActiveView:          m.NewSignal(ViewEditor),
		ChapterTitle:        m.NewSignal(""),
		ChapterSummary:      m.NewSignal(""),
		ChapterStatus:       m.NewSignal(string(model.ChapterDrafting)),
		CNIndent:            m.NewSignal(true),
		HanOnlyCount:        m.NewSignal(false),
		WordCount:           m.NewSignal(0),
		Dirty:               m.NewSignal(false),
		SnapshotCount:       m.NewSignal(0),
		FontSize:            m.NewSignal(float32(cfg.EditorFontSize)),
		EditorFontLabel:     m.NewSignal(fontFamilyToLabel(cfg.EditorFont)),
		EditorFontSizeLabel: m.NewSignal(fontSizeToLabel(cfg.EditorFontSize)),
		UIFontFamily:        m.NewSignal(cfg.UIFont),
		UIFontSize:          m.NewSignal(float32(cfg.UIFontSize)),
		ZenMode:             m.NewSignal(false),
		SidebarOpen:         m.NewSignal(true),
		IsDark:              m.NewSignal(cfg.ThemeMode == "dark"),
		SyncStatus:          m.NewSignal("云同步就绪"),
		Conflicts:           m.NewSignalFunc([]syncpkg.ConflictCopy(nil), func(x, y []syncpkg.ConflictCopy) bool { return false }),
		AIProviderChoice:    m.NewSignal(providerToLabel(cfg.AI.DefaultProvider)),
		AIQuickPrompt:       m.NewSignal("检查本章描写与角色状态日志是否有矛盾？"),
		AIQuickOutput:       m.NewSignal(""),
		AIQuickBusy:         m.NewSignal(false),
		ReviewOpen:          m.NewSignal(false),
		ReviewTitle:         m.NewSignal(""),
		ReviewProvider:      m.NewSignal(""),
		ReviewPills:         m.NewSignalFunc([]string(nil), func(x, y []string) bool { return false }),
		ReviewConflicts:     m.NewSignalFunc([]editor.ConflictItem(nil), func(x, y []editor.ConflictItem) bool { return false }),
		ReviewSegments:      m.NewSignalFunc([]editor.DiffSegment(nil), func(x, y []editor.DiffSegment) bool { return false }),
		ReviewProposed:      m.NewSignal(""),
		ReviewBusy:          m.NewSignal(false),
		SearchOpen:          m.NewSignal(false),
		SearchQuery:         m.NewSignal(""),
		SearchResults:       m.NewSignalFunc([]store.SearchResult(nil), func(x, y []store.SearchResult) bool { return false }),
		HistoryOpen:         m.NewSignal(false),
		HistoryList:         m.NewSignalFunc([]model.Snapshot(nil), func(x, y []model.Snapshot) bool { return false }),
		SelectedSnapID:      m.NewSignal(""),
		ConflictOpen:        m.NewSignal(false),
		ExportOpen:          m.NewSignal(false),
		ExportPreview:       m.NewSignal(""),
		FSFilter:            m.NewSignal(FSFilterAll),
		MoveDialogOpen:      m.NewSignal(false),
		MoveChapterID:       m.NewSignal(""),
		MoveChapterName:     m.NewSignal(""),
		MoveAfter:           m.NewSignal(true),
		MoveTargetPos:       m.NewSignal("1"),
		NewBookOpen:         m.NewSignal(false),
		NewBookTitle:        m.NewSignal(""),
		NewBookDesc:         m.NewSignal(""),
		NewBookGoal:         m.NewSignal("4000"),
		EditBookOpen:        m.NewSignal(false),
		EditBookDir:         m.NewSignal(""),
		EditBookTitle:       m.NewSignal(""),
		EditBookDesc:        m.NewSignal(""),
		EditBookGoal:        m.NewSignal("4000"),
		NewVolumeInput:      m.NewSignal(""),
		DeleteBookOpen:      m.NewSignal(false),
		DeleteBookDir:       m.NewSignal(""),
		DeleteBookName:      m.NewSignal(""),
		HasBooks:            m.NewSignalFunc(len(books) > 0, nil),
		UnsavedOpen:         m.NewSignal(false),
		SettingWorkspace:    m.NewSignal(cfg.WorkspaceDir),
		SettingSaveMode:     m.NewSignal(saveModeToLabel(cfg.SaveMode)),
		SettingIntervalSec:  m.NewSignal(strconv.Itoa(cfg.AutoSaveIntervalSec)),
		SettingMaxSnaps:     m.NewSignal(strconv.Itoa(cfg.MaxSnapshots)),
		SettingThemeMode:    m.NewSignal(themeModeToLabel(cfg.ThemeMode)),
		SettingUIFont:       m.NewSignal(fontFamilyToLabel(cfg.UIFont)),
		SettingUIFontSize:   m.NewSignal(uiFontSizeToLabel(cfg.UIFontSize)),
		SettingAIProvider:   m.NewSignal(providerToLabel(cfg.AI.DefaultProvider)),
		SettingDSBaseURL:    m.NewSignal(cfg.AI.DeepSeek.BaseURL),
		SettingDSAPIKey:     m.NewSignal(cfg.AI.DeepSeek.APIKey),
		SettingDSModel:      m.NewSignal(cfg.AI.DeepSeek.Model),
		SettingAgyBinary:    m.NewSignal(cfg.AI.AgyCLI.BinaryPath),
		SettingAgyExtraArgs: m.NewSignal(strings.Join(cfg.AI.AgyCLI.ExtraArgs, " ")),
		SettingOSSEndpoint:  m.NewSignal(cfg.Sync.OSS.Endpoint),
		SettingOSSBucket:    m.NewSignal(cfg.Sync.OSS.Bucket),
		SettingOSSRegion:    m.NewSignal(cfg.Sync.OSS.Region),
		SettingOSSAK:        m.NewSignal(cfg.Sync.OSS.AccessKeyID),
		SettingOSSSK:        m.NewSignal(cfg.Sync.OSS.AccessKeySecret),
		SettingUpdateRepo:   m.NewSignal(cfg.Updater.GitHubRepo),
		SettingAutoUpdate:   m.NewSignal(cfg.Updater.AutoCheckOnStartup),
		UpdateStatus:        m.NewSignal(fmt.Sprintf("当前版本 %s（仓库 %s）", updater.CurrentVersion, cfg.Updater.GitHubRepo)),
		LatestRelease:       m.NewSignal[*updater.ReleaseInfo](nil),
	}

	a.Bridge = editor.NewBridge("", true, float32(cfg.EditorFontSize))
	a.wsRoot = cfg.WorkspaceDir
	a.refreshBookStats()
	if len(books) > 0 {
		if err := a.loadBook(books[0].DirName); err != nil {
			return nil, err
		}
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
	a.HasBooks.Set(len(books) > 0)
	a.refreshBookStats()
	return nil
}

// BookStats is the precomputed summary the book list renders. Loading chapters
// inside the view body meant every repaint hit the disk for every book.
type BookStats struct {
	Chapters   int
	TotalWords int
}

func (a *App) refreshBookStats() {
	stats := make(map[string]BookStats, len(a.Books.Peek()))
	for _, b := range a.Books.Peek() {
		chs, err := a.Repo.LoadChapters(b)
		if err != nil {
			continue
		}
		n := 0
		for _, ch := range chs {
			n += ch.WordCount
		}
		stats[b.DirName] = BookStats{Chapters: len(chs), TotalWords: n}
	}
	a.bookStatsMu.Lock()
	a.bookStats = stats
	a.bookStatsMu.Unlock()
}

func (a *App) bookStat(dirName string) BookStats {
	a.bookStatsMu.Lock()
	defer a.bookStatsMu.Unlock()
	return a.bookStats[dirName]
}
func (a *App) clearBookState() {
	a.CurrentBookDir.Set("")
	a.CurrentBookName.Set("")
	a.Chapters.Set(nil)
	a.Characters.Set(nil)
	a.WorldEntries.Set(nil)
	a.Foreshadows.Set(nil)
	a.Timeline.Set(nil)
	a.ActiveChapterID.Set("")
	a.ChapterTitle.Set("")
	a.ChapterSummary.Set("")
	a.ChapterStatus.Set(string(model.ChapterDrafting))
	a.Bridge.LoadMarkdown("")
	a.Dirty.Set(false)
	a.ReviewOpen.Set(false)
	a.SnapshotCount.Set(0)
	a.HistoryList.Set(nil)
	a.recomputeWordCount()
}

func (a *App) loadBook(dirName string) error {
	if dirName == "" {
		a.clearBookState()
		return nil
	}
	book, err := a.Repo.LoadBook(dirName)
	if err != nil {
		return err
	}
	chapters, broken, err := a.Repo.LoadChaptersReported(book)
	if err != nil {
		return err
	}
	if len(broken) > 0 {
		a.toast(fmt.Sprintf("有 %d 个章节文件元数据损坏、已跳过：%s", len(broken), strings.Join(broken, "、")))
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
	a.rememberDiskBodies(dirName, chapters)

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
			a.OpenBook(b.DirName)
			return
		}
	}
}

// OpenBook switches to another novel, protecting unsaved text first. Every
// path that opens a book goes through here so none of them can drop a draft.
func (a *App) OpenBook(dirName string) {
	if dirName == "" || dirName == a.CurrentBookDir.Peek() {
		return
	}
	open := func() {
		if err := a.loadBook(dirName); err != nil {
			a.toast("打开小说失败: " + err.Error())
		}
	}
	if !a.Dirty.Peek() {
		open()
		return
	}
	if a.Cfg.SaveMode == config.SaveModeManualOnly {
		a.askUnsaved(open)
		return
	}
	a.SaveCurrentChapter("切换书籍自动保存")
	open()
}

// askUnsaved stops a navigation that would discard unsaved text in manual-only
// mode and asks what to do, instead of dropping the draft silently.
func (a *App) askUnsaved(action func()) {
	a.pendingNavMu.Lock()
	a.pendingNav = action
	a.pendingNavMu.Unlock()
	a.UnsavedOpen.Set(true)
}

// ResolveUnsaved answers the pending-navigation prompt.
// choice: "save" keeps the edits, "discard" drops them, anything else cancels.
func (a *App) ResolveUnsaved(choice string) {
	a.pendingNavMu.Lock()
	action := a.pendingNav
	a.pendingNav = nil
	a.pendingNavMu.Unlock()
	a.UnsavedOpen.Set(false)
	switch choice {
	case "save":
		a.SaveCurrentChapter("切换前手动保存")
		if action != nil {
			action()
		}
	case "discard":
		a.Dirty.Set(false)
		if action != nil {
			action()
		}
	default:
		// Canceled: restore the book picker to the book actually open.
		if b := a.currentBook(); b != nil {
			a.CurrentBookName.Set(b.Title)
		}
	}
}

func (a *App) selectChapter(chapterID string, savePrevious bool) {
	if savePrevious && a.Dirty.Peek() {
		if a.Cfg.SaveMode == config.SaveModeManualOnly {
			a.askUnsaved(func() { a.selectChapter(chapterID, false) })
			return
		}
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
	// A review still streaming for the previous chapter must not land in the
	// new one.
	a.CancelAICall()
	a.ReviewBusy.Set(false)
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
// a gzip history snapshot if content changed.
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

	// If another program changed this file since we last read or wrote it,
	// keep its version as a conflict copy before our write replaces it.
	if base, ok := a.diskBaselineOf(book.DirName, ch.FileName); ok {
		if diskBody, read := a.readDiskBody(book.DirName, ch.FileName); read {
			if sumBody(diskBody) != base && sumBody(diskBody) != sumBody(ch.Body) {
				name, err := a.backupExternalBody(book.DirName, ch.FileName, diskBody)
				if err != nil {
					a.toast("保存中止：磁盘版本无法备份（" + err.Error() + "）")
					return
				}
				a.toast("检测到外部修改，已保留冲突副本 " + name)
			}
		}
	}

	if err := a.Repo.SaveChapter(book.DirName, ch); err != nil {
		a.toast("保存失败: " + err.Error())
		return
	}
	a.setDiskBaseline(book.DirName, ch.FileName, ch.Body)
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
				// The tick fires on a timer goroutine, but every value read here
				// (dirty flag, config, UI context) belongs to the UI thread.
				// Hop first, then decide, or the reads race with editing.
				a.postUI(func() {
					if a.Dirty.Peek() {
						a.SaveCurrentChapter(fmt.Sprintf("定时自动保存（每 %d 秒）", a.Cfg.AutoSaveIntervalSec))
					}
				})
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
	// The review session resolves its proposal against plain-text offsets, so a
	// whole-chapter review must remember the plain text, not the Markdown.
	sessionOriginal := target
	if start == end {
		sessionOriginal = a.Bridge.PlainText()
	}
	bundle := ai.AssembleContext(book, a.Chapters.Peek(), ch, a.Characters.Peek(), a.WorldEntries.Peek(), a.Foreshadows.Peek(), target)
	prov := a.activeProvider()

	sess := editor.NewReviewSession("逻辑冲突检查", prov.Name(), bundle.Pills, start, end, sessionOriginal)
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
	ctx, cancel := a.startAICall()
	go func() {
		defer a.finishAICall(cancel)
		var buf strings.Builder
		err := prov.StreamChat(ctx, req, func(tok string) {
			buf.WriteString(tok)
		})
		a.postUI(func() {
			a.ReviewBusy.Set(false)
			if ctx.Err() != nil {
				// Cancelled by the user or superseded by a new chapter: do not
				// overwrite whatever the panel shows now.
				return
			}
			if err != nil {
				// No rewrite is invented locally: a hard-coded replacement only
				// fits one demo chapter and would corrupt anyone else's prose.
				conflicts := a.localRuleHints(book, ch, target)
				conflicts = append(conflicts, editor.ConflictItem{
					Evidence: "提示",
					Message:  "远端服务未就绪（" + err.Error() + "），已展示本地状态日志校验结果",
				})
				sess.SetConflictsOnly(conflicts)
				a.ReviewConflicts.Set(conflicts)
				a.ReviewSegments.Set(nil)
				a.ReviewProposed.Set("")
				return
			}
			proposed := strings.TrimSpace(buf.String())
			if proposed == "" {
				sess.SetConflictsOnly(a.localRuleHints(book, ch, target))
				a.ReviewConflicts.Set(sess.Conflicts)
				a.ReviewSegments.Set(nil)
				a.ReviewProposed.Set("")
				return
			}
			sess.SetProposal(a.localRuleHints(book, ch, target), proposed)
			a.ReviewConflicts.Set(sess.Conflicts)
			a.ReviewSegments.Set(sess.Segments)
			a.ReviewProposed.Set(sess.ProposedText)
		})
	}()
}

// localRuleHints runs the book's own consistency rules against the text. Rules
// live in wiki/conflict_rules.yaml; nothing about a specific novel is baked
// into the app.
func (a *App) localRuleHints(book *model.Book, ch *model.Chapter, target string) []editor.ConflictItem {
	if book == nil || ch == nil {
		return nil
	}
	rules, err := a.Repo.LoadConflictRules(book.DirName)
	if err != nil {
		return nil
	}
	order := book.ChapterOrderMap()
	hits := model.EvaluateConflictRules(order, a.Characters.Peek(), ch.ID, rules, target)
	items := make([]editor.ConflictItem, 0, len(hits))
	for _, hit := range hits {
		title := hit.Rule.Title
		if title == "" {
			title = hit.Rule.ID
		}
		msg := hit.Rule.Message
		if msg == "" {
			msg = fmt.Sprintf("%s 在%s已记录「%s」，正文出现「%s」，与规则「%s」冲突。",
				hit.Character, a.chapterDisplayNum(hit.StateChapterID), hit.StateLabel, hit.Rule.TextContains, title)
		}
		items = append(items, editor.ConflictItem{
			Evidence: fmt.Sprintf("%s · %s（%s）", title, hit.Character, a.chapterDisplayNum(hit.StateChapterID)),
			Message:  msg,
		})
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
	currentMarkdown := a.Bridge.Markdown()
	currentPlain := a.Bridge.PlainText()
	start, end, ok := a.ReviewSession.Resolve(currentPlain)
	if !ok {
		a.toast("正文在检查之后已被修改，无法定位原选区；请重新生成建议")
		a.ReviewOpen.Set(false)
		return
	}
	book := a.currentBook()
	if book != nil {
		_, _, _ = a.Snaps.CreateIfChanged(book.ID, ch.ID, "智能润色采纳前备份", currentMarkdown)
	}
	if a.ReviewSession.Scope == editor.ReviewScopeDocument {
		// A whole-chapter proposal is Markdown: parse it so formatting survives.
		a.Bridge.LoadMarkdown(a.ReviewSession.ProposedText)
		a.Bridge.MarkSaved()
	} else if !a.Bridge.ReplaceRuneRange(start, end, plainProposal(a.ReviewSession.ProposedText)) {
		a.toast("采纳失败：无法在正文中应用建议")
		return
	}
	a.ReviewSession.State = editor.ReviewAccepted
	a.Dirty.Set(true)
	a.recomputeWordCount()
	a.refreshSnapshotCount()
	a.ReviewOpen.Set(false)
	a.toast("已采纳优化，采纳前版本已存入历史副本")
}

// plainProposal flattens Markdown so a selection rewrite cannot insert literal
// markers such as ** into the prose.
func plainProposal(s string) string {
	if !strings.ContainsAny(s, "*_#>`[]") {
		return s
	}
	return richtext.ParseMarkdown(s).PlainText()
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
	ctx, cancel := a.startAICall()
	go func() {
		defer a.finishAICall(cancel)
		err := prov.StreamChat(ctx, req, func(tok string) {
			a.postUI(func() {
				a.AIQuickOutput.Update(func(v string) string { return v + tok })
			})
		})
		a.postUI(func() {
			a.AIQuickBusy.Set(false)
			if ctx.Err() != nil {
				return
			}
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
	ctx, cancel := a.startAICall()
	go func() {
		defer a.finishAICall(cancel)
		var sb strings.Builder
		err := prov.StreamChat(ctx, req, func(tok string) { sb.WriteString(tok) })
		a.postUI(func() {
			if ctx.Err() != nil {
				return
			}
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
	if err := a.Repo.ArchiveBook(dirName); err != nil {
		a.toast("归档失败: " + err.Error())
		return
	}
	a.afterBookRemoved(dirName)
	a.toast("已安全归档至工作区回收站目录")
}

// OpenDeleteBookDialog asks for confirmation before permanently deleting a novel.
func (a *App) OpenDeleteBookDialog(b *model.Book) {
	if b == nil {
		return
	}
	a.DeleteBookDir.Set(b.DirName)
	a.DeleteBookName.Set(b.Title)
	a.DeleteBookOpen.Set(true)
}

// DeleteBookPermanently removes the selected novel together with its chapters,
// wiki entries, timeline, full-text index rows and history snapshots.
func (a *App) DeleteBookPermanently(dirName string) {
	if dirName == "" {
		return
	}
	book, _ := a.Repo.LoadBook(dirName) // best effort: we only need the stable ID
	snapshotKey := dirName
	if book != nil && book.ID != "" {
		snapshotKey = book.ID
	}
	if err := a.Repo.DeleteBook(dirName); err != nil {
		a.toast("删除小说失败: " + err.Error())
		return
	}
	if a.Index != nil {
		_ = a.Index.DeleteBook(dirName)
	}
	_ = a.Snaps.DeleteBook(snapshotKey)
	a.afterBookRemoved(dirName)
	a.DeleteBookOpen.Set(false)
	a.toast("已删除小说及其全部数据")
}

// afterBookRemoved refreshes the book list and switches to another novel or to
// the empty-workspace state.
func (a *App) afterBookRemoved(dirName string) {
	if err := a.refreshBooks(); err != nil {
		a.toast("刷新书目失败: " + err.Error())
		return
	}
	remaining := a.Books.Peek()
	if a.CurrentBookDir.Peek() == dirName {
		if len(remaining) > 0 {
			_ = a.loadBook(remaining[0].DirName)
		} else {
			a.clearBookState()
		}
	}
	if len(remaining) == 0 {
		a.ActiveView.Set(ViewBooks)
	}
}

// OpenWorkspace switches to a different workspace root: it stops the old
// watcher, closes its index, opens the new index, re-bootstraps, reloads books
// and starts a watcher on the new directory. Leaving the old watcher and index
// alive meant edits in the new workspace were never observed and the old
// book's index rows lingered.
func (a *App) OpenWorkspace(newDir string) error {
	newDir = strings.TrimSpace(newDir)
	if newDir == "" {
		return errors.New("工作区目录不能为空")
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		return err
	}

	// Stop the old watcher first: it points at the previous tree.
	if a.Watcher != nil {
		_ = a.Watcher.Close()
		a.Watcher = nil
	}
	oldIndex := a.Index
	a.Index = nil
	if oldIndex != nil {
		_ = oldIndex.Close()
	}

	a.Cfg.WorkspaceDir = newDir
	a.Repo.WorkspaceDir = newDir
	a.Snaps.WorkspaceDir = newDir
	a.wsMu.Lock()
	a.wsRoot = newDir
	a.wsMu.Unlock()

	if err := a.Repo.EnsureBootstrap(); err != nil {
		return err
	}
	idx, err := store.OpenSQLiteIndex(filepath.Join(newDir, ".cache", "index.db"))
	if err != nil {
		return err
	}
	a.Index = idx

	books, err := a.Repo.ListBooks()
	if err != nil {
		return err
	}
	a.Books.Set(books)
	a.HasBooks.Set(len(books) > 0)
	a.refreshBookStats()
	for _, b := range books {
		_ = idx.Rebuild(a.Repo, b.DirName)
	}

	watcher, err := store.StartWatcher(newDir, func(path string) {
		NotifyExternalChange(path)
	})
	if err != nil {
		// A disabled watcher is survivable; the app still reads from disk on save.
		a.Repo.OnWrite = nil
	} else {
		a.Watcher = watcher
		a.Repo.OnWrite = watcher.MarkSelfWrite
	}

	if len(books) > 0 {
		return a.loadBook(books[0].DirName)
	}
	a.clearBookState()
	return nil
}

// ExportConfigTemplate writes the current settings to
// Workspace/config.export.yaml with every secret stripped, so the file can be
// shared, committed, or synced without leaking an API key or credential.
func (a *App) ExportConfigTemplate() {
	outPath := filepath.Join(a.Cfg.WorkspaceDir, "config.export.yaml")
	if err := a.Cfg.SaveNonSecrets(outPath); err != nil {
		a.toast("导出配置模板失败: " + err.Error())
		return
	}
	a.toast("已导出脱敏配置模板（不含密钥）: " + outPath)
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
		if err := a.OpenWorkspace(a.Cfg.WorkspaceDir); err != nil {
			a.toast("切换工作区失败: " + err.Error())
			return
		}
	}

	a.toast("配置已保存至用户目录：" + a.CfgPath)
}

// historyDiff returns the diff between the editor body and a snapshot, cached
// per snapshot so repainting the dialog is cheap.
func (a *App) historyDiff(snapID, current, target string) []editor.DiffSegment {
	key := snapID + ":" + sumBody(current) + ":" + sumBody(target)
	a.historyDiffMu.Lock()
	defer a.historyDiffMu.Unlock()
	if a.historyDiffKey == key && a.historyDiffValue != nil {
		return a.historyDiffValue
	}
	segs := editor.ComputeRuneDiff(current, target)
	a.historyDiffKey = key
	a.historyDiffValue = segs
	return segs
}

// restoreSnapshotContent backs up the current body and returns the snapshot content.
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

// exportFileName builds a safe default file name from a book title. Titles come
// from synced data, so they may contain separators or traversal segments.
func exportFileName(title string, format store.ExportFormat) string {
	safe := strings.TrimSpace(title)
	replacer := strings.NewReplacer("/", "_", `\`, "_", ":", "_", "*", "_", "?",
		"_", `"`, "_", "<", "_", ">", "_", "|", "_", "\x00", "_")
	safe = replacer.Replace(safe)
	safe = strings.ReplaceAll(safe, "..", "_")
	safe = strings.Trim(safe, " .")
	if safe == "" {
		safe = "gowrite-export"
	}
	ext := ".txt"
	if format == store.ExportMarkdown {
		ext = ".md"
	}
	return safe + "_" + string(format) + ext
}

// SaveExportToFile asks for a destination and writes the export there. The
// native dialog blocks until dismissed, so it runs off the UI thread and the
// result is applied back on it.
func (a *App) SaveExportToFile(format store.ExportFormat) {
	book := a.currentBook()
	if book == nil {
		return
	}
	content := store.ExportBook(book, a.Chapters.Peek(), format)
	name := exportFileName(book.Title, format)

	if a.Win == nil || a.UICtx == nil {
		// Headless (tests, CLI): write to the workspace with a sanitized name.
		outPath := filepath.Join(a.Cfg.WorkspaceDir, name)
		if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
			a.toast("导出失败: " + err.Error())
			return
		}
		a.toast("已导出至 " + outPath)
		return
	}

	filters := []mygo.FileFilter{{Name: "文本文件", Extensions: []string{"txt", "md"}}}
	if format == store.ExportMarkdown {
		filters = []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}}
	}
	win := a.Win
	defaultPath := filepath.Join(a.Cfg.WorkspaceDir, name)
	go func() {
		chosen, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       "导出整书",
			DefaultPath: defaultPath,
			Filters:     filters,
		})
		a.postUI(func() {
			if err != nil {
				a.toast("导出失败: " + err.Error())
				return
			}
			if chosen == "" {
				return // canceled
			}
			if err := os.WriteFile(chosen, []byte(content), 0o644); err != nil {
				a.toast("导出失败: " + err.Error())
				return
			}
			a.toast("已导出至 " + chosen)
		})
	}()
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

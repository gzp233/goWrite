package ui

import (
	"context"
	"crypto/rand"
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
	"sync/atomic"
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
	ViewRules         ViewKind = "rules"
	ViewSettings      ViewKind = "settings"
)

// App holds reactive state and services for the GoWrite native UI window.
type App struct {
	Cfg        *config.Config
	CfgPath    string
	Repo       *store.FSRepo
	Snaps      *store.SnapshotStore
	AICache    *store.AICacheStore
	Index      *store.SQLiteIndex
	Watcher    *store.Watcher
	Win        *mygo.Window
	uiCtx      atomic.Pointer[m.Context]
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
	Rules           *m.Signal[[]model.Rule]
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
	SidebarWidth        *m.Signal[float32]
	InspectorWidth      *m.Signal[float32]
	DetailSplitWidth    *m.Signal[float32]
	FolderWorldOpen     *m.Signal[bool]
	FolderCharsOpen     *m.Signal[bool]
	FolderFSOpen        *m.Signal[bool]
	FolderChaptersOpen  *m.Signal[bool]
	CollapsedVolumes    *m.Signal[map[string]bool]
	IsDark              *m.Signal[bool]
	SyncStatus          *m.Signal[string]
	Conflicts           *m.Signal[[]syncpkg.ConflictCopy]

	// AI Review & Assistant signals
	AIProviderChoice    *m.Signal[string] // DeepSeek | Agy CLI
	InspectorTab        *m.Signal[int]    // 0: 辅助, 1: 摘要, 2: 检查
	AIQuickPrompt       *m.Signal[string]
	AIQuickOutput       *m.Signal[string]
	AIQuickBusy         *m.Signal[bool]
	SummaryBusy         *m.Signal[bool]
	SummaryEditing      *m.Signal[bool]
	SummaryStateChanges *m.Signal[[]ai.SuggestedStateChange]
	CheckScope          *m.Signal[model.RuleScope]
	CheckRecentN        *m.Signal[string]
	CheckExtraInput     *m.Signal[string]
	CheckBusyScope      *m.Signal[model.RuleScope]
	SingleCheckResult   *m.Signal[*store.CheckCacheEntry]
	MultiCheckResult    *m.Signal[*store.CheckCacheEntry]
	ReviewBusy          *m.Signal[bool]

	// In-chapter Find & Replace signals
	FindOpen         *m.Signal[bool]
	FindQuery        *m.Signal[string]
	ReplaceText      *m.Signal[string]
	FindMatches      *m.Signal[[]editor.RuneRange]
	FindCurrent      *m.Signal[int]
	FindHighlightVer *m.Signal[int]

	// @Mention autocomplete signals for AIQuickPrompt
	MentionOpen       *m.Signal[bool]
	MentionQuery      *m.Signal[string]
	MentionAtRune     *m.Signal[int]
	MentionCursorRune *m.Signal[int]
	MentionSelected   *m.Signal[int]
	MentionItems      *m.Signal[[]MentionCandidate]

	// Master-Detail selection & editor form signals (Characters / World / Foreshadowing / Timeline / Style / Taboos)
	SelectedCharID         *m.Signal[string]
	CharDialogOpen         *m.Signal[bool]
	CharDialogMode         *m.Signal[string] // "create" | "edit"
	CharFormName           *m.Signal[string]
	CharFormRealm          *m.Signal[string]
	CharFormTags           *m.Signal[string]
	CharFormWeapons        *m.Signal[string]
	CharFormState          *m.Signal[string]
	CharFormBio            *m.Signal[string]
	CharFormLinkedChapter  *m.Signal[bool]
	CharNewStateChapter    *m.Signal[string]
	CharNewStateText       *m.Signal[string]
	CharAIPanelOpen        *m.Signal[bool]
	CharAIMode             *m.Signal[string] // "new" | "expand"
	CharAIPrompt           *m.Signal[string]
	CharAIBusy             *m.Signal[bool]
	CharAIError            *m.Signal[string]
	CharAIPreview          *m.Signal[*model.Character]

	SelectedWorldID       *m.Signal[string]
	WorldDialogOpen       *m.Signal[bool]
	WorldDialogMode       *m.Signal[string] // "create" | "edit"
	WorldFormTitle        *m.Signal[string]
	WorldFormCategory     *m.Signal[string]
	WorldFormContent      *m.Signal[string]
	WorldAIPanelOpen      *m.Signal[bool]
	WorldAIMode           *m.Signal[string] // "new" | "expand"
	WorldAIPrompt         *m.Signal[string]
	WorldAIBusy           *m.Signal[bool]
	WorldAIError          *m.Signal[string]
	WorldAIPreview        *m.Signal[*model.WorldEntry]

	SelectedForeshadowID  *m.Signal[string]
	FSDialogOpen          *m.Signal[bool]
	FSDialogMode          *m.Signal[string] // "create" | "edit"
	FSFormTitle           *m.Signal[string]
	FSFormStatus          *m.Signal[string]
	FSFormPlantedChapter  *m.Signal[string]
	FSFormRelatedIDs      *m.Signal[[]string]
	FSFormRule            *m.Signal[string]

	SelectedTimelineID    *m.Signal[string]
	TimelineEditing       *m.Signal[bool]
	TLFormAnchor          *m.Signal[string]
	TLFormEvent           *m.Signal[string]
	TLFormChapter         *m.Signal[string]
	TLFormCharIDs         *m.Signal[[]string]

	SelectedRuleID        *m.Signal[string]
	RuleEditing           *m.Signal[bool]
	RuleScopeFilter       *m.Signal[string] // "全部" | "章内规则" | "跨章规则"
	RuleFormTitle         *m.Signal[string]
	RuleFormScope         *m.Signal[string] // "章内规则" | "跨章规则"
	RuleFormCategory      *m.Signal[string]
	RuleFormSeverity      *m.Signal[string] // "高危" | "提醒"
	RuleFormEnabled       *m.Signal[bool]
	RuleFormSource        *m.Signal[string]
	RuleFormDesc          *m.Signal[string]
	RuleExtractOpen       *m.Signal[bool]
	RuleExtractSource     *m.Signal[string]
	RuleExtractNote       *m.Signal[string]
	RuleExtractBusy       *m.Signal[bool]
	RuleExtractError      *m.Signal[string]
	RuleExtractPreview    *m.Signal[[]ExtractedRuleItem]

	TemplateSyncOpen      *m.Signal[bool]
	TemplateGlobalItems   *m.Signal[[]TemplateChoiceItem]
	TemplateSourceBook    *m.Signal[string]
	TemplateBookItems     *m.Signal[[]TemplateChoiceItem]

	SelectedOutlineChapterID *m.Signal[string]
	OutlineEditingSummary    *m.Signal[bool]
	OutlineSummaryDraft      *m.Signal[string]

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
	SettingOSSPrefix    *m.Signal[string]
	SettingOSSRegion    *m.Signal[string]
	SettingOSSAK        *m.Signal[string]
	SettingOSSSK        *m.Signal[string]
	SettingUpdateRepo   *m.Signal[string]
	SettingAutoUpdate   *m.Signal[bool]
	UpdateStatus        *m.Signal[string]
	LatestRelease       *m.Signal[*updater.ReleaseInfo]
	ReadyUpdate         *m.Signal[*updater.StagedUpdate]
	UpdateConfirmOpen   *m.Signal[bool]
	UpdateBusy          *m.Signal[bool]
	StartUpdateInstall  func(*updater.StagedUpdate) error

	// Non-signal state guarded by main thread / mutex
	Bridge      *editor.Bridge
	colors      theme.ColorSet
	startupOnce   sync.Once
	tickerMu      sync.Mutex
	autoTicker    *time.Ticker
	stopTicker    chan struct{}

	// The revision belongs to the document loaded into the editor.
	editorBook, editorFile, editorRevision string

	// wsMu guards the workspace root the fsnotify goroutine compares paths
	// against. The UI thread may change the workspace at runtime, so the
	// watcher may not read the repo field directly.
	wsMu   sync.Mutex
	wsRoot string

	syncRunning bool
	localWrites sync.Mutex
	ruleEditBase model.Rule

	// historyDiffMu caches the history dialog diff so a repaint (scroll, hover,
	// any signal read) does not recompute it. Keyed by snapshot ID plus both
	// texts' sizes, which is enough to notice an edit.
	historyDiffMu    sync.Mutex
	historyDiffKey   string
	historyDiffValue []editor.DiffSegment

	aiMu      sync.Mutex
	aiCurrent *aiCall

	// pendingNav is the navigation waiting on the unsaved-changes prompt.
	pendingNavMu sync.Mutex
	pendingNav   func()

	// bookStats caches per-book chapter/word totals for the management view.
	bookStatsMu sync.Mutex
	bookStats   map[string]BookStats
}

type aiCall struct {
	ctx     context.Context
	cancel  context.CancelFunc
	book    string
	chapter string
	file    string
}

func (a *App) startAICall() *aiCall {
	a.CancelAICall()
	ctx, cancel := context.WithCancel(context.Background())
	call := &aiCall{
		ctx: ctx, cancel: cancel,
		book: a.editorBook, chapter: a.ActiveChapterID.Peek(), file: a.editorFile,
	}
	a.aiMu.Lock()
	a.aiCurrent = call
	a.aiMu.Unlock()
	return call
}

func (a *App) startAICallForBook() *aiCall {
	a.CancelAICall()
	ctx, cancel := context.WithCancel(context.Background())
	call := &aiCall{
		ctx: ctx, cancel: cancel,
		book: a.CurrentBookDir.Peek(),
	}
	a.aiMu.Lock()
	a.aiCurrent = call
	a.aiMu.Unlock()
	return call
}

func (a *App) finishAICall(call *aiCall) {
	a.aiMu.Lock()
	if a.aiCurrent == call {
		a.aiCurrent = nil
	}
	a.aiMu.Unlock()
	call.cancel()
}

func (a *App) postAI(call *aiCall, done bool, apply func()) {
	a.postUI(func() {
		if done {
			defer a.finishAICall(call)
		}
		a.aiMu.Lock()
		active := a.aiCurrent == call
		a.aiMu.Unlock()
		if !active || call.ctx.Err() != nil {
			return
		}
		if call.chapter == "" {
			if call.book == a.CurrentBookDir.Peek() {
				apply()
			}
			return
		}
		if call.book == a.editorBook && call.chapter == a.ActiveChapterID.Peek() && call.file == a.editorFile {
			apply()
		}
	})
}

func (a *App) CancelAICall() {
	a.aiMu.Lock()
	call := a.aiCurrent
	a.aiCurrent = nil
	a.aiMu.Unlock()
	if call != nil {
		call.cancel()
		a.ReviewBusy.Set(false)
		a.CheckBusyScope.Set("")
		a.AIQuickBusy.Set(false)
		a.SummaryBusy.Set(false)
		a.CharAIBusy.Set(false)
		a.WorldAIBusy.Set(false)
		a.RuleExtractBusy.Set(false)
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

func sumBody(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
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
	a.postUI(func() {
		if a.Repo.WorkspaceDir == root {
			a.applyExternalChange(bookDir)
		}
	})
}

func (a *App) applyExternalChange(bookDir string) {
	if err := a.refreshBooks(); err != nil {
		return
	}
	if a.Index != nil {
		if _, err := a.Repo.LoadBook(bookDir); errors.Is(err, os.ErrNotExist) {
			_ = a.Index.DeleteBook(bookDir)
		} else {
			_ = a.Index.Rebuild(a.Repo, bookDir)
		}
	}
	if a.CurrentBookDir.Peek() == "" {
		if _, err := a.Repo.LoadBook(bookDir); err == nil {
			_ = a.loadBook(bookDir)
		}
		return
	}
	if a.CurrentBookDir.Peek() != bookDir {
		return
	}
	book := a.currentBook()
	if book == nil {
		a.toast("当前小说已被外部移除，编辑内容仍保留在窗口中")
		return
	}
	a.CurrentBookName.Set(book.Title)
	if chars, err := a.Repo.LoadCharacters(bookDir); err == nil {
		a.Characters.Set(chars)
	}
	if worlds, err := a.Repo.LoadWorldEntries(bookDir); err == nil {
		a.WorldEntries.Set(worlds)
	}
	if fss, err := a.Repo.LoadForeshadowing(bookDir); err == nil {
		a.Foreshadows.Set(fss)
	}
	if tl, err := a.Repo.LoadTimeline(bookDir); err == nil {
		a.Timeline.Set(tl)
	}
	if rules, err := a.Repo.LoadRules(bookDir); err == nil {
		a.Rules.Set(rules)
	}
	chapters, err := a.Repo.LoadChapters(book)
	if err == nil {
		a.Chapters.Set(chapters)
	}
	a.refreshMasterDetailSelections()
	if err != nil {
		return
	}
	a.refreshSnapshotCount()
	active := a.currentChapter()
	if active == nil || active.FileName != a.editorFile {
		if a.editorFile != "" {
			a.toast("当前章节已被外部移除，编辑内容仍保留在窗口中")
		}
		return
	}
	if active.DiskRevision == a.editorRevision {
		return
	}
	if a.Dirty.Peek() {
		a.toast("检测到外部修改，保存时会保留磁盘版本")
		return
	}
	a.showChapter(active)
}

func (a *App) migrateLegacyBookHistories() error {
	if a.Snaps == nil {
		return nil
	}
	books, err := a.Repo.ListBooks()
	if err != nil {
		return err
	}
	idCounts := make(map[string]int, len(books))
	for _, book := range books {
		idCounts[book.ID]++
	}
	var failures []error
	for _, book := range books {
		err := a.Snaps.MigrateLegacyBook(book.DirName)
		if idCounts[book.ID] == 1 {
			err = errors.Join(err, a.Snaps.MigrateLegacySnapshotIDs(a.Repo, book))
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", book.DirName, err))
		}
	}
	return errors.Join(failures...)
}

func (a *App) backupExternalChapter(bookDir, fileName string, raw []byte) error {
	ext := filepath.Ext(fileName)
	name := strings.TrimSuffix(fileName, ext) + ".conflict-" + rand.Text() + ext
	return a.Repo.WriteFileAtomic(filepath.Join(a.Repo.BookDir(bookDir), "chapters", name), raw)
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
		Snaps:               store.NewBookHistory(cfg.WorkspaceDir, cfg.MaxSnapshots),
		AICache:             store.NewAICacheStore(cfg.WorkspaceDir),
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
		Rules:               m.NewSignalFunc([]model.Rule(nil), func(x, y []model.Rule) bool { return false }),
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
		SidebarWidth:        m.NewSignal(cfg.SidebarWidth),
		InspectorWidth:      m.NewSignal(cfg.InspectorWidth),
		DetailSplitWidth:    m.NewSignal(float32(300)),
		FolderWorldOpen:     m.NewSignal(false),
		FolderCharsOpen:     m.NewSignal(false),
		FolderFSOpen:        m.NewSignal(false),
		FolderChaptersOpen:  m.NewSignal(true),
		CollapsedVolumes:    m.NewSignalFunc(map[string]bool{}, func(x, y map[string]bool) bool { return false }),
		IsDark:              m.NewSignal(cfg.ThemeMode == "dark"),
		SyncStatus:          m.NewSignal("云同步就绪"),
		Conflicts:           m.NewSignalFunc([]syncpkg.ConflictCopy(nil), func(x, y []syncpkg.ConflictCopy) bool { return false }),
		AIProviderChoice:    m.NewSignal(providerToLabel(cfg.AI.DefaultProvider)),
		InspectorTab:        m.NewSignal(0),
		AIQuickPrompt:       m.NewSignal("检查本章描写与角色状态日志是否有矛盾？"),
		AIQuickOutput:       m.NewSignal(""),
		AIQuickBusy:         m.NewSignal(false),
		SummaryBusy:         m.NewSignal(false),
		SummaryEditing:      m.NewSignal(false),
		SummaryStateChanges: m.NewSignalFunc([]ai.SuggestedStateChange(nil), func(x, y []ai.SuggestedStateChange) bool { return false }),
		CheckScope:          m.NewSignal(model.RuleScopeChapter),
		CheckRecentN:        m.NewSignal("5"),
		CheckExtraInput:     m.NewSignal(""),
		CheckBusyScope:      m.NewSignal(model.RuleScope("")),
		SingleCheckResult:   m.NewSignalFunc[*store.CheckCacheEntry](nil, func(x, y *store.CheckCacheEntry) bool { return false }),
		MultiCheckResult:    m.NewSignalFunc[*store.CheckCacheEntry](nil, func(x, y *store.CheckCacheEntry) bool { return false }),
		ReviewBusy:          m.NewSignal(false),
		FindOpen:            m.NewSignal(false),
		FindQuery:           m.NewSignal(""),
		ReplaceText:         m.NewSignal(""),
		FindMatches:         m.NewSignalFunc([]editor.RuneRange(nil), func(x, y []editor.RuneRange) bool { return false }),
		FindCurrent:         m.NewSignal(0),
		FindHighlightVer:    m.NewSignal(0),
		MentionOpen:         m.NewSignal(false),
		MentionQuery:        m.NewSignal(""),
		MentionAtRune:       m.NewSignal(0),
		MentionCursorRune:   m.NewSignal(0),
		MentionSelected:     m.NewSignal(0),
		MentionItems:        m.NewSignalFunc([]MentionCandidate(nil), func(x, y []MentionCandidate) bool { return false }),
		SelectedCharID:      m.NewSignal(""),
		CharDialogOpen:      m.NewSignal(false),
		CharDialogMode:      m.NewSignal("create"),
		CharFormName:        m.NewSignal(""),
		CharFormRealm:       m.NewSignal(""),
		CharFormTags:        m.NewSignal(""),
		CharFormWeapons:     m.NewSignal(""),
		CharFormState:       m.NewSignal(""),
		CharFormBio:         m.NewSignal(""),
		CharFormLinkedChapter: m.NewSignal(false),
		CharNewStateChapter: m.NewSignal(""),
		CharNewStateText:    m.NewSignal(""),
		CharAIPanelOpen:     m.NewSignal(false),
		CharAIMode:          m.NewSignal("new"),
		CharAIPrompt:        m.NewSignal(""),
		CharAIBusy:          m.NewSignal(false),
		CharAIError:         m.NewSignal(""),
		CharAIPreview:       m.NewSignal[*model.Character](nil),
		SelectedWorldID:     m.NewSignal(""),
		WorldDialogOpen:     m.NewSignal(false),
		WorldDialogMode:     m.NewSignal("create"),
		WorldFormTitle:      m.NewSignal(""),
		WorldFormCategory:   m.NewSignal(""),
		WorldFormContent:    m.NewSignal(""),
		WorldAIPanelOpen:    m.NewSignal(false),
		WorldAIMode:         m.NewSignal("new"),
		WorldAIPrompt:       m.NewSignal(""),
		WorldAIBusy:         m.NewSignal(false),
		WorldAIError:        m.NewSignal(""),
		WorldAIPreview:      m.NewSignal[*model.WorldEntry](nil),
		SelectedForeshadowID: m.NewSignal(""),
		FSDialogOpen:        m.NewSignal(false),
		FSDialogMode:        m.NewSignal("create"),
		FSFormTitle:         m.NewSignal(""),
		FSFormStatus:        m.NewSignal(FSFilterPlanted),
		FSFormPlantedChapter: m.NewSignal(""),
		FSFormRelatedIDs:    m.NewSignalFunc([]string(nil), func(x, y []string) bool { return false }),
		FSFormRule:          m.NewSignal(""),
		SelectedTimelineID:  m.NewSignal(""),
		TimelineEditing:     m.NewSignal(false),
		TLFormAnchor:        m.NewSignal(""),
		TLFormEvent:         m.NewSignal(""),
		TLFormChapter:       m.NewSignal(""),
		TLFormCharIDs:       m.NewSignalFunc([]string(nil), func(x, y []string) bool { return false }),
		SelectedRuleID:      m.NewSignal(""),
		RuleEditing:         m.NewSignal(false),
		RuleScopeFilter:     m.NewSignal("全部"),
		RuleFormTitle:       m.NewSignal(""),
		RuleFormScope:       m.NewSignal("章内规则"),
		RuleFormCategory:    m.NewSignal(""),
		RuleFormSeverity:    m.NewSignal("提醒"),
		RuleFormEnabled:     m.NewSignal(true),
		RuleFormSource:      m.NewSignal(""),
		RuleFormDesc:        m.NewSignal(""),
		RuleExtractOpen:     m.NewSignal(false),
		RuleExtractSource:   m.NewSignal(""),
		RuleExtractNote:     m.NewSignal(""),
		RuleExtractBusy:     m.NewSignal(false),
		RuleExtractError:    m.NewSignal(""),
		RuleExtractPreview:  m.NewSignalFunc([]ExtractedRuleItem(nil), func(x, y []ExtractedRuleItem) bool { return false }),
		TemplateSyncOpen:    m.NewSignal(false),
		TemplateGlobalItems: m.NewSignalFunc([]TemplateChoiceItem(nil), func(x, y []TemplateChoiceItem) bool { return false }),
		TemplateSourceBook:  m.NewSignal(""),
		TemplateBookItems:   m.NewSignalFunc([]TemplateChoiceItem(nil), func(x, y []TemplateChoiceItem) bool { return false }),
		SelectedOutlineChapterID: m.NewSignal(""),
		OutlineEditingSummary:    m.NewSignal(false),
		OutlineSummaryDraft:      m.NewSignal(""),
		SearchOpen:               m.NewSignal(false),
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
		SettingOSSPrefix:    m.NewSignal(cfg.Sync.OSS.Prefix),
		SettingOSSRegion:    m.NewSignal(cfg.Sync.OSS.Region),
		SettingOSSAK:        m.NewSignal(cfg.Sync.OSS.AccessKeyID),
		SettingOSSSK:        m.NewSignal(cfg.Sync.OSS.AccessKeySecret),
		SettingUpdateRepo:   m.NewSignal(cfg.Updater.GitHubRepo),
		SettingAutoUpdate:   m.NewSignal(cfg.Updater.AutoCheckOnStartup),
		UpdateStatus:        m.NewSignal(fmt.Sprintf("当前版本 %s（仓库 %s）", updater.CurrentVersion, cfg.Updater.GitHubRepo)),
		LatestRelease:       m.NewSignal[*updater.ReleaseInfo](nil),
		ReadyUpdate:         m.NewSignal[*updater.StagedUpdate](nil),
		UpdateConfirmOpen:   m.NewSignal(false),
		UpdateBusy:          m.NewSignal(false),
	}

	a.Bridge = editor.NewBridge("", true, float32(cfg.EditorFontSize))
	a.wsRoot = cfg.WorkspaceDir
	if err := a.migrateLegacyBookHistories(); err != nil {
		a.toast("无法导入旧版历史副本: " + err.Error())
	}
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
	return nil
}

func (a *App) currentChapter() *model.Chapter {
	id := a.ActiveChapterID.Peek()
	for _, ch := range a.Chapters.Peek() {
		if ch.ID == id {
			return ch
		}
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
	a.CancelAICall()
	a.CurrentBookDir.Set("")
	a.CurrentBookName.Set("")
	a.Chapters.Set(nil)
	a.Characters.Set(nil)
	a.WorldEntries.Set(nil)
	a.Foreshadows.Set(nil)
	a.Timeline.Set(nil)
	a.Rules.Set(nil)
	a.ActiveChapterID.Set("")
	a.editorBook, a.editorFile, a.editorRevision = "", "", ""
	a.ChapterTitle.Set("")
	a.ChapterSummary.Set("")
	a.ChapterStatus.Set(string(model.ChapterDrafting))
	a.SummaryEditing.Set(false)
	a.SummaryStateChanges.Set(nil)
	a.SelectedOutlineChapterID.Set("")
	a.OutlineEditingSummary.Set(false)
	a.OutlineSummaryDraft.Set("")
	a.Bridge.LoadMarkdown("")
	a.Dirty.Set(false)
	a.SingleCheckResult.Set(nil)
	a.MultiCheckResult.Set(nil)
	a.AIQuickOutput.Set("")
	a.FindMatches.Set(nil)
	a.FindCurrent.Set(0)
	a.FindHighlightVer.Update(func(v int) int { return v + 1 })
	a.SnapshotCount.Set(0)
	a.HistoryList.Set(nil)
	a.selectCharacterByID("")
	a.selectWorldByID("")
	a.selectForeshadowByID("")
	a.selectTimelineByID("")
	a.selectRuleByID("")
	a.recomputeWordCount()
}

type loadedBook struct {
	book        *model.Book
	chapters    []*model.Chapter
	broken      []string
	chars       []*model.Character
	worlds      []*model.WorldEntry
	foreshadows []model.Foreshadowing
	timeline    []model.TimelineEvent
	rules       []model.Rule
}

func readBook(repo *store.FSRepo, dirName string) (*loadedBook, error) {
	book, err := repo.LoadBook(dirName)
	if err != nil {
		return nil, err
	}
	chapters, broken, err := repo.LoadChaptersReported(book)
	if err != nil {
		return nil, err
	}
	chars, err := repo.LoadCharacters(dirName)
	if err != nil {
		return nil, err
	}
	worlds, err := repo.LoadWorldEntries(dirName)
	if err != nil {
		return nil, err
	}
	fss, err := repo.LoadForeshadowing(dirName)
	if err != nil {
		return nil, err
	}
	tl, err := repo.LoadTimeline(dirName)
	if err != nil {
		return nil, err
	}
	rules, err := repo.LoadRules(dirName)
	if err != nil {
		return nil, err
	}

	return &loadedBook{book, chapters, broken, chars, worlds, fss, tl, rules}, nil
}

func (a *App) loadBook(dirName string) error {
	if dirName == "" {
		a.clearBookState()
		return nil
	}
	loaded, err := readBook(a.Repo, dirName)
	if err != nil {
		return err
	}
	a.showBook(loaded)
	return nil
}

func (a *App) showBook(loaded *loadedBook) {
	a.CancelAICall()
	dirName := loaded.book.DirName
	chapters := loaded.chapters
	if len(loaded.broken) > 0 {
		a.toast(fmt.Sprintf("有 %d 个章节文件无法读取、已跳过：%s", len(loaded.broken), strings.Join(loaded.broken, "、")))
	}
	a.CurrentBookDir.Set(dirName)
	a.CurrentBookName.Set(loaded.book.Title)
	a.Chapters.Set(chapters)
	a.Characters.Set(loaded.chars)
	a.WorldEntries.Set(loaded.worlds)
	a.Foreshadows.Set(loaded.foreshadows)
	a.Timeline.Set(loaded.timeline)
	a.Rules.Set(loaded.rules)

	if a.Index != nil {
		_ = a.Index.Rebuild(a.Repo, dirName)
	}
	if len(chapters) > 0 {
		a.selectChapter(chapters[len(chapters)-1].ID, false)
	} else {
		a.ActiveChapterID.Set("")
		a.editorBook, a.editorFile, a.editorRevision = "", "", ""
		a.ChapterTitle.Set("")
		a.ChapterSummary.Set("")
		a.SummaryEditing.Set(false)
		a.SummaryStateChanges.Set(nil)
		a.Bridge.LoadMarkdown("")
		a.Dirty.Set(false)
		a.SingleCheckResult.Set(nil)
		a.MultiCheckResult.Set(nil)
		a.AIQuickOutput.Set("")
		a.recomputeWordCount()
	}
	a.syncMasterDetailSelections()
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
	a.leaveDraft("切换书籍自动保存", open)
}

func (a *App) leaveDraft(reason string, action func()) {
	if a.CanCloseEditor(reason, action) {
		action()
	}
}

// CanCloseEditor lets a native close or quit event be canceled while a draft
// still needs to be saved or the user is choosing what to do with it.
func (a *App) CanCloseEditor(reason string, retry func()) bool {
	if !a.Dirty.Peek() {
		return true
	}
	if a.Cfg.SaveMode == config.SaveModeManualOnly {
		a.askUnsaved(retry)
		return false
	}
	if a.SaveCurrentChapter(reason) {
		return true
	}
	a.askUnsaved(retry)
	return false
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
		if !a.SaveCurrentChapter("切换前手动保存") {
			a.askUnsaved(action)
			return
		}
		if action != nil {
			action()
		}
	case "recover":
		if err := a.recoverDraft(); err != nil {
			a.toast("无法另存草稿: " + err.Error())
			a.askUnsaved(action)
			return
		}
		a.Dirty.Set(false)
		if action != nil {
			action()
		}
	case "discard":
		a.Dirty.Set(false)
		if ch := a.currentChapter(); ch != nil && ch.FileName == a.editorFile {
			a.showChapter(ch)
		}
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

func (a *App) recoverDraft() error {
	settings := a.CfgPath
	if settings == "" {
		var err error
		settings, err = config.UserConfigPath()
		if err != nil {
			return err
		}
	}
	dir := filepath.Join(filepath.Dir(settings), "recovered-drafts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	draft := model.Chapter{
		ID:      a.ActiveChapterID.Peek(),
		Title:   a.ChapterTitle.Peek(),
		Summary: a.ChapterSummary.Peek(),
		Status:  model.ChapterStatus(a.ChapterStatus.Peek()),
	}
	data, err := store.FormatFrontmatter(draft, a.Bridge.Markdown())
	if err != nil {
		return err
	}
	name := time.Now().Format("20060102-150405") + "-" + rand.Text() + ".md"
	if err := store.WriteRootAtomic(root, name, data, nil); err != nil {
		return err
	}
	a.toast("草稿已另存到 " + filepath.Join(dir, name))
	return nil
}

func (a *App) selectChapter(chapterID string, savePrevious bool) {
	if savePrevious {
		a.leaveDraft("关闭章节页自动保存", func() { a.selectChapter(chapterID, false) })
		return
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
	a.showChapter(target)
}

func (a *App) showChapter(target *model.Chapter) {
	a.CancelAICall()
	a.editorBook, a.editorFile, a.editorRevision = a.CurrentBookDir.Peek(), target.FileName, target.DiskRevision
	a.ReviewBusy.Set(false)
	a.CheckBusyScope.Set("")
	a.SummaryBusy.Set(false)
	a.SummaryEditing.Set(false)
	a.SummaryStateChanges.Set(nil)
	a.ActiveChapterID.Set(target.ID)
	a.selectOutlineChapter(target.ID)
	a.ChapterTitle.Set(target.Title)
	a.ChapterSummary.Set(target.Summary)
	a.ChapterStatus.Set(string(target.Status))
	a.Bridge.LoadMarkdown(target.Body)
	a.Dirty.Set(false)
	a.loadChapterAICache(a.editorBook, target.FileName)
	a.RefreshChapterFind(false)
	a.recomputeWordCount()
	a.refreshSnapshotCount()
	a.refreshCharChapterLink()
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
	list, err := a.Snaps.List(book.DirName, ch.FileName)
	if err == nil {
		a.SnapshotCount.Set(len(list))
		a.HistoryList.Set(list)
	}
}

// SaveCurrentChapter writes the active chapter Markdown atomically and creates
// a gzip history snapshot if content changed.
func (a *App) SaveCurrentChapter(reason string) bool {
	a.localWrites.Lock()
	defer a.localWrites.Unlock()
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil || book.DirName != a.editorBook || ch.FileName != a.editorFile || a.editorRevision == "" {
		if a.Dirty.Peek() {
			a.toast("保存中止：当前章节文件已移除或更换，未保存内容仍在编辑器中")
		}
		return false
	}
	draft := *ch
	draft.Title = strings.TrimSpace(a.ChapterTitle.Peek())
	if draft.Title == "" {
		draft.Title = draft.ID
	}
	draft.Summary = strings.TrimSpace(a.ChapterSummary.Peek())
	draft.Status = model.ChapterStatus(a.ChapterStatus.Peek())
	draft.Body = a.Bridge.Markdown()

	raw, err := a.Repo.ReadChapterRaw(book.DirName, draft.FileName)
	if err != nil {
		a.toast("无法读取当前章节，未保存内容仍在编辑器中: " + err.Error())
		return false
	}
	revision := store.Revision(raw)
	externalEdit := revision != a.editorRevision
	if externalEdit {
		if err := a.backupExternalChapter(book.DirName, draft.FileName, raw); err != nil {
			a.toast("保存中止：磁盘版本无法备份: " + err.Error())
			return false
		}
	}
	if err := a.Repo.SaveChapterIfVersion(book.DirName, &draft, revision); err != nil {
		a.toast("保存失败: " + err.Error())
		return false
	}
	*ch = draft
	a.editorRevision = ch.DiskRevision
	_, created, historyErr := a.Snaps.CreateIfChanged(book.DirName, ch.FileName, reason, ch.Body)
	if created {
		a.refreshSnapshotCount()
	}
	a.Bridge.MarkSaved()
	a.Dirty.Set(false)
	a.Chapters.Set(slices.Clone(a.Chapters.Peek()))
	if a.Index != nil {
		_ = a.Index.UpsertDoc(book.DirName+":"+ch.ID, book.DirName, store.KindChapter, ch.Title, ch.Summary+"\n"+ch.Body)
	}
	switch {
	case historyErr != nil:
		a.toast("正文已保存，历史副本保存失败: " + historyErr.Error())
	case externalEdit:
		a.toast("正文已保存，已保留外部版本")
	default:
		a.toast(fmt.Sprintf("已保存《%s》（%s）", ch.Title, reason))
	}
	return true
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
	a.CancelAICall()
	a.persistLayoutWidths()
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

func (a *App) persistLayoutWidths() {
	if a.Cfg == nil {
		return
	}
	a.Cfg.SidebarWidth = a.SidebarWidth.Peek()
	a.Cfg.InspectorWidth = a.InspectorWidth.Peek()
	a.Cfg.Normalize()
	if a.CfgPath != "" {
		_ = a.Cfg.Save(a.CfgPath)
	}
}

func (a *App) toast(msg string) {
	if uiCtx := a.uiCtx.Load(); uiCtx != nil {
		uiCtx.Toast(msg)
	}
}

// syncWindowThemeAndSource applies window themes and OS theme source without writing any UI signals,
// so it is safe to invoke inside View().
func (a *App) syncWindowThemeAndSource() {
	if uiCtx := a.uiCtx.Load(); uiCtx != nil {
		uiCtx.SetThemes(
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
	a.RunUnifiedCheck(selection)
}

func (a *App) parsedCheckRecentN() int {
	n, err := strconv.Atoi(strings.TrimSpace(a.CheckRecentN.Peek()))
	if err != nil || n <= 0 {
		return 5
	}
	if n > 50 {
		return 50
	}
	return n
}

func (a *App) activeRulesCount(scope model.RuleScope) int {
	n := 0
	for _, r := range a.Rules.Peek() {
		if r.Enabled && r.EffectiveScope() == scope {
			n++
		}
	}
	return n
}

func (a *App) loadChapterAICache(bookDir, chapterFile string) {
	if a.AICache == nil || bookDir == "" || chapterFile == "" {
		a.SingleCheckResult.Set(nil)
		a.MultiCheckResult.Set(nil)
		a.AIQuickOutput.Set("")
		return
	}
	cached, err := a.AICache.Load(bookDir, chapterFile)
	if err != nil {
		a.SingleCheckResult.Set(nil)
		a.MultiCheckResult.Set(nil)
		a.AIQuickOutput.Set("")
		return
	}
	a.SingleCheckResult.Set(cached.SingleCheck)
	a.MultiCheckResult.Set(cached.MultiCheck)
	a.AIQuickOutput.Set(cached.AssistOutput)
}

func (a *App) persistChapterAICache() {
	if a.AICache == nil || a.editorBook == "" || a.editorFile == "" {
		return
	}
	assist := a.AIQuickOutput.Peek()
	assistAt := ""
	if strings.TrimSpace(assist) != "" {
		assistAt = time.Now().Format("2006-01-02 15:04:05")
	}
	payload := store.ChapterAICache{
		SingleCheck:  a.SingleCheckResult.Peek(),
		MultiCheck:   a.MultiCheckResult.Peek(),
		AssistOutput: assist,
		AssistAt:     assistAt,
	}
	_ = a.AICache.Save(a.editorBook, a.editorFile, payload)
}

func (a *App) ClearCurrentCheckResult() {
	if a.CheckScope.Peek() == model.RuleScopeCrossChapter {
		a.MultiCheckResult.Set(nil)
	} else {
		a.SingleCheckResult.Set(nil)
	}
	a.persistChapterAICache()
}

func (a *App) ClearQuickAIOutput() {
	a.AIQuickOutput.Set("")
	a.persistChapterAICache()
}

func (a *App) OpenChapterFind() {
	a.FindOpen.Set(true)
	a.RefreshChapterFind(false)
}

func (a *App) CloseChapterFind() {
	a.FindOpen.Set(false)
	a.FindMatches.Set(nil)
	a.FindCurrent.Set(0)
	a.FindHighlightVer.Update(func(v int) int { return v + 1 })
}

func (a *App) RefreshChapterFind(jumpToMatch bool) {
	if !a.FindOpen.Peek() {
		a.FindMatches.Set(nil)
		a.FindCurrent.Set(0)
		a.FindHighlightVer.Update(func(v int) int { return v + 1 })
		return
	}
	matches := a.Bridge.FindAll(a.FindQuery.Peek())
	a.FindMatches.Set(matches)
	cur := a.FindCurrent.Peek()
	if len(matches) == 0 {
		cur = 0
	} else if cur < 0 || cur >= len(matches) {
		cur = 0
	}
	a.FindCurrent.Set(cur)
	if jumpToMatch && len(matches) > 0 {
		a.Bridge.SelectRange(matches[cur].Start, matches[cur].End)
	}
	a.FindHighlightVer.Update(func(v int) int { return v + 1 })
}

func (a *App) FindNextMatch() {
	matches := a.FindMatches.Peek()
	if len(matches) == 0 {
		a.RefreshChapterFind(true)
		return
	}
	next := (a.FindCurrent.Peek() + 1) % len(matches)
	a.FindCurrent.Set(next)
	a.Bridge.SelectRange(matches[next].Start, matches[next].End)
	a.FindHighlightVer.Update(func(v int) int { return v + 1 })
}

func (a *App) FindPrevMatch() {
	matches := a.FindMatches.Peek()
	if len(matches) == 0 {
		a.RefreshChapterFind(true)
		return
	}
	prev := a.FindCurrent.Peek() - 1
	if prev < 0 {
		prev = len(matches) - 1
	}
	a.FindCurrent.Set(prev)
	a.Bridge.SelectRange(matches[prev].Start, matches[prev].End)
	a.FindHighlightVer.Update(func(v int) int { return v + 1 })
}

func (a *App) ReplaceCurrentMatch() {
	query := a.FindQuery.Peek()
	if query == "" {
		return
	}
	matches := a.Bridge.FindAll(query)
	if len(matches) == 0 {
		a.FindMatches.Set(nil)
		a.FindCurrent.Set(0)
		a.FindHighlightVer.Update(func(v int) int { return v + 1 })
		a.toast("未找到匹配文本")
		return
	}
	cur := a.FindCurrent.Peek()
	if cur < 0 || cur >= len(matches) {
		cur = 0
	}
	r := matches[cur]
	if !a.Bridge.ReplaceRuneRange(r.Start, r.End, a.ReplaceText.Peek()) {
		a.toast("替换失败")
		return
	}
	a.Dirty.Set(true)
	a.recomputeWordCount()
	a.RefreshChapterFind(true)
}

func (a *App) ReplaceAllInChapter() {
	query := a.FindQuery.Peek()
	if query == "" {
		return
	}
	count := a.Bridge.ReplaceAllMatches(query, a.ReplaceText.Peek())
	if count == 0 {
		a.toast("未找到可替换的匹配文本")
		return
	}
	a.Dirty.Set(true)
	a.recomputeWordCount()
	a.RefreshChapterFind(false)
	a.toast(fmt.Sprintf("已在本章替换 %d 处", count))
}

func (a *App) RunUnifiedCheck(selection string) {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil {
		return
	}
	draft := *ch
	draft.Body = a.Bridge.Markdown()
	ch = &draft
	target := selection
	start, end := 0, 0
	if sel, st, en := a.Bridge.SelectedText(); sel != "" && target == "" {
		target = sel
		start, end = st, en
	}
	if strings.TrimSpace(target) == "" {
		target = ch.Body
	}

	scope := a.CheckScope.Peek()
	if scope != model.RuleScopeCrossChapter {
		scope = model.RuleScopeChapter
	}
	extraInput := strings.TrimSpace(a.CheckExtraInput.Peek())
	extras := ai.ContextExtras{
		Timeline:       a.Timeline.Peek(),
		Rules:          a.Rules.Peek(),
		PrecedingCount: 3,
	}
	if scope == model.RuleScopeCrossChapter {
		extras.PrecedingCount = a.parsedCheckRecentN()
		extras.IncludeAllWorld = true
	}

	mentionInput := target
	if extraInput != "" {
		mentionInput += "\n" + extraInput
	}
	bundle := ai.AssembleContextWithExtras(book, a.Chapters.Peek(), ch, a.Characters.Peek(), a.WorldEntries.Peek(), a.Foreshadows.Peek(), mentionInput, extras)
	prov := a.activeProvider()

	title := "单章检查"
	rulePill := fmt.Sprintf("章内规则 %d 条", a.activeRulesCount(model.RuleScopeChapter))
	if scope == model.RuleScopeCrossChapter {
		title = "多章检查"
		rulePill = fmt.Sprintf("跨章规则 %d 条", a.activeRulesCount(model.RuleScopeCrossChapter))
	}
	if start != end {
		title += "（选区）"
	} else {
		title += "（全章）"
	}
	pills := append([]string{rulePill}, bundle.Pills...)

	call := a.startAICall()
	a.CheckBusyScope.Set(scope)
	a.ReviewBusy.Set(true)

	req := ai.BuildUnifiedCheckPrompt(bundle, ch, target, scope, a.Rules.Peek(), extraInput)

	go func() {
		var buf strings.Builder
		err := prov.StreamChat(call.ctx, req, func(tok string) {
			buf.WriteString(tok)
		})
		a.postAI(call, true, func() {
			a.ReviewBusy.Set(false)
			a.CheckBusyScope.Set("")

			var issues []store.CheckCacheIssue
			for _, hint := range a.localRuleHints(book, ch, target) {
				issues = append(issues, store.CheckCacheIssue{
					Evidence: hint.Evidence,
					Message:  hint.Message,
				})
			}
			if err != nil {
				issues = append(issues, store.CheckCacheIssue{
					Evidence: "提示",
					Message:  "远端服务未就绪（" + err.Error() + "）",
				})
			} else {
				for _, iss := range ai.ParseCheckIssues(buf.String()) {
					issues = append(issues, store.CheckCacheIssue{
						Evidence: iss.Evidence,
						Message:  iss.Message,
					})
				}
			}
			if len(issues) == 0 {
				issues = append(issues, store.CheckCacheIssue{
					Evidence: "检查结果",
					Message:  "未发现明显问题。",
				})
			}

			entry := &store.CheckCacheEntry{
				Title:     title,
				Provider:  prov.Name(),
				UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
				Pills:     pills,
				Issues:    issues,
			}
			if scope == model.RuleScopeCrossChapter {
				a.MultiCheckResult.Set(entry)
			} else {
				a.SingleCheckResult.Set(entry)
			}
			a.persistChapterAICache()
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
	a.MentionOpen.Set(false)
	draft := *ch
	draft.Body = a.Bridge.Markdown()
	ch = &draft
	bundle := ai.AssembleContextWithExtras(book, a.Chapters.Peek(), ch, a.Characters.Peek(), a.WorldEntries.Peek(), a.Foreshadows.Peek(), prompt, ai.ContextExtras{
		Timeline: a.Timeline.Peek(),
	})
	prov := a.activeProvider()

	call := a.startAICall()
	a.AIQuickBusy.Set(true)
	a.AIQuickOutput.Set("")
	req := ai.ChatRequest{
		SystemPrompt: "你是长篇小说创作助手，请依据拼装的设定、时间线与状态日志回答，结构清晰（可使用小标题与要点列表）。",
		Messages:     []ai.ChatMessage{{Role: "user", Content: bundle.PromptText + "\n## 用户指令\n" + prompt}},
		Temperature:  0.4,
	}
	go func() {
		err := prov.StreamChat(call.ctx, req, func(tok string) {
			a.postAI(call, false, func() {
				a.AIQuickOutput.Update(func(v string) string { return v + tok })
			})
		})
		a.postAI(call, true, func() {
			a.AIQuickBusy.Set(false)
			if err != nil {
				a.AIQuickOutput.Set("已拼装上下文：\n" + strings.Join(bundle.Pills, " · ") + "\n\n调用未完成：" + err.Error())
			}
			a.persistChapterAICache()
		})
	}()
}

func (a *App) GenerateChapterSummary() {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil {
		return
	}
	draft := *ch
	draft.Body = a.Bridge.Markdown()
	ch = &draft
	bundle := ai.AssembleContextWithExtras(book, a.Chapters.Peek(), ch, a.Characters.Peek(), a.WorldEntries.Peek(), a.Foreshadows.Peek(), "", ai.ContextExtras{
		Timeline: a.Timeline.Peek(),
	})
	prov := a.activeProvider()
	req := ai.BuildChapterSummaryPrompt(bundle, ch)

	a.SummaryBusy.Set(true)
	a.SummaryEditing.Set(false)
	a.SummaryStateChanges.Set(nil)
	a.toast("正在生成本章摘要与状态变化...")
	call := a.startAICall()
	go func() {
		var sb strings.Builder
		err := prov.StreamChat(call.ctx, req, func(tok string) { sb.WriteString(tok) })
		a.postAI(call, true, func() {
			a.SummaryBusy.Set(false)
			if err != nil || strings.TrimSpace(sb.String()) == "" {
				runes := []rune(strings.Join(strings.Fields(a.Bridge.PlainText()), ""))
				if len(runes) > 48 {
					ch.Summary = string(runes[:48]) + "……"
				} else {
					ch.Summary = string(runes)
				}
				a.SummaryStateChanges.Set(nil)
			} else {
				res := ai.ParseChapterSummaryResult(sb.String())
				ch.Summary = res.Summary
				a.SummaryStateChanges.Set(res.StateChanges)
			}
			a.ChapterSummary.Set(ch.Summary)
			a.Dirty.Set(true)
			a.toast("已更新本章摘要与状态建议（保存后将写入章节元数据）")
		})
	}()
}

func (a *App) ApplySummaryStateChange(idx int) {
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil {
		return
	}
	changes := a.SummaryStateChanges.Peek()
	if idx < 0 || idx >= len(changes) {
		return
	}
	item := changes[idx]
	chars := a.Characters.Peek()
	var target *model.Character
	for _, c := range chars {
		if strings.EqualFold(strings.TrimSpace(c.Name), strings.TrimSpace(item.CharacterName)) ||
			strings.Contains(c.Name, item.CharacterName) {
			target = c
			break
		}
	}
	if target == nil {
		a.toast("未在角色档案中找到「" + item.CharacterName + "」，请先创建该角色")
		return
	}
	order := book.ChapterOrderMap()
	target.StateLog = append(target.StateLog, model.StateLogEntry{
		ChapterID:  ch.ID,
		ChapterSeq: order[ch.ID],
		Label:      item.Label,
		UpdatedAt:  time.Now().Format(time.RFC3339),
	})
	target.CurrentState = item.Label
	if err := a.Repo.SaveCharacter(book.DirName, target); err != nil {
		a.toast("保存角色状态失败: " + err.Error())
		return
	}
	a.Characters.Set(slices.Clone(chars))
	a.reindexBook(book.DirName)
	next := slices.Delete(slices.Clone(changes), idx, idx+1)
	a.SummaryStateChanges.Set(next)
	if a.SelectedCharID.Peek() == target.ID {
		a.selectCharacterByID(target.ID)
	}
	a.toast(fmt.Sprintf("已为「%s」追加%s状态记录", target.Name, a.chapterDisplayNum(ch.ID)))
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
	if a.syncRunning {
		return
	}
	oss := a.Cfg.Sync.OSS
	if oss.Endpoint == "" || oss.Bucket == "" || !syncpkg.ValidPrefix(oss.Prefix) || oss.AccessKeyID == "" || oss.AccessKeySecret == "" {
		a.SyncStatus.Set("云同步未配置（前往系统配置）")
		a.toast("请先在「系统配置」页面填写 OSS 参数并保存")
		return
	}
	client := syncpkg.NewS3Client(oss.Endpoint, oss.Bucket, oss.Region, oss.AccessKeyID, oss.AccessKeySecret)
	a.localWrites.Lock()
	migrationErr := a.migrateLegacyBookHistories()
	a.refreshSnapshotCount()
	a.localWrites.Unlock()
	eng := syncpkg.NewEngine(a.Cfg.WorkspaceDir, client)
	eng.Prefix = oss.Prefix
	eng.LocalMu = &a.localWrites
	a.syncRunning = true
	a.SyncStatus.Set("同步中...")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		rep, err := eng.Sync(ctx)
		a.postUI(func() {
			a.syncRunning = false
			a.Conflicts.Set(rep.Conflicts)
			changed := make(map[string]bool)
			for _, key := range rep.Downloaded {
				book, _, _ := strings.Cut(key, "/")
				changed[book] = true
			}
			for _, key := range rep.TrashedLocal {
				book, _, _ := strings.Cut(key, "/")
				changed[book] = true
			}
			for book := range changed {
				a.applyExternalChange(book)
			}
			if len(rep.Conflicts) > 0 {
				a.ConflictOpen.Set(true)
			}
			if migrationErr != nil {
				err = errors.Join(err, fmt.Errorf("旧版历史导入失败: %w", migrationErr))
			}
			if err != nil {
				a.SyncStatus.Set(fmt.Sprintf("同步有错误 (↑%d ↓%d)", len(rep.Uploaded), len(rep.Downloaded)))
				a.toast("云同步出错: " + err.Error())
			} else if len(rep.Conflicts) > 0 {
				a.SyncStatus.Set(fmt.Sprintf("⚠ %d 个冲突副本", len(rep.Conflicts)))
			} else if len(rep.Skipped) > 0 {
				a.SyncStatus.Set(fmt.Sprintf("同步完成，已跳过 %d 个非稿件对象", len(rep.Skipped)))
			} else {
				a.SyncStatus.Set(fmt.Sprintf("● 云端已同步 (↑%d ↓%d)", len(rep.Uploaded), len(rep.Downloaded)))
			}
		})
	}()
}

func (a *App) CheckForUpdates(autoDownload bool) {
	if a.UpdateBusy.Peek() {
		return
	}
	a.UpdateBusy.Set(true)
	up := updater.New(a.Cfg.Updater.GitHubRepo)
	a.UpdateStatus.Set("正在检查 GitHub Releases...")
	go func() {
		info, hasNew, err := up.Check(context.Background(), updater.CurrentVersion)
		a.postUI(func() {
			a.UpdateBusy.Set(false)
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
	if info == nil || a.UpdateBusy.Peek() {
		return
	}
	if staged := a.ReadyUpdate.Peek(); staged != nil && staged.Version == info.Version {
		a.UpdateConfirmOpen.Set(true)
		return
	}
	staging, err := updater.CacheDir()
	if err != nil {
		a.UpdateStatus.Set("无法打开本机更新缓存: " + err.Error())
		return
	}
	a.UpdateBusy.Set(true)
	up := updater.New(a.Cfg.Updater.GitHubRepo)
	a.UpdateStatus.Set("正在下载更新包 " + info.Version + "...")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute)
		defer cancel()
		staged, err := up.Download(ctx, info, staging)
		a.postUI(func() {
			a.UpdateBusy.Set(false)
			if err != nil {
				a.UpdateStatus.Set("下载失败，可重试：" + err.Error())
				return
			}
			a.ReadyUpdate.Peek().Discard()
			a.ReadyUpdate.Set(staged)
			a.UpdateStatus.Set(staged.Version + " 已下载并验证，可安装")
			a.UpdateConfirmOpen.Set(true)
		})
	}()
}

func (a *App) ConfirmUpdateInstall() {
	staged := a.ReadyUpdate.Peek()
	if staged == nil || a.UpdateBusy.Peek() || a.StartUpdateInstall == nil {
		return
	}
	if a.syncRunning {
		a.toast("请等待云同步完成后再安装更新")
		return
	}
	a.UpdateConfirmOpen.Set(false)
	a.leaveDraft("安装更新前保存", func() {
		if a.syncRunning {
			a.toast("请等待云同步完成后再安装更新")
			return
		}
		a.UpdateBusy.Set(true)
		a.UpdateStatus.Set("正在关闭 GoWrite 并安装 " + staged.Version)
		if err := a.StartUpdateInstall(staged); err != nil {
			a.UpdateBusy.Set(false)
			a.UpdateStatus.Set("无法开始安装：" + err.Error())
			a.toast(a.UpdateStatus.Peek())
		}
	})
}

func (a *App) UpdateInstallCanceled() {
	a.UpdateBusy.Set(false)
	a.UpdateStatus.Set("安装已延后，可在系统配置中继续")
}

func (a *App) postUI(fn func()) {
	if uiCtx := a.uiCtx.Load(); uiCtx != nil {
		uiCtx.Post(fn)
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
	a.leaveDraft("新建章节前自动保存", a.addNewChapter)
}

func (a *App) addNewChapter() {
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
		a.selectChapter(ch.ID, false)
		a.ActiveView.Set(ViewEditor)
	}
}

func (a *App) CreateNewBook() {
	a.leaveDraft("新建小说前自动保存", a.createNewBook)
}

func (a *App) createNewBook() {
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
	if dirName == a.CurrentBookDir.Peek() && a.Dirty.Peek() {
		a.leaveDraft("归档前自动保存", func() { a.ArchiveBookByDir(dirName) })
		return
	}
	a.localWrites.Lock()
	defer a.localWrites.Unlock()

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
	if dirName == a.CurrentBookDir.Peek() && a.Dirty.Peek() {
		a.leaveDraft("删除前自动保存", func() { a.DeleteBookPermanently(dirName) })
		return
	}
	a.localWrites.Lock()
	defer a.localWrites.Unlock()

	if dirName == "" {
		return
	}
	if err := a.Repo.DeleteBook(dirName); err != nil {
		a.toast("删除小说失败: " + err.Error())
		return
	}
	var cleanupErr error
	if a.Index != nil {
		cleanupErr = a.Index.DeleteBook(dirName)
	}
	cleanupErr = errors.Join(cleanupErr, a.Snaps.DeleteBook(dirName), a.AICache.DeleteBook(dirName))
	a.afterBookRemoved(dirName)
	a.DeleteBookOpen.Set(false)
	if cleanupErr != nil {
		a.toast("小说已删除，索引或历史清理失败: " + cleanupErr.Error())
		return
	}
	a.toast("已删除本地小说、索引与关联历史")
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
	if a.Dirty.Peek() || a.syncRunning {
		return errors.New("请先处理当前草稿或等待云同步完成")
	}
	if err := config.ValidateWorkspace(newDir, a.CfgPath); err != nil {
		return err
	}
	repo := store.NewFSRepo(newDir)
	if err := repo.EnsureBootstrap(); err != nil {
		return err
	}
	idx, err := store.OpenSQLiteIndex(filepath.Join(newDir, ".cache", "index.db"))
	if err != nil {
		return err
	}
	books, err := repo.ListBooks()
	if err != nil {
		_ = idx.Close()
		return err
	}
	var first *loadedBook
	if len(books) > 0 {
		first, err = readBook(repo, books[0].DirName)
		if err != nil {
			_ = idx.Close()
			return err
		}
	}
	if a.Watcher != nil {
		_ = a.Watcher.Close()
		a.Watcher = nil
	}
	if a.Index != nil {
		_ = a.Index.Close()
	}
	a.Cfg.WorkspaceDir = newDir
	a.Repo, a.Index = repo, idx
	a.Snaps.WorkspaceDir = newDir
	a.AICache.WorkspaceDir = newDir
	a.wsMu.Lock()
	a.wsRoot = newDir
	a.wsMu.Unlock()
	a.Books.Set(books)
	if err := a.migrateLegacyBookHistories(); err != nil {
		a.toast("无法导入旧版历史副本: " + err.Error())
	}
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

	if first != nil {
		a.showBook(first)
	} else {
		a.clearBookState()
	}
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
	if newWS != "" && newWS != a.Cfg.WorkspaceDir {
		if a.syncRunning {
			a.toast("请等待当前工作区同步完成")
			return
		}
		if a.Dirty.Peek() {
			a.leaveDraft("切换工作区前自动保存", a.SaveAppConfig)
			return
		}
		if err := a.OpenWorkspace(newWS); err != nil {
			a.toast("切换工作区失败: " + err.Error())
			return
		}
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
	a.Cfg.Sync.OSS.Prefix = strings.TrimSpace(a.SettingOSSPrefix.Peek())
	a.Cfg.Sync.OSS.Region = strings.TrimSpace(a.SettingOSSRegion.Peek())
	a.Cfg.Sync.OSS.AccessKeyID = strings.TrimSpace(a.SettingOSSAK.Peek())
	a.Cfg.Sync.OSS.AccessKeySecret = strings.TrimSpace(a.SettingOSSSK.Peek())

	a.Cfg.Updater.GitHubRepo = strings.TrimSpace(a.SettingUpdateRepo.Peek())
	a.Cfg.Updater.AutoCheckOnStartup = a.SettingAutoUpdate.Peek()
	a.Cfg.SidebarWidth = a.SidebarWidth.Peek()
	a.Cfg.InspectorWidth = a.InspectorWidth.Peek()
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
	a.localWrites.Lock()
	defer a.localWrites.Unlock()
	book := a.currentBook()
	ch := a.currentChapter()
	if book == nil || ch == nil {
		return
	}
	content, err := a.Snaps.Restore(book.DirName, ch.FileName, snapID, a.Bridge.Markdown())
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

	if a.Win == nil || a.uiCtx.Load() == nil {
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

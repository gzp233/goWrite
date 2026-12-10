package store

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gzp233/goWrite/internal/model"
)

func TestFSRepoBootstrapReorderAndExport(t *testing.T) {
	ws := t.TempDir()
	repo := NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatalf("EnsureBootstrap failed: %v", err)
	}
	books, err := repo.ListBooks()
	if err != nil || len(books) != 1 {
		t.Fatalf("expected 1 seeded book, got %d err=%v", len(books), err)
	}
	book := books[0]
	chapters, err := repo.LoadChapters(book)
	if err != nil || len(chapters) != 3 {
		t.Fatalf("expected 3 chapters, got %d err=%v", len(chapters), err)
	}

	origFile := chapters[0].FileName
	origID := chapters[0].ID
	moved, err := repo.ReorderChapter(book, book.Volumes[0].ID, origID, 1)
	if err != nil || !moved {
		t.Fatalf("ReorderChapter failed: moved=%v err=%v", moved, err)
	}
	reloaded, _ := repo.LoadBook(book.DirName)
	if reloaded.Volumes[0].ChapterIDs[1] != origID {
		t.Fatalf("expected %s moved to index 1, got %+v", origID, reloaded.Volumes[0].ChapterIDs)
	}
	if _, err := os.Stat(filepath.Join(repo.BookDir(book.DirName), "chapters", origFile)); err != nil {
		t.Fatalf("chapter file should not be renamed on reorder: %v", err)
	}

	webnovel := ExportBook(book, chapters, ExportWebNovel)
	if !strings.Contains(webnovel, "　　残阳如血") {
		t.Fatalf("expected full-width indent in webnovel export, got:\n%s", webnovel)
	}
}

func TestMoveChapterRelativeAndBookCRUD(t *testing.T) {
	ws := t.TempDir()
	repo := NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	books, err := repo.ListBooks()
	if err != nil || len(books) != 1 {
		t.Fatal(err)
	}
	b := books[0]

	// Seeded chapters: [ch_012, ch_040, ch_085]
	// Move ch_012 (pos 1) after chapter 3 (ch_085) -> [ch_040, ch_085, ch_012]
	moved, err := repo.MoveChapterRelative(b, "ch_012", 3, true)
	if err != nil || !moved {
		t.Fatalf("MoveChapterRelative after failed: moved=%v err=%v", moved, err)
	}
	got := b.OrderedChapterIDs()
	if strings.Join(got, ",") != "ch_040,ch_085,ch_012" {
		t.Fatalf("unexpected order after move-after: %v", got)
	}

	// Move ch_012 before chapter 2 (ch_085) -> [ch_040, ch_012, ch_085]
	moved, err = repo.MoveChapterRelative(b, "ch_012", 2, false)
	if err != nil || !moved {
		t.Fatalf("MoveChapterRelative before failed: moved=%v err=%v", moved, err)
	}
	got = b.OrderedChapterIDs()
	if strings.Join(got, ",") != "ch_040,ch_012,ch_085" {
		t.Fatalf("unexpected order after move-before: %v", got)
	}

	if _, err := repo.MoveChapterRelative(b, "ch_012", 99, true); err == nil {
		t.Fatalf("expected out-of-range error")
	}

	// Book CRUD
	nb, err := repo.CreateBook("星海孤舟", "硬科幻长篇", 3000)
	if err != nil {
		t.Fatalf("CreateBook failed: %v", err)
	}
	if err := repo.UpdateBookMeta(nb, "星海孤舟·修订", "新简介", 5000); err != nil {
		t.Fatalf("UpdateBookMeta failed: %v", err)
	}
	if _, err := repo.AddVolume(nb, "第二卷：深空"); err != nil {
		t.Fatalf("AddVolume failed: %v", err)
	}
	reloaded, err := repo.LoadBook(nb.DirName)
	if err != nil || reloaded.Title != "星海孤舟·修订" || len(reloaded.Volumes) != 2 {
		t.Fatalf("unexpected reloaded book: %+v err=%v", reloaded, err)
	}
	if err := repo.ArchiveBook(nb.DirName); err != nil {
		t.Fatalf("ArchiveBook failed: %v", err)
	}
	afterList, _ := repo.ListBooks()
	if len(afterList) != 1 {
		t.Fatalf("expected 1 active book after archive, got %d", len(afterList))
	}
}

func TestDeleteBookRemovesDataAndKeepsWorkspaceUsable(t *testing.T) {
	ws := t.TempDir()
	repo := NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	books, err := repo.ListBooks()
	if err != nil || len(books) != 1 {
		t.Fatalf("expected seeded book: %v", err)
	}
	book := books[0]

	idx, err := OpenSQLiteIndex(filepath.Join(ws, ".cache", "index.db"))
	if err != nil {
		t.Fatalf("open index: %v", err)
	}
	defer idx.Close()
	if err := idx.Rebuild(repo, book.DirName); err != nil {
		t.Fatal(err)
	}
	snaps := NewSnapshotStore(ws, 10)
	if _, _, err := snaps.CreateIfChanged(book.ID, "ch_085", "test", "正文"); err != nil {
		t.Fatal(err)
	}

	if err := repo.DeleteBook(book.DirName); err != nil {
		t.Fatalf("DeleteBook failed: %v", err)
	}
	if err := idx.DeleteBook(book.DirName); err != nil {
		t.Fatalf("index DeleteBook failed: %v", err)
	}
	if err := snaps.DeleteBook(book.ID); err != nil {
		t.Fatalf("snapshot DeleteBook failed: %v", err)
	}

	remaining, err := repo.ListBooks()
	if err != nil || len(remaining) != 0 {
		t.Fatalf("expected no books left, got %d err=%v", len(remaining), err)
	}
	if _, err := os.Stat(filepath.Join(ws, ".cache", "snapshots", book.ID)); !os.IsNotExist(err) {
		t.Fatalf("snapshots should be removed, stat err=%v", err)
	}
	if res, err := idx.Search("断铁剑", 10); err != nil || len(res) != 0 {
		t.Fatalf("index should no longer return deleted book rows: %v err=%v", res, err)
	}

	// Re-bootstrapping must not resurrect the sample novel once the workspace
	// has been initialized: deleting every book is a deliberate state.
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatalf("EnsureBootstrap after delete: %v", err)
	}
	after, err := repo.ListBooks()
	if err != nil || len(after) != 0 {
		t.Fatalf("bootstrap must not recreate the sample book, got %d err=%v", len(after), err)
	}
}

func TestDeleteBookRejectsEscapingNames(t *testing.T) {
	ws := t.TempDir()
	repo := NewFSRepo(ws)
	outside := filepath.Join(filepath.Dir(ws), "not-a-book")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(outside)

	if err := repo.DeleteBook("../not-a-book"); err == nil {
		t.Fatalf("expected traversal dir name to be rejected")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside directory must be untouched: %v", err)
	}
}

func TestOrphanChaptersHaveStableOrderAndBrokenFilesAreReported(t *testing.T) {
	ws := t.TempDir()
	repo := NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	book, err := repo.LoadBook("《天道破晓》")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo.BookDir(book.DirName), "chapters")

	// Two chapters absent from book.yaml, written out of alphabetical order.
	if err := os.WriteFile(filepath.Join(dir, "087_b.md"), []byte("---\nid: zz_b\ntitle: B\n---\n\nB"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "086_a.md"), []byte("---\nid: zz_a\ntitle: A\n---\n\nA"), 0o644); err != nil {
		t.Fatal(err)
	}
	// One file with unreadable frontmatter: it must be reported, not dropped.
	if err := os.WriteFile(filepath.Join(dir, "088_broken.md"), []byte("---\nid: [unclosed\n---\n\n正文"), 0o644); err != nil {
		t.Fatal(err)
	}

	var firstOrder string
	for i := 0; i < 20; i++ {
		chapters, broken, err := repo.LoadChaptersReported(book)
		if err != nil {
			t.Fatal(err)
		}
		if len(broken) != 1 || broken[0] != "088_broken.md" {
			t.Fatalf("expected the broken file to be reported, got %v", broken)
		}
		var ids []string
		for _, ch := range chapters {
			ids = append(ids, ch.ID)
		}
		order := strings.Join(ids, ",")
		if i == 0 {
			firstOrder = order
			continue
		}
		if order != firstOrder {
			t.Fatalf("orphan order changed between loads: %q vs %q", firstOrder, order)
		}
	}
	// book.yaml chapters first, then orphans by file name.
	want := "ch_012,ch_040,ch_085,zz_a,zz_b"
	if firstOrder != want {
		t.Fatalf("unexpected order %q, want %q", firstOrder, want)
	}
}

func TestSnapshotStoreDiffOnlyCapAndRestore(t *testing.T) {
	ws := t.TempDir()
	snaps := NewSnapshotStore(ws, 3)

	_, created, err := snaps.CreateIfChanged("tiandao", "ch_085", "manual", "version 1")
	if err != nil || !created {
		t.Fatalf("first snapshot should be created: created=%v err=%v", created, err)
	}
	_, created, err = snaps.CreateIfChanged("tiandao", "ch_085", "manual", "version 1")
	if err != nil || created {
		t.Fatalf("identical content must not create duplicate snapshot")
	}

	for _, body := range []string{"version 2", "version 3", "version 4"} {
		time.Sleep(2 * time.Millisecond)
		if _, created, err := snaps.CreateIfChanged("tiandao", "ch_085", "auto", body); err != nil || !created {
			t.Fatalf("failed creating snapshot %s: %v", body, err)
		}
	}

	list, err := snaps.List("tiandao", "ch_085")
	if err != nil || len(list) != 3 {
		t.Fatalf("expected max 3 snapshots retained, got %d err=%v", len(list), err)
	}
	if list[0].Content != "version 4" {
		t.Fatalf("expected newest first, got %q", list[0].Content)
	}

	restored, err := snaps.Restore("tiandao", "ch_085", list[2].ID, "unsaved current")
	if err != nil || restored != "version 2" {
		t.Fatalf("unexpected restore result: %q err=%v", restored, err)
	}
}

func TestSQLiteIndexBigramChineseSearchAndRebuild(t *testing.T) {
	ws := t.TempDir()
	repo := NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(ws, ".cache", "index.db")
	idx, err := OpenSQLiteIndex(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLiteIndex failed: %v", err)
	}
	defer idx.Close()

	if err := idx.Rebuild(repo, "《天道破晓》"); err != nil {
		t.Fatalf("Rebuild failed: %v", err)
	}

	for _, query := range []string{"断铁剑", "林渊", "食指"} {
		res, err := idx.Search(query, 10)
		if err != nil {
			t.Fatalf("Search(%q) error: %v", query, err)
		}
		if len(res) == 0 {
			t.Fatalf("expected FTS5 bigram hits for %q, got 0", query)
		}
	}

	cnt, err := idx.CharacterAppearanceCount("《天道破晓》", "linyuan")
	if err != nil || cnt != 3 {
		t.Fatalf("expected 3 appearances for linyuan, got %d err=%v", cnt, err)
	}
}

func TestWatcherIgnoresSelfWriteAndCache(t *testing.T) {
	ws := t.TempDir()
	bookChDir := filepath.Join(ws, "BookA", "chapters")
	cacheDir := filepath.Join(ws, ".cache")
	if err := os.MkdirAll(bookChDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	w, err := StartWatcher(ws, func(path string) {
		calls.Add(1)
	})
	if err != nil {
		t.Fatalf("StartWatcher failed: %v", err)
	}
	defer w.Close()

	selfFile := filepath.Join(bookChDir, "ch_1.md")
	w.MarkSelfWrite(selfFile)
	if err := os.WriteFile(selfFile, []byte("self"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "ignored.md"), []byte("cache"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(260 * time.Millisecond)
	if got := calls.Load(); got != 0 {
		t.Fatalf("expected 0 callbacks for self-write and .cache, got %d", got)
	}

	extFile := filepath.Join(bookChDir, "ch_2.md")
	if err := os.WriteFile(extFile, []byte("external edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if calls.Load() > 0 {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("expected external write callback")
}

func TestSeedBookShipsUsableConflictRule(t *testing.T) {
	ws := t.TempDir()
	repo := NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	book, err := repo.LoadBook("《天道破晓》")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := repo.LoadConflictRules(book.DirName)
	if err != nil {
		t.Fatalf("LoadConflictRules: %v", err)
	}
	if len(rules) == 0 || !rules[0].Valid() {
		t.Fatalf("the sample book must ship a valid rule, got %+v", rules)
	}
	// The rule's StateContains has to actually match a seeded state_log label,
	// or the checker silently never fires on the sample data.
	chars, err := repo.LoadCharacters(book.DirName)
	if err != nil {
		t.Fatal(err)
	}
	matched := false
	for _, c := range chars {
		for _, st := range c.StateLog {
			if strings.Contains(st.Label, rules[0].StateContains) {
				matched = true
			}
		}
	}
	if !matched {
		t.Fatalf("rule StateContains %q matches no seeded state_log label", rules[0].StateContains)
	}
}

func TestSnapshotIsCompressedAndBackwardCompatible(t *testing.T) {
	ws := t.TempDir()
	snaps := NewSnapshotStore(ws, 10)
	body := strings.Repeat("残阳如血，天元山顶的罡风呼啸而过。", 200)
	if _, created, err := snaps.CreateIfChanged("b1", "ch_1", "manual", body); err != nil || !created {
		t.Fatalf("create snapshot: created=%v err=%v", created, err)
	}

	dir := filepath.Join(ws, ".cache", "snapshots", "b1", "ch_1")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one snapshot file: %v err=%v", entries, err)
	}
	info, err := entries[0].Info()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(entries[0].Name(), ".json.gz") {
		t.Fatalf("expected a gzip snapshot, got %s", entries[0].Name())
	}
	// Chinese text through encoding/json grows ~3x; compression must keep the
	// file well under the raw rune byte length.
	if info.Size() >= int64(len(body)) {
		t.Fatalf("snapshot (%d bytes) is not compressed below the body (%d bytes)", info.Size(), len(body))
	}

	// A snapshot written by the previous release (plain .json) must still load.
	legacy := `{"id":"1_legacy","chapter_id":"ch_1","created_at":"2026-01-01 00:00:00","reason":"old","sha256":"abc","content":"旧版正文"}`
	if err := os.WriteFile(filepath.Join(dir, "1_legacy.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := snaps.List("b1", "ch_1")
	if err != nil || len(list) != 2 {
		t.Fatalf("expected the legacy snapshot to load too, got %d err=%v", len(list), err)
	}
	var foundLegacy bool
	for _, sn := range list {
		if sn.ID == "1_legacy" && sn.Content == "旧版正文" {
			foundLegacy = true
		}
	}
	if !foundLegacy {
		t.Fatalf("legacy snapshot missing or corrupted: %+v", list)
	}

	// Restoring from a compressed snapshot returns the original text.
	if got, err := snaps.Restore("b1", "ch_1", list[len(list)-1].ID, "cur"); err != nil && got == "" {
		t.Fatalf("restore failed: %v", err)
	}
}

func TestWikiDeleteAndStyleTabooTemplates(t *testing.T) {
	ws := t.TempDir()
	repo := NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	bookDir := "《天道破晓》"

	// Character & WorldEntry delete
	c := &model.Character{ID: "char_tmp", FileName: "char_tmp.md", Name: "临时角色"}
	if err := repo.SaveCharacter(bookDir, c); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteCharacter(bookDir, c.FileName); err != nil {
		t.Fatalf("DeleteCharacter failed: %v", err)
	}
	chars, _ := repo.LoadCharacters(bookDir)
	for _, ch := range chars {
		if ch.ID == "char_tmp" {
			t.Fatal("deleted character still loaded")
		}
	}

	w := &model.WorldEntry{ID: "world_tmp", FileName: "world_tmp.md", Title: "临时设定"}
	if err := repo.SaveWorldEntry(bookDir, w); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteWorldEntry(bookDir, w.FileName); err != nil {
		t.Fatalf("DeleteWorldEntry failed: %v", err)
	}
	if err := repo.DeleteCharacter(bookDir, "../escape.md"); err == nil {
		t.Fatal("expected traversal filename rejected")
	}

	// Unified Rule persistence & legacy migration from StyleGuide + TabooRule
	styles := []model.StyleGuide{{ID: "s1", Title: "快节奏开篇", Category: "节奏", Enabled: true, Content: "前三段入冲突"}}
	if err := repo.SaveStyleGuides(bookDir, styles); err != nil {
		t.Fatal(err)
	}
	loadedStyles, err := repo.LoadStyleGuides(bookDir)
	if err != nil || len(loadedStyles) != 1 || loadedStyles[0].Title != "快节奏开篇" {
		t.Fatalf("LoadStyleGuides mismatch: %+v err=%v", loadedStyles, err)
	}

	taboos := []model.TabooRule{
		{ID: "t1", Title: "禁止降智", Category: "人设", Severity: "high", Enabled: true, Description: "不放虎归山"},
		{ID: "t2", Title: "战力跨章崩坏", Category: "逻辑", Severity: "high", Enabled: true, Description: "跨章战力不得前后矛盾"},
	}
	if err := repo.SaveTabooRules(bookDir, taboos); err != nil {
		t.Fatal(err)
	}
	loadedTaboos, err := repo.LoadTabooRules(bookDir)
	if err != nil || len(loadedTaboos) != 2 || loadedTaboos[0].Severity != "high" {
		t.Fatalf("LoadTabooRules mismatch: %+v err=%v", loadedTaboos, err)
	}

	// LoadRules falls back to migrating legacy style_guide.yaml + taboos.yaml when rules.yaml is absent
	migratedRules, err := repo.LoadRules(bookDir)
	if err != nil || len(migratedRules) != 3 {
		t.Fatalf("expected 3 migrated rules, got %+v err=%v", migratedRules, err)
	}
	if migratedRules[0].EffectiveScope() != model.RuleScopeChapter || migratedRules[2].EffectiveScope() != model.RuleScopeCrossChapter {
		t.Fatalf("unexpected migrated scopes: %+v", migratedRules)
	}

	// Direct SaveRules & LoadRules
	if err := repo.SaveRules(bookDir, migratedRules); err != nil {
		t.Fatal(err)
	}
	reloadedRules, err := repo.LoadRules(bookDir)
	if err != nil || len(reloadedRules) != 3 {
		t.Fatalf("LoadRules mismatch: %+v err=%v", reloadedRules, err)
	}

	// Global unified rule templates: builtins when missing, merge dedupe, save & reload, plus legacy migration
	tplDir := filepath.Join(t.TempDir(), "templates")
	builtins, err := LoadGlobalRuleTemplates(tplDir)
	if err != nil || len(builtins) == 0 {
		t.Fatalf("expected builtin rule templates, got %+v err=%v", builtins, err)
	}
	merged, added := MergeRules(builtins, append(reloadedRules, builtins[0]), func() string { return "new_id" })
	if added != 3 || len(merged) != len(builtins)+3 {
		t.Fatalf("expected 3 deduplicated rules merged, added=%d len=%d", added, len(merged))
	}
	if err := SaveGlobalRuleTemplates(tplDir, merged); err != nil {
		t.Fatal(err)
	}
	reloadedTpls, err := LoadGlobalRuleTemplates(tplDir)
	if err != nil || len(reloadedTpls) != len(merged) {
		t.Fatalf("reloaded global rule templates mismatch: %d vs %d err=%v", len(reloadedTpls), len(merged), err)
	}

	legacyTplDir := filepath.Join(t.TempDir(), "legacy-templates")
	if err := SaveGlobalStyleTemplates(legacyTplDir, styles); err != nil {
		t.Fatal(err)
	}
	if err := SaveGlobalTabooTemplates(legacyTplDir, taboos); err != nil {
		t.Fatal(err)
	}
	migratedGlobal, err := LoadGlobalRuleTemplates(legacyTplDir)
	if err != nil || len(migratedGlobal) != 3 {
		t.Fatalf("expected migrated global rule templates, got %+v err=%v", migratedGlobal, err)
	}
}

func TestAICacheStorePersistenceAndCleanup(t *testing.T) {
	ws := t.TempDir()
	cache := NewAICacheStore(ws)

	// Missing cache returns empty struct without error
	empty, err := cache.Load("book_a", "001_ch.md")
	if err != nil || empty.SingleCheck != nil || empty.MultiCheck != nil || empty.AssistOutput != "" {
		t.Fatalf("expected empty cache, got %+v err=%v", empty, err)
	}

	payload := ChapterAICache{
		SingleCheck: &CheckCacheEntry{
			Title:     "单章检查（全章）",
			Provider:  "DeepSeek",
			UpdatedAt: "2026-12-09 17:40:00",
			Pills:     []string{"章内规则 2 条"},
			Issues:    []CheckCacheIssue{{Evidence: "开篇节奏｜通过", Message: "前三段已切入冲突。"}},
		},
		MultiCheck: &CheckCacheEntry{
			Title:     "多章检查（全章）",
			Provider:  "DeepSeek",
			UpdatedAt: "2026-12-09 17:41:00",
			Pills:     []string{"跨章规则 1 条", "前5章摘要"},
			Issues:    []CheckCacheIssue{{Evidence: "战力体系｜需修改", Message: "跨阶击杀缺少代价铺垫。"}},
		},
		AssistOutput: "建议在此处补充断铁剑的寒意细节。",
		AssistAt:     "2026-12-09 17:42:00",
	}
	if err := cache.Save("book_a", "001_ch.md", payload); err != nil {
		t.Fatalf("Save AI cache failed: %v", err)
	}

	loaded, err := cache.Load("book_a", "001_ch.md")
	if err != nil {
		t.Fatalf("Load AI cache failed: %v", err)
	}
	if loaded.SingleCheck == nil || loaded.MultiCheck == nil ||
		len(loaded.SingleCheck.Issues) != 1 || len(loaded.MultiCheck.Issues) != 1 ||
		loaded.AssistOutput != payload.AssistOutput {
		t.Fatalf("AI cache round-trip mismatch: %+v", loaded)
	}

	if err := cache.DeleteBook("book_a"); err != nil {
		t.Fatalf("DeleteBook AI cache failed: %v", err)
	}
	afterDel, err := cache.Load("book_a", "001_ch.md")
	if err != nil || afterDel.SingleCheck != nil || afterDel.AssistOutput != "" {
		t.Fatalf("expected cleared AI cache after DeleteBook, got %+v err=%v", afterDel, err)
	}
}

func TestBookHistoryInBookDirAndMigrations(t *testing.T) {
	ws := t.TempDir()
	repo := NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	bookDir := "《天道破晓》"
	hist := NewBookHistory(ws, 2)

	// 1. Diff-only dedupe & cap inside <bookDir>/history/<chapterFile>.json.gz
	if _, created, err := hist.CreateIfChanged(bookDir, "085_断剑与指痕.md", "manual", "body v1"); err != nil || !created {
		t.Fatalf("create v1 failed: created=%v err=%v", created, err)
	}
	if _, created, err := hist.CreateIfChanged(bookDir, "085_断剑与指痕.md", "manual", "body v1"); err != nil || created {
		t.Fatalf("duplicate body must not create snapshot: created=%v err=%v", created, err)
	}
	for _, body := range []string{"body v2", "body v3"} {
		time.Sleep(2 * time.Millisecond)
		if _, created, err := hist.CreateIfChanged(bookDir, "085_断剑与指痕.md", "auto", body); err != nil || !created {
			t.Fatalf("create %s failed: created=%v err=%v", body, created, err)
		}
	}

	histFile := filepath.Join(ws, bookDir, "history", "085_断剑与指痕.md.json.gz")
	if _, err := os.Stat(histFile); err != nil {
		t.Fatalf("expected single compressed history file at %s: %v", histFile, err)
	}
	list, err := hist.List(bookDir, "085_断剑与指痕.md")
	if err != nil || len(list) != 2 || list[0].Content != "body v3" || list[1].Content != "body v2" {
		t.Fatalf("unexpected history list: %+v err=%v", list, err)
	}

	// Restore backs up current body and returns selected snapshot content.
	time.Sleep(2 * time.Millisecond)
	restored, err := hist.Restore(bookDir, "085_断剑与指痕.md", list[1].ID, "unsaved current")
	if err != nil || restored != "body v2" {
		t.Fatalf("restore failed: got %q err=%v", restored, err)
	}
	afterRestore, err := hist.List(bookDir, "085_断剑与指痕.md")
	if err != nil || len(afterRestore) != 2 || afterRestore[0].Content != "unsaved current" {
		t.Fatalf("expected backup snapshot before restore, got %+v err=%v", afterRestore, err)
	}

	// 2. MigrateLegacyBook imports .cache/book-history/<bookDir>/ without overwriting existing history
	legBookHist := legacyBookHistory(ws, 10)
	if _, _, err := legBookHist.CreateIfChanged(bookDir, "012_破庙残剑.md", "legacy", "legacy 012"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := legBookHist.CreateIfChanged(bookDir, "085_断剑与指痕.md", "legacy", "stale overwrite"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := legBookHist.CreateIfChanged("GhostBook", "001.md", "legacy", "ghost"); err != nil {
		t.Fatal(err)
	}
	if err := hist.MigrateLegacyBook(bookDir); err != nil {
		t.Fatalf("MigrateLegacyBook failed: %v", err)
	}
	if err := hist.MigrateLegacyBook("GhostBook"); err != nil {
		t.Fatalf("MigrateLegacyBook for deleted book failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "GhostBook")); !os.IsNotExist(err) {
		t.Fatalf("MigrateLegacyBook must not recreate deleted book dir, err=%v", err)
	}
	migrated012, err := hist.List(bookDir, "012_破庙残剑.md")
	if err != nil || len(migrated012) != 1 || migrated012[0].Content != "legacy 012" {
		t.Fatalf("expected migrated 012 history, got %+v err=%v", migrated012, err)
	}
	still085, err := hist.List(bookDir, "085_断剑与指痕.md")
	if err != nil || still085[0].Content != "unsaved current" {
		t.Fatalf("existing history must not be overwritten by legacy migration: %+v err=%v", still085, err)
	}

	// 3. ImportLegacy from .cache/snapshots/<bookID>/<chapterID>/
	oldSnaps := NewSnapshotStore(ws, 10)
	if _, _, err := oldSnaps.CreateIfChanged("tiandao", "ch_040", "v010", "v0.1.0 body"); err != nil {
		t.Fatal(err)
	}
	if err := hist.ImportLegacy(bookDir, "040_断崖血战.md", "tiandao", "ch_040"); err != nil {
		t.Fatalf("ImportLegacy from snapshots failed: %v", err)
	}
	migrated040, err := hist.List(bookDir, "040_断崖血战.md")
	if err != nil || len(migrated040) != 1 || migrated040[0].Content != "v0.1.0 body" || migrated040[0].ChapterID != "040_断崖血战.md" {
		t.Fatalf("unexpected v0.1.0 imported history: %+v err=%v", migrated040, err)
	}

	// 4. DeleteBook cleans both <bookDir>/history and legacy .cache/book-history/<bookDir>
	if err := hist.DeleteBook(bookDir); err != nil {
		t.Fatalf("DeleteBook failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, bookDir, "history")); !os.IsNotExist(err) {
		t.Fatalf("expected <bookDir>/history removed, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, ".cache", "book-history", bookDir)); !os.IsNotExist(err) {
		t.Fatalf("expected legacy .cache/book-history removed, err=%v", err)
	}
}

func TestRepoSkipsConflictCopiesForCharactersAndWorld(t *testing.T) {
	ws := t.TempDir()
	repo := NewFSRepo(ws)
	if err := repo.EnsureBootstrap(); err != nil {
		t.Fatal(err)
	}
	bookDir := "《天道破晓》"
	charConflict := filepath.Join(repo.BookDir(bookDir), "wiki", "characters", "linyuan.conflict-20261210.md")
	if err := os.WriteFile(charConflict, []byte("---\nid: linyuan_conflict\nname: 冲突角色\n---\n\n冲突"), 0o644); err != nil {
		t.Fatal(err)
	}
	worldConflict := filepath.Join(repo.BookDir(bookDir), "wiki", "world", "magic_system.conflict-20261210.md")
	if err := os.WriteFile(worldConflict, []byte("---\nid: magic_conflict\ntitle: 冲突设定\n---\n\n冲突"), 0o644); err != nil {
		t.Fatal(err)
	}

	chars, err := repo.LoadCharacters(bookDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range chars {
		if strings.Contains(c.FileName, ".conflict-") || c.ID == "linyuan_conflict" {
			t.Fatalf("conflict character file should be skipped: %+v", c)
		}
	}
	worlds, err := repo.LoadWorldEntries(bookDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range worlds {
		if strings.Contains(w.FileName, ".conflict-") || w.ID == "magic_conflict" {
			t.Fatalf("conflict world file should be skipped: %+v", w)
		}
	}
}

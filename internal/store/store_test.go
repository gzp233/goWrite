package store

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

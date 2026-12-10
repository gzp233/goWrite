package store

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gzp233/goWrite/internal/model"
)

const maxSnapshotBytes = 64 << 20

type SnapshotStore struct {
	WorkspaceDir string
	MaxSnapshots int
	directory    string
	inBookDir    bool
}

func NewSnapshotStore(workspaceDir string, maxSnapshots int) *SnapshotStore {
	return newSnapshotStore(workspaceDir, maxSnapshots, "snapshots", false)
}

func NewBookHistory(workspaceDir string, maxSnapshots int) *SnapshotStore {
	return newSnapshotStore(workspaceDir, maxSnapshots, "history", true)
}

func legacyBookHistory(workspaceDir string, maxSnapshots int) *SnapshotStore {
	return newSnapshotStore(workspaceDir, maxSnapshots, "book-history", false)
}

func newSnapshotStore(workspaceDir string, maxSnapshots int, directory string, inBookDir bool) *SnapshotStore {
	if maxSnapshots <= 0 {
		maxSnapshots = 10
	}
	return &SnapshotStore{WorkspaceDir: workspaceDir, MaxSnapshots: maxSnapshots, directory: directory, inBookDir: inBookDir}
}

// openDir rejects directory aliases so histories for different books cannot
// share a directory through a symbolic link.
func openDir(root *os.Root, name string, create bool) (*os.Root, error) {
	return openDirPerm(root, name, create, 0o700)
}

func openDirPerm(root *os.Root, name string, create bool, perm os.FileMode) (*os.Root, error) {
	if create {
		if err := root.Mkdir(name, perm); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s: 历史目录无效", name)
	}
	return root.OpenRoot(name)
}

func (s *SnapshotStore) openBookHistoryDir(bookDir string, create bool) (*os.Root, error) {
	if !ValidComponent(bookDir) {
		return nil, fmt.Errorf("非法的小说历史目录：%q", bookDir)
	}
	workspace, err := os.OpenRoot(s.WorkspaceDir)
	if err != nil {
		return nil, err
	}
	defer workspace.Close()
	book, err := openDirPerm(workspace, bookDir, create, 0o755)
	if err != nil {
		return nil, err
	}
	defer book.Close()
	return openDirPerm(book, s.directory, create, 0o755)
}

func chapterHistoryFile(chapterFile string) (string, error) {
	if !ValidComponent(chapterFile) {
		return "", fmt.Errorf("非法的章节历史文件名：%q", chapterFile)
	}
	return chapterFile + ".json.gz", nil
}

func readChapterHistory(root *os.Root, name string) ([]model.Snapshot, error) {
	raw, err := ReadRootRegular(root, name, maxSnapshotBytes)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	data, err := io.ReadAll(io.LimitReader(zr, maxSnapshotBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSnapshotBytes {
		return nil, errors.New("解压后的历史副本超过大小限制")
	}
	var snaps []model.Snapshot
	if err := json.Unmarshal(data, &snaps); err != nil {
		return nil, err
	}
	out := make([]model.Snapshot, 0, len(snaps))
	for _, sn := range snaps {
		if ValidComponent(sn.ID) {
			out = append(out, sn)
		}
	}
	slices.SortFunc(out, func(a, b model.Snapshot) int {
		return strings.Compare(b.ID, a.ID)
	})
	return out, nil
}

func writeChapterHistory(root *os.Root, name string, snaps []model.Snapshot, maxSnapshots int) error {
	sorted := slices.Clone(snaps)
	slices.SortFunc(sorted, func(a, b model.Snapshot) int {
		return strings.Compare(b.ID, a.ID)
	})
	keep := max(1, maxSnapshots)
	if len(sorted) > keep {
		sorted = sorted[:keep]
	}
	data, err := json.Marshal(sorted)
	if err != nil {
		return err
	}
	if len(data) > maxSnapshotBytes {
		return errors.New("历史副本超过大小限制")
	}
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	_, err = zw.Write(data)
	if err := errors.Join(err, zw.Close()); err != nil {
		return err
	}
	if compressed.Len() > maxSnapshotBytes {
		return errors.New("压缩后的历史副本超过大小限制")
	}
	return WriteRootAtomic(root, name, compressed.Bytes(), nil)
}

func (s *SnapshotStore) openBook(bookID string, create bool) (*os.Root, error) {
	if !ValidComponent(bookID) {
		return nil, fmt.Errorf("非法的小说历史目录：%q", bookID)
	}
	workspace, err := os.OpenRoot(s.WorkspaceDir)
	if err != nil {
		return nil, err
	}
	defer workspace.Close()
	cache, err := openDir(workspace, ".cache", create)
	if err != nil {
		return nil, err
	}
	defer cache.Close()
	history, err := openDir(cache, s.directory, create)
	if err != nil {
		return nil, err
	}
	defer history.Close()
	return openDir(history, bookID, create)
}

func (s *SnapshotStore) openChapter(bookID, chapterID string, create bool) (*os.Root, error) {
	if !ValidComponent(chapterID) {
		return nil, fmt.Errorf("非法的章节历史目录：%q", chapterID)
	}
	book, err := s.openBook(bookID, create)
	if err != nil {
		return nil, err
	}
	defer book.Close()
	return openDir(book, chapterID, create)
}

// CreateIfChanged writes one compressed snapshot when the body has changed.
func (s *SnapshotStore) CreateIfChanged(bookID, chapterID, reason, content string) (*model.Snapshot, bool, error) {
	hash := Revision([]byte(content))
	if s.inBookDir {
		name, err := chapterHistoryFile(chapterID)
		if err != nil {
			return nil, false, err
		}
		root, err := s.openBookHistoryDir(bookID, true)
		if err != nil {
			return nil, false, err
		}
		defer root.Close()
		existing, err := readChapterHistory(root, name)
		if err != nil {
			return nil, false, err
		}
		if len(existing) > 0 && existing[0].SHA256 == hash {
			return &existing[0], false, nil
		}
		now := time.Now()
		snap := model.Snapshot{
			ID:        fmt.Sprintf("%d_%s_%s", now.UnixNano(), hash[:8], rand.Text()),
			ChapterID: chapterID,
			CreatedAt: now.Format("2006-01-02 15:04:05"),
			Reason:    reason,
			SHA256:    hash,
			Content:   content,
		}
		updated := append([]model.Snapshot{snap}, existing...)
		if err := writeChapterHistory(root, name, updated, s.MaxSnapshots); err != nil {
			return nil, false, err
		}
		return &snap, true, nil
	}
	root, err := s.openChapter(bookID, chapterID, true)
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	existing, err := listSnapshots(root)
	if err != nil {
		return nil, false, err
	}
	if len(existing) > 0 && existing[0].snapshot.SHA256 == hash {
		return &existing[0].snapshot, false, nil
	}
	now := time.Now()
	snap := model.Snapshot{
		ID:        fmt.Sprintf("%d_%s_%s", now.UnixNano(), hash[:8], rand.Text()),
		ChapterID: chapterID,
		CreatedAt: now.Format("2006-01-02 15:04:05"),
		Reason:    reason,
		SHA256:    hash,
		Content:   content,
	}
	if err := writeSnapshot(root, snap); err != nil {
		return nil, false, err
	}

	keep := max(1, s.MaxSnapshots) - 1
	var pruneErr error
	if keep < len(existing) {
		for _, old := range existing[keep:] {
			err := root.Remove(old.file)
			if !errors.Is(err, os.ErrNotExist) {
				pruneErr = errors.Join(pruneErr, err)
			}
		}
	}
	return &snap, true, pruneErr
}

func writeSnapshot(root *os.Root, snap model.Snapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	if len(data) > maxSnapshotBytes {
		return errors.New("历史副本超过大小限制")
	}
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	_, err = zw.Write(data)
	if err := errors.Join(err, zw.Close()); err != nil {
		return err
	}
	if compressed.Len() > maxSnapshotBytes {
		return errors.New("压缩后的历史副本超过大小限制")
	}
	return WriteRootAtomic(root, snap.ID+".json.gz", compressed.Bytes(), nil)
}

type storedSnapshot struct {
	file     string
	snapshot model.Snapshot
}

func listSnapshots(root *os.Root) ([]storedSnapshot, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var out []storedSnapshot
	for _, ent := range entries {
		name := ent.Name()
		if !ent.Type().IsRegular() || !(strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".json.gz")) {
			continue
		}
		snap, err := readSnapshot(root, name)
		if err == nil && ValidComponent(snap.ID) && (name == snap.ID+".json" || name == snap.ID+".json.gz") {
			out = append(out, storedSnapshot{file: name, snapshot: snap})
		}
	}
	slices.SortFunc(out, func(a, b storedSnapshot) int {
		return strings.Compare(b.snapshot.ID, a.snapshot.ID)
	})
	return out, nil
}

func readSnapshot(root *os.Root, name string) (model.Snapshot, error) {
	var snap model.Snapshot
	raw, err := ReadRootRegular(root, name, maxSnapshotBytes)
	if err != nil {
		return snap, err
	}
	if strings.HasSuffix(name, ".gz") {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return snap, err
		}
		defer zr.Close()
		raw, err = io.ReadAll(io.LimitReader(zr, maxSnapshotBytes+1))
		if err != nil {
			return snap, err
		}
		if len(raw) > maxSnapshotBytes {
			return snap, errors.New("解压后的历史副本超过大小限制")
		}
	}
	err = json.Unmarshal(raw, &snap)
	return snap, err
}

func (s *SnapshotStore) List(bookID, chapterID string) ([]model.Snapshot, error) {
	if s.inBookDir {
		name, err := chapterHistoryFile(chapterID)
		if err != nil {
			return nil, err
		}
		root, err := s.openBookHistoryDir(bookID, false)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		defer root.Close()
		return readChapterHistory(root, name)
	}
	root, err := s.openChapter(bookID, chapterID, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := listSnapshots(root)
	if err != nil {
		return nil, err
	}
	snaps := make([]model.Snapshot, 0, len(entries))
	for _, entry := range entries {
		snaps = append(snaps, entry.snapshot)
	}
	return snaps, nil
}

// ImportLegacy copies legacy history into the current store without overwriting existing history.
func (s *SnapshotStore) ImportLegacy(book, chapter, legacyBookID, legacyChapterID string) error {
	if !ValidComponent(book) || !ValidComponent(chapter) {
		return nil
	}
	if s.inBookDir {
		name, err := chapterHistoryFile(chapter)
		if err != nil {
			return err
		}
		workspace, err := os.OpenRoot(s.WorkspaceDir)
		if err != nil {
			return err
		}
		defer workspace.Close()
		// Keep old copies on disk without importing them again after sync deletes
		// a migrated archive.
		marker := filepath.Join(".cache", "history-migrated", book, name)
		if _, err := workspace.Lstat(marker); err == nil {
			return nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}

		var snaps []model.Snapshot
		if legacySnaps, err := legacyBookHistory(s.WorkspaceDir, s.MaxSnapshots).List(book, chapter); err != nil {
			return err
		} else if len(legacySnaps) > 0 {
			snaps = legacySnaps
		} else if ValidComponent(legacyBookID) && ValidComponent(legacyChapterID) {
			oldSnaps, err := NewSnapshotStore(s.WorkspaceDir, s.MaxSnapshots).List(legacyBookID, legacyChapterID)
			if err != nil {
				return err
			}
			for _, snap := range oldSnaps {
				if snap.ChapterID != legacyChapterID {
					continue
				}
				snap.ChapterID = chapter
				snaps = append(snaps, snap)
			}
		}
		if len(snaps) == 0 {
			return nil
		}
		root, err := s.openBookHistoryDir(book, true)
		if err != nil {
			return err
		}
		defer root.Close()
		if _, err := root.Lstat(name); errors.Is(err, os.ErrNotExist) {
			if err := writeChapterHistory(root, name, snaps, s.MaxSnapshots); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		return WriteRootAtomic(workspace, marker, nil, nil)
	}
	if !ValidComponent(legacyBookID) || !ValidComponent(legacyChapterID) {
		return nil
	}
	if dest, err := s.openChapter(book, chapter, false); err == nil {
		return dest.Close()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	old := NewSnapshotStore(s.WorkspaceDir, s.MaxSnapshots)
	snaps, err := old.List(legacyBookID, legacyChapterID)
	if err != nil || len(snaps) == 0 {
		return err
	}
	root, err := s.openBook(book, true)
	if err != nil {
		return err
	}
	defer root.Close()
	staging := ".history-" + rand.Text()
	stage, err := openDir(root, staging, true)
	if err != nil {
		return err
	}
	defer root.RemoveAll(staging)
	defer stage.Close()
	for _, snap := range snaps {
		if snap.ChapterID != legacyChapterID {
			continue
		}
		snap.ChapterID = chapter
		if err := writeSnapshot(stage, snap); err != nil {
			return err
		}
	}
	if err := stage.Close(); err != nil {
		return err
	}
	if _, err := root.Lstat(chapter); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return root.Rename(staging, chapter)
}

// MigrateLegacyBook imports any legacy .cache/book-history/<bookDir>/ chapters into
// <bookDir>/history/<chapterFile>.json.gz when the book directory exists.
func (s *SnapshotStore) MigrateLegacyBook(bookDir string) error {
	if !s.inBookDir || !ValidComponent(bookDir) {
		return nil
	}
	workspace, err := os.OpenRoot(s.WorkspaceDir)
	if err != nil {
		return err
	}
	defer workspace.Close()
	info, err := workspace.Lstat(bookDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return nil
	}
	legacy := legacyBookHistory(s.WorkspaceDir, s.MaxSnapshots)
	legacyBookRoot, err := legacy.openBook(bookDir, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer legacyBookRoot.Close()
	entries, err := fs.ReadDir(legacyBookRoot.FS(), ".")
	if err != nil {
		return err
	}
	var failures []error
	for _, ent := range entries {
		if !ent.IsDir() || !ValidComponent(ent.Name()) {
			continue
		}
		if err := s.ImportLegacy(bookDir, ent.Name(), "", ""); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", ent.Name(), err))
		}
	}
	return errors.Join(failures...)
}

// MigrateLegacySnapshotIDs migrates the oldest format using stable chapter IDs.
// The caller checks that the book ID belongs to a single book in this workspace.
func (s *SnapshotStore) MigrateLegacySnapshotIDs(repo *FSRepo, book *model.Book) error {
	if !s.inBookDir || !ValidComponent(book.ID) {
		return nil
	}
	legacy, err := NewSnapshotStore(s.WorkspaceDir, s.MaxSnapshots).openBook(book.ID, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_ = legacy.Close()
	chapters, err := repo.LoadChapters(book)
	if err != nil {
		return err
	}
	var failures []error
	for _, ch := range chapters {
		if err := s.ImportLegacy(book.DirName, ch.FileName, book.ID, ch.ID); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", ch.FileName, err))
		}
	}
	return errors.Join(failures...)
}

func (s *SnapshotStore) DeleteBook(bookID string) error {
	if !ValidComponent(bookID) {
		return fmt.Errorf("非法的小说历史目录：%q", bookID)
	}
	if s.inBookDir {
		workspace, err := os.OpenRoot(s.WorkspaceDir)
		if err != nil {
			return err
		}
		var bookErr error
		if bookRoot, err := openDirPerm(workspace, bookID, false, 0o755); err == nil {
			bookErr = bookRoot.RemoveAll(s.directory)
			_ = bookRoot.Close()
		} else if !errors.Is(err, os.ErrNotExist) {
			bookErr = err
		}
		markerErr := workspace.RemoveAll(filepath.Join(".cache", "history-migrated", bookID))
		_ = workspace.Close()
		legacyErr := legacyBookHistory(s.WorkspaceDir, s.MaxSnapshots).DeleteBook(bookID)
		return errors.Join(bookErr, markerErr, legacyErr)
	}
	workspace, err := os.OpenRoot(s.WorkspaceDir)
	if err != nil {
		return err
	}
	defer workspace.Close()
	cache, err := openDir(workspace, ".cache", false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer cache.Close()
	root, err := openDir(cache, s.directory, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(filepath.Clean(bookID))
}

func (s *SnapshotStore) Restore(bookID, chapterID, snapshotID, currentContent string) (string, error) {
	all, err := s.List(bookID, chapterID)
	if err != nil {
		return "", err
	}
	for _, snapshot := range all {
		if snapshot.ID == snapshotID {
			if _, _, err := s.CreateIfChanged(bookID, chapterID, "恢复历史副本前自动备份", currentContent); err != nil {
				return "", err
			}
			return snapshot.Content, nil
		}
	}
	return "", fmt.Errorf("snapshot %s not found", snapshotID)
}

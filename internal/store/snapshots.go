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
}

func NewSnapshotStore(workspaceDir string, maxSnapshots int) *SnapshotStore {
	return newSnapshotStore(workspaceDir, maxSnapshots, "snapshots")
}

func NewBookHistory(workspaceDir string, maxSnapshots int) *SnapshotStore {
	return newSnapshotStore(workspaceDir, maxSnapshots, "book-history")
}

func newSnapshotStore(workspaceDir string, maxSnapshots int, directory string) *SnapshotStore {
	if maxSnapshots <= 0 {
		maxSnapshots = 10
	}
	return &SnapshotStore{WorkspaceDir: workspaceDir, MaxSnapshots: maxSnapshots, directory: directory}
}

// openDir rejects directory aliases so histories for different books cannot
// share a directory through a symbolic link.
func openDir(root *os.Root, name string, create bool) (*os.Root, error) {
	if create {
		if err := root.Mkdir(name, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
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
	root, err := s.openChapter(bookID, chapterID, true)
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	existing, err := listSnapshots(root)
	if err != nil {
		return nil, false, err
	}
	hash := Revision([]byte(content))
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

// ImportLegacy copies the old ID-based history into a directory keyed by the
// actual book and chapter names. The caller has checked for duplicate IDs.
func (s *SnapshotStore) ImportLegacy(book, chapter, legacyBookID, legacyChapterID string) error {
	if !ValidComponent(book) || !ValidComponent(chapter) || !ValidComponent(legacyBookID) || !ValidComponent(legacyChapterID) {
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

func (s *SnapshotStore) DeleteBook(bookID string) error {
	if !ValidComponent(bookID) {
		return fmt.Errorf("非法的小说历史目录：%q", bookID)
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

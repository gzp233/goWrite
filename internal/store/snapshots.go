package store

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gzp233/goWrite/internal/model"
)

// SnapshotStore keeps full per-chapter history copies under .cache/snapshots/.
// Each file is a gzip-compressed JSON record: the manuscript text is stored
// whole (a chain of deltas would make one damaged file lose every later
// version), but compression keeps a 10-version cap small, and Chinese text
// would otherwise grow ~3x from JSON escaping alone.
type SnapshotStore struct {
	WorkspaceDir string
	MaxSnapshots int
}

func NewSnapshotStore(workspaceDir string, maxSnapshots int) *SnapshotStore {
	if maxSnapshots <= 0 {
		maxSnapshots = 10
	}
	return &SnapshotStore{WorkspaceDir: workspaceDir, MaxSnapshots: maxSnapshots}
}

func (s *SnapshotStore) chapterDir(bookID, chapterID string) string {
	return filepath.Join(s.WorkspaceDir, ".cache", "snapshots", bookID, chapterID)
}

func sumSHA256(content string) string {
	h := sha256.Sum256([]byte(content))
	return hex.EncodeToString(h[:])
}

// CreateIfChanged saves a new snapshot only if content differs from the latest snapshot.
// Returns (snapshot, created, error).
func (s *SnapshotStore) CreateIfChanged(bookID, chapterID, reason, content string) (*model.Snapshot, bool, error) {
	existing, err := s.List(bookID, chapterID)
	if err != nil {
		return nil, false, err
	}
	hash := sumSHA256(content)
	if len(existing) > 0 && existing[0].SHA256 == hash {
		return &existing[0], false, nil
	}

	dir := s.chapterDir(bookID, chapterID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, false, err
	}

	now := time.Now()
	snap := model.Snapshot{
		ID:        fmt.Sprintf("%d_%s", now.UnixNano(), hash[:8]),
		ChapterID: chapterID,
		CreatedAt: now.Format("2006-01-02 15:04:05"),
		Reason:    reason,
		SHA256:    hash,
		Content:   content,
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return nil, false, err
	}
	path := filepath.Join(dir, snap.ID+".json.gz")
	if err := writeGzipAtomic(path, data); err != nil {
		return nil, false, err
	}

	if err := s.prune(bookID, chapterID); err != nil {
		return &snap, true, err
	}
	return &snap, true, nil
}

// writeGzipAtomic compresses data and renames it into place so a crash cannot
// leave a half-written history file.
func writeGzipAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(f)
	if _, err := zw.Write(data); err != nil {
		zw.Close()
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := zw.Close(); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// readSnapshot loads one history file, accepting both the current .json.gz
// form and the older uncompressed .json one.
func readSnapshot(path string) (model.Snapshot, error) {
	var snap model.Snapshot
	raw, err := os.ReadFile(path)
	if err != nil {
		return snap, err
	}
	if strings.HasSuffix(path, ".gz") {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return snap, err
		}
		defer zr.Close()
		raw, err = io.ReadAll(zr)
		if err != nil {
			return snap, err
		}
	}
	err = json.Unmarshal(raw, &snap)
	return snap, err
}

// List returns snapshots for a chapter sorted newest-first.
func (s *SnapshotStore) List(bookID, chapterID string) ([]model.Snapshot, error) {
	dir := s.chapterDir(bookID, chapterID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []model.Snapshot
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if !strings.HasSuffix(name, ".json") && !strings.HasSuffix(name, ".json.gz") {
			continue
		}
		snap, err := readSnapshot(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		out = append(out, snap)
	}
	slices.SortFunc(out, func(a, b model.Snapshot) int {
		return strings.Compare(b.ID, a.ID)
	})
	return out, nil
}

func (s *SnapshotStore) prune(bookID, chapterID string) error {
	all, err := s.List(bookID, chapterID)
	if err != nil || len(all) <= s.MaxSnapshots {
		return err
	}
	dir := s.chapterDir(bookID, chapterID)
	for _, old := range all[s.MaxSnapshots:] {
		_ = os.Remove(filepath.Join(dir, old.ID+".json.gz"))
		_ = os.Remove(filepath.Join(dir, old.ID+".json"))
	}
	return nil
}

// DeleteBook removes every snapshot directory that belongs to bookID.
func (s *SnapshotStore) DeleteBook(bookID string) error {
	if bookID == "" || strings.ContainsAny(bookID, `/\`) || strings.Contains(bookID, "..") {
		return fmt.Errorf("非法的书 ID：%q", bookID)
	}
	return os.RemoveAll(filepath.Join(s.WorkspaceDir, ".cache", "snapshots", bookID))
}

// Restore backs up currentContent if changed, then returns the target snapshot's content.
func (s *SnapshotStore) Restore(bookID, chapterID, snapshotID, currentContent string) (string, error) {
	all, err := s.List(bookID, chapterID)
	if err != nil {
		return "", err
	}
	var target *model.Snapshot
	for i := range all {
		if all[i].ID == snapshotID {
			target = &all[i]
			break
		}
	}
	if target == nil {
		return "", fmt.Errorf("snapshot %s not found", snapshotID)
	}
	if _, _, err := s.CreateIfChanged(bookID, chapterID, "恢复历史副本前自动备份", currentContent); err != nil {
		return "", err
	}
	return target.Content, nil
}

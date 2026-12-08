package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gzp233/goWrite/internal/model"
)

// SnapshotStore manages per-chapter diff-only history snapshots in .cache/snapshots/.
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
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return nil, false, err
	}
	path := filepath.Join(dir, snap.ID+".json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return nil, false, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return nil, false, err
	}

	if err := s.prune(bookID, chapterID); err != nil {
		return &snap, true, err
	}
	return &snap, true, nil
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
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, ent.Name()))
		if err != nil {
			continue
		}
		var snap model.Snapshot
		if err := json.Unmarshal(b, &snap); err == nil {
			out = append(out, snap)
		}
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
		_ = os.Remove(filepath.Join(dir, old.ID+".json"))
	}
	return nil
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

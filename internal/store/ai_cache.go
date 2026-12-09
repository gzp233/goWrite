package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const maxAICacheBytes = 8 << 20

// CheckCacheIssue holds one diagnostic result and suggestion for a rule/check item.
type CheckCacheIssue struct {
	Evidence string `json:"evidence"`
	Message  string `json:"message"`
}

// CheckCacheEntry stores the last single-chapter or multi-chapter check output for a chapter.
type CheckCacheEntry struct {
	Title     string            `json:"title"`
	Provider  string            `json:"provider"`
	UpdatedAt string            `json:"updated_at"`
	Pills     []string          `json:"pills,omitempty"`
	Issues    []CheckCacheIssue `json:"issues,omitempty"`
}

// ChapterAICache holds per-chapter persisted AI check results and quick-assistant output
// under <Workspace>/.cache/ai-cache/<bookDir>/<chapterFile>.json.
type ChapterAICache struct {
	SingleCheck  *CheckCacheEntry `json:"single_check,omitempty"`
	MultiCheck   *CheckCacheEntry `json:"multi_check,omitempty"`
	AssistOutput string           `json:"assist_output,omitempty"`
	AssistAt     string           `json:"assist_at,omitempty"`
}

// AICacheStore manages local-only AI inspection & assistant caches inside Workspace/.cache.
type AICacheStore struct {
	WorkspaceDir string
}

func NewAICacheStore(workspaceDir string) *AICacheStore {
	return &AICacheStore{WorkspaceDir: workspaceDir}
}

func (s *AICacheStore) openBook(bookDir string, create bool) (*os.Root, error) {
	if !ValidComponent(bookDir) {
		return nil, fmt.Errorf("非法的小说缓存目录：%q", bookDir)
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
	aiDir, err := openDir(cache, "ai-cache", create)
	if err != nil {
		return nil, err
	}
	defer aiDir.Close()
	return openDir(aiDir, bookDir, create)
}

func cacheFileName(chapterFile string) (string, error) {
	if !ValidComponent(chapterFile) {
		return "", fmt.Errorf("非法的章节缓存文件名：%q", chapterFile)
	}
	return chapterFile + ".json", nil
}

// Load reads the cached AI check results and assistant output for chapterFile.
// Missing files return an empty ChapterAICache and nil error.
func (s *AICacheStore) Load(bookDir, chapterFile string) (ChapterAICache, error) {
	var empty ChapterAICache
	if s == nil || s.WorkspaceDir == "" || bookDir == "" || chapterFile == "" {
		return empty, nil
	}
	name, err := cacheFileName(chapterFile)
	if err != nil {
		return empty, err
	}
	root, err := s.openBook(bookDir, false)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	defer root.Close()
	raw, err := ReadRootRegular(root, name, maxAICacheBytes)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	var out ChapterAICache
	if err := json.Unmarshal(raw, &out); err != nil {
		return empty, err
	}
	return out, nil
}

// Save atomically persists the chapter's AI cache.
func (s *AICacheStore) Save(bookDir, chapterFile string, cache ChapterAICache) error {
	if s == nil || s.WorkspaceDir == "" || bookDir == "" || chapterFile == "" {
		return nil
	}
	name, err := cacheFileName(chapterFile)
	if err != nil {
		return err
	}
	root, err := s.openBook(bookDir, true)
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxAICacheBytes {
		return errors.New("AI 缓存超过大小限制")
	}
	return WriteRootAtomic(root, name, data, nil)
}

// DeleteBook removes all cached AI outputs for bookDir.
func (s *AICacheStore) DeleteBook(bookDir string) error {
	if s == nil || s.WorkspaceDir == "" || bookDir == "" {
		return nil
	}
	if !ValidComponent(bookDir) {
		return fmt.Errorf("非法的小说缓存目录：%q", bookDir)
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
	aiDir, err := openDir(cache, "ai-cache", false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer aiDir.Close()
	return aiDir.RemoveAll(filepath.Clean(bookDir))
}

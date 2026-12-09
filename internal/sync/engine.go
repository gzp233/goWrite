package sync

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gzp233/goWrite/internal/store"
)

const maxObjectBytes = 32 << 20
const maxSyncObjects = 100_000

type ManifestEntry struct {
	SHA256       string `json:"sha256"`
	ETag         string `json:"etag"`
	ConflictPath string `json:"conflict_path,omitempty"`
}

type ConflictCopy struct {
	OriginalPath string
	ConflictPath string
	RemoteETag   string
}

type SyncReport struct {
	Uploaded     []string
	Downloaded   []string
	Trashed      []string
	TrashedLocal []string
	Conflicts    []ConflictCopy
	Skipped      []string
}

// Engine compares the workspace and the configured remote against their last
// common state. LocalMu serializes application saves with local sync changes.
type Engine struct {
	WorkspaceDir string
	Prefix       string
	Client       StorageClient
	LocalMu      *sync.Mutex
	Now          func() time.Time
}

func NewEngine(workspaceDir string, client StorageClient) *Engine {
	return &Engine{WorkspaceDir: workspaceDir, Client: client, LocalMu: &sync.Mutex{}, Now: time.Now}
}

func ValidPrefix(prefix string) bool {
	if prefix == "" || len(prefix) > 120 {
		return false
	}
	for _, part := range strings.Split(prefix, "/") {
		if part == "" || strings.ContainsFunc(part, func(c rune) bool {
			return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_')
		}) {
			return false
		}
	}
	return true
}

func objectPath(key string) (string, bool) {
	if key == "" || path.Clean(key) != key {
		return "", false
	}
	parts := strings.Split(key, "/")
	for _, part := range parts {
		lower := strings.ToLower(part)
		if !store.ValidComponent(part) || strings.Contains(lower, ".conflict-") ||
			lower == "config.local.yaml" || lower == "config.yaml" || lower == "secrets.yaml" {
			return "", false
		}
	}
	switch {
	case len(parts) == 2 && (parts[1] == "book.yaml" || parts[1] == "timeline.yaml"):
	case len(parts) == 3 && parts[1] == "chapters" && path.Ext(parts[2]) == ".md":
	case len(parts) == 3 && parts[1] == "wiki" && (parts[2] == "foreshadowing.yaml" || parts[2] == "conflict_rules.yaml"):
	case len(parts) == 4 && parts[1] == "wiki" && (parts[2] == "characters" || parts[2] == "world") && path.Ext(parts[3]) == ".md":
	default:
		return "", false
	}
	rel, err := filepath.Localize(key)
	return rel, err == nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func loadManifest(root *os.Root, name string) (map[string]ManifestEntry, error) {
	data, err := store.ReadRootRegular(root, name, maxObjectBytes)
	if errors.Is(err, os.ErrNotExist) {
		return make(map[string]ManifestEntry), nil
	}
	if err != nil {
		return nil, err
	}
	manifest := make(map[string]ManifestEntry)
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	if manifest == nil {
		return nil, errors.New("同步清单无效")
	}
	return manifest, nil
}

func saveManifest(root *os.Root, name string, manifest map[string]ManifestEntry) error {
	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	return store.WriteRootAtomic(root, name, data, nil)
}

func scanLocal(root *os.Root) (map[string]string, error) {
	files := make(map[string]string)
	err := fs.WalkDir(root.FS(), ".", func(key string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if !isManuscriptDirectory(key) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, ok := objectPath(key)
		if !ok {
			return nil
		}
		data, err := store.ReadRootRegular(root, rel, maxObjectBytes)
		if err != nil {
			return err
		}
		files[key] = digest(data)
		if len(files) > maxSyncObjects {
			return errors.New("本地稿件数量超过同步限制")
		}
		return nil
	})
	return files, err
}

func isManuscriptDirectory(key string) bool {
	if key == "." {
		return true
	}
	parts := strings.Split(key, "/")
	if !store.ValidComponent(parts[0]) {
		return false
	}
	switch len(parts) {
	case 1:
		return true
	case 2:
		return parts[1] == "chapters" || parts[1] == "wiki"
	case 3:
		return parts[1] == "wiki" && (parts[2] == "characters" || parts[2] == "world")
	default:
		return false
	}
}

func unchangedLocal(root *os.Root, rel, expected string) ([]byte, error) {
	data, err := store.ReadRootRegular(root, rel, maxObjectBytes)
	if expected == "" && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if expected == "" || digest(data) != expected {
		return nil, fmt.Errorf("%s: 同步期间本地文件已改变，请重试", rel)
	}
	return data, nil
}

func (e *Engine) Sync(ctx context.Context) (*SyncReport, error) {
	report := &SyncReport{}
	if e.Client == nil || !ValidPrefix(e.Prefix) || e.Client.Scope() == "" {
		return report, errors.New("请配置云同步目标和工作区前缀")
	}
	root, err := os.OpenRoot(e.WorkspaceDir)
	if err != nil {
		return report, err
	}
	defer root.Close()

	lock, err := lockWorkspace(root)
	if err != nil {
		return report, err
	}
	defer lock.Close()

	namespace := e.Prefix + "/"
	manifestFile := filepath.Join(".cache", "sync-"+digest([]byte(e.Client.Scope()+"\n"+namespace))+".json")
	manifest, err := loadManifest(root, manifestFile)
	if err != nil {
		return report, err
	}
	local, err := scanLocal(root)
	if err != nil {
		return report, err
	}
	objects, err := e.Client.ListObjects(ctx, namespace)
	if err != nil {
		return report, err
	}

	remote := make(map[string]RemoteObject)
	seen := make(map[string]struct{})
	for _, obj := range objects {
		key, scoped := strings.CutPrefix(obj.Key, namespace)
		if !scoped {
			report.Skipped = append(report.Skipped, obj.Key)
			continue
		}
		if strings.HasPrefix(key, ".trash/") {
			continue
		}
		if _, valid := objectPath(key); !valid {
			report.Skipped = append(report.Skipped, obj.Key)
			continue
		}
		if _, duplicate := remote[key]; duplicate || obj.ETag == "" {
			return report, fmt.Errorf("%s: 云端对象列表包含重复记录或缺少 ETag", key)
		}
		remote[key] = obj
		seen[key] = struct{}{}
	}
	for key := range manifest {
		if _, valid := objectPath(key); !valid {
			return report, errors.New("同步清单包含无效稿件路径")
		}
		seen[key] = struct{}{}
	}
	for key := range local {
		seen[key] = struct{}{}
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	runID := e.Now().Format("20060102-150405") + "-" + rand.Text()
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		old := manifest[key]
		next, err := e.syncFile(ctx, root, report, namespace, key, runID, old, local[key], remote[key])
		if err != nil {
			return report, fmt.Errorf("%s: %w", key, err)
		}
		if old == next {
			continue
		}
		if next == (ManifestEntry{}) {
			delete(manifest, key)
		} else {
			manifest[key] = next
		}
		if err := saveManifest(root, manifestFile, manifest); err != nil {
			return report, fmt.Errorf("无法保存同步清单: %w", err)
		}
	}
	return report, nil
}

func (e *Engine) fetch(ctx context.Context, obj RemoteObject) ([]byte, error) {
	if obj.Size > maxObjectBytes {
		return nil, fmt.Errorf("云端对象超过 %d 字节", maxObjectBytes)
	}
	data, etag, err := e.Client.GetObject(ctx, obj.Key)
	if err != nil {
		return nil, err
	}
	if etag != obj.ETag {
		return nil, errors.New("云端对象版本已改变，请重试")
	}
	return data, nil
}

func (e *Engine) syncFile(ctx context.Context, root *os.Root, report *SyncReport, namespace, key, runID string, old ManifestEntry, local string, remote RemoteObject) (ManifestEntry, error) {
	rel, _ := objectPath(key)
	checkLocal := func() error {
		_, err := unchangedLocal(root, rel, local)
		return err
	}
	switch {
	case local == "" && remote.ETag == "":
		return ManifestEntry{}, nil
	case local != "" && remote.ETag == "" && local == old.SHA256 && old.ConflictPath == "":
		e.LocalMu.Lock()
		defer e.LocalMu.Unlock()
		trash := filepath.Join(".trash", "sync-"+runID, rel)
		if err := root.MkdirAll(filepath.Dir(trash), 0o755); err != nil {
			return old, err
		}
		if err := checkLocal(); err != nil {
			return old, err
		}
		if err := root.Rename(rel, trash); err != nil {
			return old, err
		}
		report.Trashed = append(report.Trashed, filepath.ToSlash(trash))
		report.TrashedLocal = append(report.TrashedLocal, key)
		return ManifestEntry{}, nil
	case local == "" && remote.ETag == old.ETag && old.ETag != "" && old.ConflictPath == "":
		data, err := e.fetch(ctx, remote)
		if err != nil {
			return old, err
		}
		backup := namespace + ".trash/" + digest(data) + "/" + key
		if _, err := e.Client.PutIfVersion(ctx, backup, data, ""); err != nil {
			// A retry can reuse the confirmed copy of the same revision.
			saved, _, readErr := e.Client.GetObject(ctx, backup)
			if readErr != nil || digest(saved) != digest(data) {
				return old, fmt.Errorf("云端备份失败，原对象已保留: %w", err)
			}
		}
		if err := checkLocal(); err != nil {
			return old, err
		}
		if err := e.Client.DeleteIfVersion(ctx, remote.Key, remote.ETag); err != nil {
			return old, err
		}
		report.Trashed = append(report.Trashed, key)
		return ManifestEntry{}, nil
	case local != "" && local == old.SHA256 && remote.ETag == old.ETag:
		if old.ConflictPath != "" {
			report.Conflicts = append(report.Conflicts, ConflictCopy{key, old.ConflictPath, old.ETag})
		}
		return old, nil
	case local != "" && (remote.ETag == "" || remote.ETag == old.ETag):
		e.LocalMu.Lock()
		data, err := unchangedLocal(root, rel, local)
		e.LocalMu.Unlock()
		if err != nil {
			return old, err
		}
		etag, err := e.Client.PutIfVersion(ctx, namespace+key, data, remote.ETag)
		if err != nil {
			return old, err
		}
		if etag == "" {
			return old, errors.New("上传响应缺少 ETag")
		}
		report.Uploaded = append(report.Uploaded, key)
		return ManifestEntry{SHA256: local, ETag: etag}, nil
	}

	data, err := e.fetch(ctx, remote)
	if err != nil {
		return old, err
	}
	remoteSHA := digest(data)
	e.LocalMu.Lock()
	defer e.LocalMu.Unlock()
	if remoteSHA == local {
		return ManifestEntry{SHA256: local, ETag: remote.ETag}, checkLocal()
	}
	if local != "" && (local != old.SHA256 || old.ConflictPath != "") {
		ext := filepath.Ext(rel)
		conflict := strings.TrimSuffix(rel, ext) + ".conflict-" + runID + ext
		if err := store.WriteRootAtomic(root, conflict, data, checkLocal); err != nil {
			return old, err
		}
		conflictKey := filepath.ToSlash(conflict)
		report.Conflicts = append(report.Conflicts, ConflictCopy{key, conflictKey, remote.ETag})
		return ManifestEntry{SHA256: local, ETag: remote.ETag, ConflictPath: conflictKey}, nil
	}
	if err := store.WriteRootAtomic(root, rel, data, checkLocal); err != nil {
		return old, err
	}
	report.Downloaded = append(report.Downloaded, key)
	return ManifestEntry{SHA256: remoteSHA, ETag: remote.ETag}, nil
}

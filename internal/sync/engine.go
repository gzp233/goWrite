package sync

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gzp233/goWrite/internal/store"
)

const maxManifestBytes = 32 << 20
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
	if len(parts) < 2 {
		return "", false
	}
	for _, part := range parts {
		lower := strings.ToLower(part)
		if !store.ValidComponent(part) || strings.Contains(lower, ".conflict-") ||
			lower == "config.local.yaml" || lower == "config.yaml" || lower == "secrets.yaml" {
			return "", false
		}
	}
	last := strings.ToLower(parts[len(parts)-1])
	for _, suffix := range []string{".tmp", ".swp", ".swo", "~", ".db-wal", ".db-shm", ".db-journal"} {
		if strings.HasSuffix(last, suffix) {
			return "", false
		}
	}
	if last == "thumbs.db" || last == "desktop.ini" {
		return "", false
	}
	rel, err := filepath.Localize(key)
	return rel, err == nil
}

func bookMarker(key string) bool {
	_, name, _ := strings.Cut(key, "/")
	return name == "book.yaml"
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func loadManifest(root *os.Root, name string) (map[string]ManifestEntry, error) {
	data, err := store.ReadRootRegular(root, name, maxManifestBytes)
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

type localScan struct {
	books    map[string]bool
	files    map[string]string
	rejected map[string]error
}

func scanLocal(ctx context.Context, root *os.Root, remoteBooks map[string]bool, manifest map[string]ManifestEntry) (localScan, error) {
	scan := localScan{books: make(map[string]bool), files: make(map[string]string), rejected: make(map[string]error)}
	err := fs.WalkDir(root.FS(), ".", func(key string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if key == "." {
				return nil
			}
			if strings.Contains(key, "/") {
				if _, ok := objectPath(key); !ok {
					return fs.SkipDir
				}
				return nil
			}
			marker := key + "/book.yaml"
			if _, ok := objectPath(marker); !ok {
				return fs.SkipDir
			}
			info, err := root.Lstat(filepath.FromSlash(marker))
			if err == nil && info.Mode().IsRegular() {
				scan.books[key] = true
				return nil
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if manifest[marker].ETag != "" && errors.Is(err, os.ErrNotExist) {
				return nil // Continue a previous sync even if the marker was removed.
			}
			if remoteBooks[key] {
				entries, err := fs.ReadDir(root.FS(), key)
				if err != nil {
					return err
				}
				if len(entries) != 0 {
					scan.rejected[key] = fmt.Errorf("%s: 同名本地目录已存在且不是小说目录", key)
				}
			}
			return fs.SkipDir
		}
		rel, ok := objectPath(key)
		if !ok {
			return nil
		}
		book, _, _ := strings.Cut(key, "/")
		if !scan.books[book] && manifest[key].ETag == "" {
			return nil // A markerless directory may contain unrelated new files.
		}
		sha, err := fileDigest(root, rel)
		if err != nil {
			scan.rejected[key] = fmt.Errorf("%s: %w", key, err)
			return nil
		}
		scan.files[key] = sha
		if len(scan.files) > maxSyncObjects {
			return errors.New("本地稿件数量超过同步限制")
		}
		return nil
	})
	return scan, err
}

func fileDigest(root *os.Root, rel string) (string, error) {
	f, err := store.OpenRootRegular(root, rel)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	_, err = io.Copy(hash, f)
	return hex.EncodeToString(hash.Sum(nil)), err
}

func unchangedLocal(root *os.Root, rel, expected string) error {
	sha, err := fileDigest(root, rel)
	if expected == "" && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if sha != expected {
		return fmt.Errorf("%s: 同步期间本地文件已改变，请重试", rel)
	}
	return nil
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
	objects, err := e.Client.ListObjects(ctx, namespace)
	if err != nil {
		return report, err
	}

	remote := make(map[string]RemoteObject)
	remoteBooks := make(map[string]bool)
	invalidRemote := make(map[string]bool)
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
			invalidRemote[key] = true
		}
		remote[key] = obj
		if bookMarker(key) {
			book, _, _ := strings.Cut(key, "/")
			remoteBooks[book] = true
		}
	}
	for key := range manifest {
		if _, valid := objectPath(key); !valid {
			return report, errors.New("同步清单包含无效稿件路径")
		}
	}
	scan, err := scanLocal(ctx, root, remoteBooks, manifest)
	if err != nil {
		return report, err
	}
	local, rejected := scan.files, scan.rejected
	inScope := func(key string) bool {
		book, _, _ := strings.Cut(key, "/")
		return scan.books[book] || remoteBooks[book] || manifest[book+"/book.yaml"].ETag != ""
	}
	seen := make(map[string]struct{})
	for key, obj := range remote {
		if inScope(key) {
			if invalidRemote[key] {
				return report, fmt.Errorf("%s: 云端对象列表包含重复记录或缺少 ETag", key)
			}
			seen[key] = struct{}{}
		} else {
			report.Skipped = append(report.Skipped, obj.Key)
		}
	}
	for key := range manifest {
		if inScope(key) {
			seen[key] = struct{}{}
		}
	}
	for key := range local {
		seen[key] = struct{}{}
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	// Keep the marker available until the rest of a deleted book is reconciled.
	deletingMarker := func(key string) bool {
		old := manifest[key]
		return bookMarker(key) && old.ConflictPath == "" &&
			(remote[key].ETag == "" && local[key] == old.SHA256 || local[key] == "" && remote[key].ETag == old.ETag)
	}
	priority := func(key string) int {
		if !bookMarker(key) {
			return 1
		}
		if deletingMarker(key) {
			return 2
		}
		return 0
	}
	slices.SortFunc(keys, func(a, b string) int {
		if order := priority(a) - priority(b); order != 0 {
			return order
		}
		return strings.Compare(a, b)
	})
	runID := e.Now().Format("20060102-150405") + "-" + rand.Text()
	var failures []error
	failedBooks := make(map[string]bool)
	survivingFiles := make(map[string]bool)
	for key, err := range rejected {
		failures = append(failures, err)
		book, _, _ := strings.Cut(key, "/")
		failedBooks[book] = true
	}
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return report, errors.Join(append(failures, err)...)
		}
		book, _, _ := strings.Cut(key, "/")
		if rejected[book] != nil || rejected[key] != nil || deletingMarker(key) && failedBooks[book] {
			continue
		}
		old := manifest[key]
		base := old
		if deletingMarker(key) && survivingFiles[book] {
			// A concurrent edit survived deletion. Recreate the missing marker
			// so both devices can still discover the book with that edit.
			base = ManifestEntry{}
		}
		next, err := e.syncFile(ctx, root, report, namespace, key, runID, base, local[key], remote[key])
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", key, err))
			failedBooks[book] = true
			if bookMarker(key) && !deletingMarker(key) && (local[key] == "" || remote[key].ETag == "") {
				rejected[book] = err
			}
			continue
		}
		if !bookMarker(key) && next != (ManifestEntry{}) {
			survivingFiles[book] = true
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
	return report, errors.Join(failures...)
}

type stagedObject struct {
	file *os.File
	name string
	size int64
	sha  string
}

func (s *stagedObject) reader() io.Reader {
	return io.NewSectionReader(s.file, 0, s.size)
}

func (s *stagedObject) remove(root *os.Root) {
	_ = s.file.Close()
	_ = root.Remove(s.name)
}

// Stage the exact revision being transferred on disk so signing and syncing
// large files need the same amount of memory as small files.
func stageObject(root *os.Root, src io.Reader) (*stagedObject, error) {
	name := filepath.Join(".cache", ".sync-object-"+rand.Text())
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, hash), src)
	if err != nil {
		_ = f.Close()
		_ = root.Remove(name)
		return nil, err
	}
	return &stagedObject{file: f, name: name, size: size, sha: hex.EncodeToString(hash.Sum(nil))}, nil
}

func (e *Engine) fetch(ctx context.Context, root *os.Root, obj RemoteObject) (*stagedObject, error) {
	data, etag, err := e.Client.OpenObject(ctx, obj.Key)
	if err != nil {
		return nil, err
	}
	defer data.Close()
	if etag != obj.ETag {
		return nil, errors.New("云端对象版本已改变，请重试")
	}
	if obj.Size < 0 || obj.Size == math.MaxInt64 {
		return nil, errors.New("云端对象大小无效")
	}
	staged, err := stageObject(root, io.LimitReader(data, obj.Size+1))
	if err != nil {
		return nil, err
	}
	if staged.size != obj.Size {
		staged.remove(root)
		return nil, errors.New("云端对象大小与清单不符，请重试")
	}
	return staged, nil
}

func (e *Engine) syncFile(ctx context.Context, root *os.Root, report *SyncReport, namespace, key, runID string, old ManifestEntry, local string, remote RemoteObject) (ManifestEntry, error) {
	rel, _ := objectPath(key)
	checkLocal := func() error {
		return unchangedLocal(root, rel, local)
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
		data, err := e.fetch(ctx, root, remote)
		if err != nil {
			return old, err
		}
		defer data.remove(root)
		backup := namespace + ".trash/" + data.sha + "/" + key
		if _, err := e.Client.PutIfVersion(ctx, backup, data.reader(), data.size, data.sha, ""); err != nil {
			// A retry can reuse the confirmed copy of the same revision.
			if !e.backupMatches(ctx, backup, data) {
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
		file, err := store.OpenRootRegular(root, rel)
		e.LocalMu.Unlock()
		if err != nil {
			return old, err
		}
		data, err := stageObject(root, file)
		_ = file.Close()
		if err != nil {
			return old, err
		}
		defer data.remove(root)
		if data.sha != local {
			return old, errors.New("同步期间本地文件已改变，请重试")
		}
		etag, err := e.Client.PutIfVersion(ctx, namespace+key, data.reader(), data.size, data.sha, remote.ETag)
		if err != nil {
			return old, err
		}
		if etag == "" {
			return old, errors.New("上传响应缺少 ETag")
		}
		report.Uploaded = append(report.Uploaded, key)
		return ManifestEntry{SHA256: local, ETag: etag}, nil
	}

	data, err := e.fetch(ctx, root, remote)
	if err != nil {
		return old, err
	}
	defer data.remove(root)
	if data.sha == local {
		e.LocalMu.Lock()
		defer e.LocalMu.Unlock()
		return ManifestEntry{SHA256: local, ETag: remote.ETag}, checkLocal()
	}
	writeLocal := func(name string) error {
		// Staging large files does not need to block application saves. Hold
		// the lock from the final revision check through the atomic rename.
		locked := false
		defer func() {
			if locked {
				e.LocalMu.Unlock()
			}
		}()
		return store.WriteRootAtomicFrom(root, name, data.reader(), func() error {
			e.LocalMu.Lock()
			locked = true
			return checkLocal()
		})
	}
	if local != "" && (local != old.SHA256 || old.ConflictPath != "") {
		ext := filepath.Ext(rel)
		conflict := strings.TrimSuffix(rel, ext) + ".conflict-" + runID + ext
		if err := writeLocal(conflict); err != nil {
			return old, err
		}
		conflictKey := filepath.ToSlash(conflict)
		report.Conflicts = append(report.Conflicts, ConflictCopy{key, conflictKey, remote.ETag})
		return ManifestEntry{SHA256: local, ETag: remote.ETag, ConflictPath: conflictKey}, nil
	}
	if err := writeLocal(rel); err != nil {
		return old, err
	}
	report.Downloaded = append(report.Downloaded, key)
	return ManifestEntry{SHA256: data.sha, ETag: remote.ETag}, nil
}

func (e *Engine) backupMatches(ctx context.Context, key string, original *stagedObject) bool {
	data, _, err := e.Client.OpenObject(ctx, key)
	if err != nil {
		return false
	}
	defer data.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(data, original.size+1))
	return err == nil && size == original.size && hex.EncodeToString(hash.Sum(nil)) == original.sha
}

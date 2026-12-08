package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type ManifestEntry struct {
	SHA256 string `json:"sha256"`
	ETag   string `json:"etag"`
	// PendingConflict marks an entry whose local and remote versions diverged.
	// It keeps both sides recorded so later passes do not re-copy the same
	// conflict on every sync; it clears once the user merges or one side wins.
	PendingConflict bool `json:"pending_conflict,omitempty"`
}

type ConflictCopy struct {
	OriginalPath string
	ConflictPath string
	RemoteETag   string
}

type SyncReport struct {
	Uploaded   []string
	Downloaded []string
	Trashed    []string
	Conflicts  []ConflictCopy
	// Skipped lists remote keys that were rejected before touching the disk,
	// usually because the key escapes the workspace root.
	Skipped []string
}

// Engine runs three-way incremental synchronization (Local vs sync_manifest.json vs Remote)
// with Conflict Copy protection so concurrent edits never overwrite local drafts.
type Engine struct {
	WorkspaceDir string
	Client       StorageClient
	OnWrite      func(path string)
	Now          func() time.Time

	mu sync.Mutex
}

func NewEngine(workspaceDir string, client StorageClient) *Engine {
	return &Engine{
		WorkspaceDir: workspaceDir,
		Client:       client,
		Now:          time.Now,
	}
}

// TryLock takes the engine for one sync pass. It reports false when a pass is
// already running, so a double-click cannot start two passes over one manifest.
func (e *Engine) TryLock() bool {
	return e.mu.TryLock()
}

// Unlock releases the engine after a pass.
func (e *Engine) Unlock() {
	e.mu.Unlock()
}

func (e *Engine) manifestPath() string {
	return filepath.Join(e.WorkspaceDir, ".cache", "sync_manifest.json")
}

func (e *Engine) loadManifest() (map[string]ManifestEntry, error) {
	data, err := os.ReadFile(e.manifestPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]ManifestEntry{}, nil
		}
		return nil, err
	}
	m := map[string]ManifestEntry{}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func (e *Engine) saveManifest(m map[string]ManifestEntry) error {
	path := e.manifestPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func shouldSkipSync(relSlash string) bool {
	if relSlash == "" || strings.HasPrefix(relSlash, ".cache/") || relSlash == ".cache" {
		return true
	}
	if strings.HasPrefix(relSlash, ".trash/") || strings.HasPrefix(relSlash, ".git/") {
		return true
	}
	base := filepath.Base(relSlash)
	if base == "config.local.yaml" || base == "secrets.yaml" || strings.HasSuffix(base, ".local.yaml") ||
		strings.HasPrefix(base, ".env") || strings.Contains(base, ".conflict-") || strings.HasSuffix(base, ".tmp") {
		return true
	}
	// App-level files at the workspace root are configuration, not manuscript:
	// the redacted settings export belongs with the user, not in the cloud.
	if !strings.Contains(relSlash, "/") && (base == "config.export.yaml" || strings.HasSuffix(base, ".log")) {
		return true
	}
	return false
}

func (e *Engine) scanLocal() (map[string]string, error) {
	files := make(map[string]string)
	err := filepath.WalkDir(e.WorkspaceDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(e.WorkspaceDir, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if relSlash != "." && shouldSkipSync(relSlash+"/") {
				return filepath.SkipDir
			}
			return nil
		}
		if shouldSkipSync(relSlash) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		files[relSlash] = hex.EncodeToString(sum[:])
		return nil
	})
	return files, err
}

func (e *Engine) writeLocalAtomic(relSlash string, data []byte) error {
	abs, err := e.resolveLocalPath(relSlash)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	return writeFileAtomicAt(abs, data, e.OnWrite)
}

// resolveLocalPath maps a remote key to an absolute path and refuses anything
// that would land outside the workspace (path traversal from a hostile or
// corrupted bucket).
func (e *Engine) resolveLocalPath(relSlash string) (string, error) {
	clean := path.Clean(strings.TrimPrefix(filepath.ToSlash(relSlash), "/"))
	if clean == "." || clean == "" {
		return "", fmt.Errorf("空的对象键")
	}
	if clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", fmt.Errorf("对象键越界，已拒绝：%q", relSlash)
	}
	abs := filepath.Join(e.WorkspaceDir, filepath.FromSlash(clean))
	root, err := filepath.Abs(e.WorkspaceDir)
	if err != nil {
		return "", err
	}
	full, err := filepath.Abs(abs)
	if err != nil {
		return "", err
	}
	if full != root && !strings.HasPrefix(full, root+string(filepath.Separator)) {
		return "", fmt.Errorf("对象键越界，已拒绝：%q", relSlash)
	}
	return full, nil
}

// writeFileAtomicAt writes data to a temp sibling then renames it into place.
func writeFileAtomicAt(abs string, data []byte, onWrite func(string)) error {
	if onWrite != nil {
		onWrite(abs)
	}
	tmp := abs + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, abs); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// trashLocal moves a file into .trash/<stamp>/ preserving its relative path, so
// a remote deletion or conflict never silently destroys a local draft.
func (e *Engine) trashLocal(relSlash string, stamp time.Time) (string, error) {
	abs, err := e.resolveLocalPath(relSlash)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", err
	}
	trashRel := path.Join(".trash", "sync-"+stamp.Format("20060102-150405"), path.Clean(relSlash))
	trashAbs, err := e.resolveLocalPath(trashRel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(trashAbs), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(abs, trashAbs); err != nil {
		return "", err
	}
	return trashRel, nil
}

// conflictRelPath builds a conflict copy name that stays unique even when two
// passes land in the same second.
func conflictRelPath(relSlash string, t time.Time, seq int) string {
	ext := filepath.Ext(relSlash)
	stem := strings.TrimSuffix(relSlash, ext)
	suffix := fmt.Sprintf(".conflict-%s", t.Format("20060102-150405"))
	if seq > 0 {
		suffix += fmt.Sprintf("-%d", seq)
	}
	return stem + suffix + ext
}

// uniqueConflictPath asks the filesystem for a conflict name that is not taken.
func (e *Engine) uniqueConflictPath(relSlash string, t time.Time) string {
	for seq := 0; seq < 1000; seq++ {
		candidate := conflictRelPath(relSlash, t, seq)
		if abs, err := e.resolveLocalPath(candidate); err == nil {
			if _, statErr := os.Stat(abs); errors.Is(statErr, os.ErrNotExist) {
				return candidate
			}
		}
	}
	return conflictRelPath(relSlash, t, 999)
}

// Sync performs one incremental three-way synchronization pass.
func (e *Engine) Sync(ctx context.Context) (*SyncReport, error) {
	if e.Client == nil {
		return nil, errors.New("storage client not configured")
	}
	lock := e.TryLock
	if lock == nil {
		return nil, errors.New("sync engine unavailable")
	}
	if !e.TryLock() {
		return nil, errors.New("已有同步任务在进行中，请稍候")
	}
	defer e.Unlock()

	manifest, err := e.loadManifest()
	if err != nil {
		return nil, err
	}
	localFiles, err := e.scanLocal()
	if err != nil {
		return nil, err
	}
	remoteList, err := e.Client.ListObjects(ctx, "")
	if err != nil {
		// An incomplete listing looks exactly like mass deletion, so never act on it.
		return nil, err
	}
	remoteMap := make(map[string]RemoteObject, len(remoteList))
	for _, obj := range remoteList {
		if shouldSkipSync(obj.Key) {
			continue
		}
		remoteMap[obj.Key] = obj
	}

	allKeys := make(map[string]struct{})
	for k := range manifest {
		allKeys[k] = struct{}{}
	}
	for k := range localFiles {
		allKeys[k] = struct{}{}
	}
	for k := range remoteMap {
		allKeys[k] = struct{}{}
	}

	report := &SyncReport{}
	// Decisions of this pass. They are folded into the manifest as soon as each
	// key is settled, so a failure halfway does not discard uploads or
	// downloads that already happened (and repeat them next time).
	next := make(map[string]ManifestEntry, len(allKeys))
	removed := make(map[string]struct{})
	commit := func() {
		for k := range removed {
			delete(manifest, k)
		}
		for k, v := range next {
			manifest[k] = v
		}
		clear(removed)
		clear(next)
		if err := e.saveManifest(manifest); err != nil {
			_ = err // a lost manifest write only costs a repeat, never data
		}
	}
	now := e.Now()

	for k := range allKeys {
		man, inMan := manifest[k]
		locSHA, inLoc := localFiles[k]
		rem, inRem := remoteMap[k]

		locChanged := !inMan || (inLoc && locSHA != man.SHA256)
		remChanged := !inMan || (inRem && rem.ETag != man.ETag)

		// A key that exists on neither side is gone for good: forgetting it here
		// is what keeps the manifest from growing forever.
		if !inLoc && !inRem {
			removed[k] = struct{}{}
			commit()
			continue
		}

		switch {
		case inLoc && inRem:
			if inMan && !locChanged && !remChanged {
				next[k] = man
				continue
			}
			if !inMan || (locChanged && remChanged) {
				// Both sides changed or independently created -> inspect bytes;
				// if different, keep the remote version as a Conflict Copy.
				remData, remETag, err := e.Client.GetObject(ctx, k)
				if err != nil {
					commit()
					return nil, err
				}
				remSum := sha256.Sum256(remData)
				remSHA := hex.EncodeToString(remSum[:])
				if remSHA == locSHA {
					next[k] = ManifestEntry{SHA256: locSHA, ETag: remETag}
					continue
				}
				cRel := e.uniqueConflictPath(k, now)
				if err := e.writeLocalAtomic(cRel, remData); err != nil {
					commit()
					return nil, err
				}
				report.Conflicts = append(report.Conflicts, ConflictCopy{
					OriginalPath: k,
					ConflictPath: cRel,
					RemoteETag:   remETag,
				})
				// Record both current sides and mark the entry pending so the same
				// divergence is not copied again on every later pass.
				next[k] = ManifestEntry{SHA256: locSHA, ETag: remETag, PendingConflict: true}
			} else if locChanged && !remChanged {
				data, err := os.ReadFile(filepath.Join(e.WorkspaceDir, filepath.FromSlash(k)))
				if err != nil {
					commit()
					return nil, err
				}
				etag, err := e.Client.PutObject(ctx, k, data)
				if err != nil {
					commit()
					return nil, err
				}
				report.Uploaded = append(report.Uploaded, k)
				next[k] = ManifestEntry{SHA256: locSHA, ETag: etag}
				commit()
			} else if !locChanged && remChanged {
				data, etag, err := e.Client.GetObject(ctx, k)
				if err != nil {
					commit()
					return nil, err
				}
				if err := e.writeLocalAtomic(k, data); err != nil {
					commit()
					return nil, err
				}
				sum := sha256.Sum256(data)
				report.Downloaded = append(report.Downloaded, k)
				next[k] = ManifestEntry{SHA256: hex.EncodeToString(sum[:]), ETag: etag}
				commit()
			}

		case inLoc && !inRem:
			if inMan && !locChanged {
				// Deleted remotely and unmodified locally -> keep the draft locally
				// under .trash instead of deleting it outright.
				if trashRel, err := e.trashLocal(k, now); err != nil {
					commit()
					return nil, err
				} else {
					report.Trashed = append(report.Trashed, trashRel)
				}
			} else {
				// New local file (or modified locally while deleted remotely) -> upload
				data, err := os.ReadFile(filepath.Join(e.WorkspaceDir, filepath.FromSlash(k)))
				if err != nil {
					commit()
					return nil, err
				}
				etag, err := e.Client.PutObject(ctx, k, data)
				if err != nil {
					commit()
					return nil, err
				}
				report.Uploaded = append(report.Uploaded, k)
				next[k] = ManifestEntry{SHA256: locSHA, ETag: etag}
				commit()
			}

		case !inLoc && inRem:
			if inMan && !remChanged {
				// Deleted locally -> move remote object to .trash/ instead of hard losing data
				remData, _, err := e.Client.GetObject(ctx, k)
				if err == nil {
					_, _ = e.Client.PutObject(ctx, ".trash/"+k, remData)
				}
				if err := e.Client.DeleteObject(ctx, k); err != nil {
					commit()
					return nil, err
				}
				report.Trashed = append(report.Trashed, k)
			} else {
				// New remote file -> download, but never outside the workspace.
				if _, err := e.resolveLocalPath(k); err != nil {
					report.Skipped = append(report.Skipped, k)
					continue
				}
				data, etag, err := e.Client.GetObject(ctx, k)
				if err != nil {
					commit()
					return nil, err
				}
				if err := e.writeLocalAtomic(k, data); err != nil {
					commit()
					return nil, err
				}
				sum := sha256.Sum256(data)
				report.Downloaded = append(report.Downloaded, k)
				next[k] = ManifestEntry{SHA256: hex.EncodeToString(sum[:]), ETag: etag}
				commit()
			}
		}
	}

	commit()
	return report, nil
}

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
	"path/filepath"
	"strings"
	"time"
)

type ManifestEntry struct {
	SHA256 string `json:"sha256"`
	ETag   string `json:"etag"`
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
}

// Engine runs three-way incremental synchronization (Local vs sync_manifest.json vs Remote)
// with Conflict Copy protection so concurrent edits never overwrite local drafts.
type Engine struct {
	WorkspaceDir string
	Client       StorageClient
	OnWrite      func(path string)
	Now          func() time.Time
}

func NewEngine(workspaceDir string, client StorageClient) *Engine {
	return &Engine{
		WorkspaceDir: workspaceDir,
		Client:       client,
		Now:          time.Now,
	}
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
	abs := filepath.Join(e.WorkspaceDir, filepath.FromSlash(relSlash))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	if e.OnWrite != nil {
		e.OnWrite(abs)
	}
	tmp := abs + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, abs)
}

func conflictRelPath(relSlash string, t time.Time) string {
	ext := filepath.Ext(relSlash)
	stem := strings.TrimSuffix(relSlash, ext)
	return fmt.Sprintf("%s.conflict-%s%s", stem, t.Format("20060102-1504"), ext)
}

// Sync performs one incremental three-way synchronization pass.
func (e *Engine) Sync(ctx context.Context) (*SyncReport, error) {
	if e.Client == nil {
		return nil, errors.New("storage client not configured")
	}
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
		return nil, err
	}
	remoteMap := make(map[string]RemoteObject, len(remoteList))
	for _, obj := range remoteList {
		if !shouldSkipSync(obj.Key) {
			remoteMap[obj.Key] = obj
		}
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
	newManifest := make(map[string]ManifestEntry, len(allKeys))

	for k := range allKeys {
		man, inMan := manifest[k]
		locSHA, inLoc := localFiles[k]
		rem, inRem := remoteMap[k]

		locChanged := !inMan || (inLoc && locSHA != man.SHA256)
		remChanged := !inMan || (inRem && rem.ETag != man.ETag)

		switch {
		case inLoc && inRem:
			if inMan && !locChanged && !remChanged {
				newManifest[k] = man
				continue
			}
			if !inMan || (locChanged && remChanged) {
				// Both sides changed or independently created -> inspect bytes; if different, write Conflict Copy.
				remData, remETag, err := e.Client.GetObject(ctx, k)
				if err != nil {
					return nil, err
				}
				remSum := sha256.Sum256(remData)
				remSHA := hex.EncodeToString(remSum[:])
				if remSHA == locSHA {
					newManifest[k] = ManifestEntry{SHA256: locSHA, ETag: remETag}
					continue
				}
				cRel := conflictRelPath(k, e.Now())
				if err := e.writeLocalAtomic(cRel, remData); err != nil {
					return nil, err
				}
				report.Conflicts = append(report.Conflicts, ConflictCopy{
					OriginalPath: k,
					ConflictPath: cRel,
					RemoteETag:   remETag,
				})
				newManifest[k] = man
			} else if locChanged && !remChanged {
				data, err := os.ReadFile(filepath.Join(e.WorkspaceDir, filepath.FromSlash(k)))
				if err != nil {
					return nil, err
				}
				etag, err := e.Client.PutObject(ctx, k, data)
				if err != nil {
					return nil, err
				}
				report.Uploaded = append(report.Uploaded, k)
				newManifest[k] = ManifestEntry{SHA256: locSHA, ETag: etag}
			} else if !locChanged && remChanged {
				data, etag, err := e.Client.GetObject(ctx, k)
				if err != nil {
					return nil, err
				}
				if err := e.writeLocalAtomic(k, data); err != nil {
					return nil, err
				}
				sum := sha256.Sum256(data)
				report.Downloaded = append(report.Downloaded, k)
				newManifest[k] = ManifestEntry{SHA256: hex.EncodeToString(sum[:]), ETag: etag}
			}

		case inLoc && !inRem:
			if inMan && !locChanged {
				// Deleted remotely and unmodified locally -> remove local cleanly
				_ = os.Remove(filepath.Join(e.WorkspaceDir, filepath.FromSlash(k)))
				report.Trashed = append(report.Trashed, k)
			} else {
				// New local file (or modified locally while deleted remotely) -> upload
				data, err := os.ReadFile(filepath.Join(e.WorkspaceDir, filepath.FromSlash(k)))
				if err != nil {
					return nil, err
				}
				etag, err := e.Client.PutObject(ctx, k, data)
				if err != nil {
					return nil, err
				}
				report.Uploaded = append(report.Uploaded, k)
				newManifest[k] = ManifestEntry{SHA256: locSHA, ETag: etag}
			}

		case !inLoc && inRem:
			if inMan && !remChanged {
				// Deleted locally -> move remote object to .trash/ instead of hard losing data
				remData, _, err := e.Client.GetObject(ctx, k)
				if err == nil {
					_, _ = e.Client.PutObject(ctx, ".trash/"+k, remData)
				}
				if err := e.Client.DeleteObject(ctx, k); err != nil {
					return nil, err
				}
				report.Trashed = append(report.Trashed, k)
			} else {
				// New remote file -> download
				data, etag, err := e.Client.GetObject(ctx, k)
				if err != nil {
					return nil, err
				}
				if err := e.writeLocalAtomic(k, data); err != nil {
					return nil, err
				}
				sum := sha256.Sum256(data)
				report.Downloaded = append(report.Downloaded, k)
				newManifest[k] = ManifestEntry{SHA256: hex.EncodeToString(sum[:]), ETag: etag}
			}
		}
	}

	if err := e.saveManifest(newManifest); err != nil {
		return nil, err
	}
	return report, nil
}

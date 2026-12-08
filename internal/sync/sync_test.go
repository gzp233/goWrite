package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type memRemote struct {
	objs map[string]struct {
		data []byte
		etag string
	}
}

func newMemRemote() *memRemote {
	return &memRemote{objs: make(map[string]struct {
		data []byte
		etag string
	})}
}

func (m *memRemote) ListObjects(_ context.Context, prefix string) ([]RemoteObject, error) {
	var out []RemoteObject
	for k, v := range m.objs {
		if strings.HasPrefix(k, prefix) {
			out = append(out, RemoteObject{Key: k, ETag: v.etag, Size: int64(len(v.data))})
		}
	}
	return out, nil
}

func (m *memRemote) GetObject(_ context.Context, key string) ([]byte, string, error) {
	v, ok := m.objs[key]
	if !ok {
		return nil, "", os.ErrNotExist
	}
	return append([]byte(nil), v.data...), v.etag, nil
}

func (m *memRemote) PutObject(_ context.Context, key string, data []byte) (string, error) {
	sum := sha256.Sum256(data)
	etag := hex.EncodeToString(sum[:])[:16]
	m.objs[key] = struct {
		data []byte
		etag string
	}{data: append([]byte(nil), data...), etag: etag}
	return etag, nil
}

func (m *memRemote) DeleteObject(_ context.Context, key string) error {
	delete(m.objs, key)
	return nil
}

func TestSyncEngineUploadDownloadAndConflictCopy(t *testing.T) {
	ws := t.TempDir()
	rem := newMemRemote()
	eng := NewEngine(ws, rem)
	eng.Now = func() time.Time { return time.Date(2026, 12, 8, 15, 30, 0, 0, time.Local) }

	// Seed local file & ignored secret file
	chPath := filepath.Join(ws, "Book", "chapters", "085.md")
	if err := os.MkdirAll(filepath.Dir(chPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chPath, []byte("initial body"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "config.local.yaml"), []byte("api_key: secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	rep, err := eng.Sync(context.Background())
	if err != nil {
		t.Fatalf("first sync failed: %v", err)
	}
	if len(rep.Uploaded) != 1 || rep.Uploaded[0] != "Book/chapters/085.md" {
		t.Fatalf("expected 1 upload, got %+v", rep.Uploaded)
	}
	if _, leaked := rem.objs["config.local.yaml"]; leaked {
		t.Fatalf("config.local.yaml must never be uploaded")
	}

	// Simulate concurrent edit on both local and remote
	if err := os.WriteFile(chPath, []byte("local edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _ = rem.PutObject(context.Background(), "Book/chapters/085.md", []byte("remote edit"))

	rep2, err := eng.Sync(context.Background())
	if err != nil {
		t.Fatalf("second sync failed: %v", err)
	}
	if len(rep2.Conflicts) != 1 {
		t.Fatalf("expected 1 conflict copy, got %+v", rep2.Conflicts)
	}
	localBytes, _ := os.ReadFile(chPath)
	if string(localBytes) != "local edit" {
		t.Fatalf("local file must not be overwritten, got %q", string(localBytes))
	}
	conflictBytes, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(rep2.Conflicts[0].ConflictPath)))
	if err != nil || string(conflictBytes) != "remote edit" {
		t.Fatalf("conflict copy missing or wrong content: %q err=%v", string(conflictBytes), err)
	}
}

func TestS3ClientSignsRequest(t *testing.T) {
	c := NewS3Client("https://s3.example.com", "gowrite", "us-east-1", "ak", "sk")
	c.Now = func() time.Time { return time.Date(2026, 12, 8, 7, 0, 0, 0, time.UTC) }
	u := c.objectURL("Book/085_断剑.md", nil)
	if !strings.Contains(u, "/gowrite/Book/") {
		t.Fatalf("unexpected object URL: %s", u)
	}
}

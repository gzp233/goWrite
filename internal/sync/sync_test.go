package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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

func TestS3KeysWithSpecialCharactersAreEncoded(t *testing.T) {
	// SigV4 requires these percent-encoded; url.PathEscape left '+' literal and
	// url.QueryEscape turned a space into '+', both of which break the signature
	// for keys such as "断剑+指痕.md".
	cases := map[string]string{
		"Book/断剑+指痕.md": "Book/%E6%96%AD%E5%89%91%2B%E6%8C%87%E7%97%95.md",
		"Book/a&b=c.md": "Book/a%26b%3Dc.md",
		"Book/a b.md":   "Book/a%20b.md",
		"Book/a%b.md":   "Book/a%25b.md",
	}
	for key, want := range cases {
		if got := escapeS3Path(key); got != want {
			t.Fatalf("escapeS3Path(%q) = %q, want %q", key, got, want)
		}
	}
	if got := awsURIEscape("a/b", true); got != "a%2Fb" {
		t.Fatalf("query escaping must encode slashes, got %q", got)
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

// pagedRemote answers ListObjects from pages, mimicking S3's 1000-key pages.
type pagedRemote struct {
	*memRemote
	pages [][]string
	calls int
}

func (p *pagedRemote) ListObjects(ctx context.Context, prefix string) ([]RemoteObject, error) {
	var out []RemoteObject
	for _, key := range p.pages[min(p.calls, len(p.pages)-1)] {
		v := p.objs[key]
		out = append(out, RemoteObject{Key: key, ETag: v.etag, Size: int64(len(v.data))})
	}
	p.calls++
	return out, nil
}

// TestS3ListObjectsFollowsPagination drives the real client against a fake
// endpoint that truncates the first page, which is what S3/OSS do at 1000 keys.
func TestS3ListObjectsFollowsPagination(t *testing.T) {
	var pages int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		w.Header().Set("Content-Type", "application/xml")
		if r.URL.Query().Get("continuation-token") == "" {
			_, _ = io.WriteString(w, `<ListBucketResult>
				<IsTruncated>true</IsTruncated>
				<NextContinuationToken>tok-2</NextContinuationToken>
				<Contents><Key>Book/001.md</Key><ETag>"e1"</ETag><Size>1</Size></Contents>
			</ListBucketResult>`)
			return
		}
		_, _ = io.WriteString(w, `<ListBucketResult>
			<IsTruncated>false</IsTruncated>
			<Contents><Key>Book/002.md</Key><ETag>"e2"</ETag><Size>1</Size></Contents>
		</ListBucketResult>`)
	}))
	defer srv.Close()

	c := NewS3Client(srv.URL, "bucket", "us-east-1", "ak", "sk")
	objs, err := c.ListObjects(context.Background(), "")
	if err != nil {
		t.Fatalf("ListObjects: %v", err)
	}
	if len(objs) != 2 || objs[1].Key != "Book/002.md" {
		t.Fatalf("expected both pages, got %+v (pages=%d)", objs, pages)
	}
	if pages != 2 {
		t.Fatalf("expected 2 requests, got %d", pages)
	}
}

func TestSyncTrashsLocalFileDeletedRemotely(t *testing.T) {
	ws := t.TempDir()
	rem := newMemRemote()
	eng := NewEngine(ws, rem)
	eng.Now = func() time.Time { return time.Date(2026, 12, 8, 15, 30, 0, 0, time.Local) }

	chPath := filepath.Join(ws, "Book", "chapters", "001.md")
	if err := os.MkdirAll(filepath.Dir(chPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chPath, []byte("body"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Sync(context.Background()); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if err := rem.DeleteObject(context.Background(), "Book/chapters/001.md"); err != nil {
		t.Fatal(err)
	}

	rep, err := eng.Sync(context.Background())
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if _, statErr := os.Stat(chPath); !os.IsNotExist(statErr) {
		t.Fatalf("chapter should leave its old path, stat err=%v", statErr)
	}
	if len(rep.Trashed) != 1 {
		t.Fatalf("expected 1 trashed entry, got %+v", rep.Trashed)
	}
	trashed, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(rep.Trashed[0])))
	if err != nil || string(trashed) != "body" {
		t.Fatalf("trashed draft must be readable: %q err=%v", string(trashed), err)
	}
}

func TestSyncRejectsKeysEscapingWorkspace(t *testing.T) {
	ws := t.TempDir()
	rem := newMemRemote()
	_, _ = rem.PutObject(context.Background(), "../../evil.md", []byte("payload"))
	eng := NewEngine(ws, rem)

	rep, err := eng.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(rep.Skipped) != 1 || rep.Skipped[0] != "../../evil.md" {
		t.Fatalf("expected the traversal key to be skipped, got %+v", rep)
	}
	// The payload must not appear anywhere above the workspace either.
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(ws), "evil.md")); statErr == nil {
		t.Fatalf("remote key escaped the workspace")
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(ws)), "evil.md")); statErr == nil {
		t.Fatalf("remote key escaped the workspace")
	}
}

func TestSyncConflictIsNotRepeatedEveryPass(t *testing.T) {
	ws := t.TempDir()
	rem := newMemRemote()
	eng := NewEngine(ws, rem)
	eng.Now = func() time.Time { return time.Date(2026, 12, 8, 15, 30, 0, 0, time.Local) }

	path := filepath.Join(ws, "Book", "a.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "config.local.yaml"), []byte("k: v"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _ = rem.PutObject(context.Background(), "Book/a.md", []byte("remote"))

	first, err := eng.Sync(context.Background())
	if err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if len(first.Conflicts) != 1 {
		t.Fatalf("expected a conflict on the first pass, got %+v", first)
	}
	for i := 0; i < 2; i++ {
		rep, err := eng.Sync(context.Background())
		if err != nil {
			t.Fatalf("repeat sync %d: %v", i, err)
		}
		if len(rep.Conflicts) != 0 {
			t.Fatalf("conflict must not be re-copied on pass %d: %+v", i+2, rep.Conflicts)
		}
	}
	// Conflicting content still exists in the conflict copy.
	conflictBytes, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(first.Conflicts[0].ConflictPath)))
	if err != nil || string(conflictBytes) != "remote" {
		t.Fatalf("conflict copy changed: %q err=%v", string(conflictBytes), err)
	}
}

func TestSyncForgetsKeysDeletedOnBothSides(t *testing.T) {
	ws := t.TempDir()
	rem := newMemRemote()
	eng := NewEngine(ws, rem)

	path := filepath.Join(ws, "Book", "a.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := rem.DeleteObject(context.Background(), "Book/a.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}

	manifest, err := eng.loadManifest()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := manifest["Book/a.md"]; ok {
		t.Fatalf("a key absent from both sides must leave the manifest, got %+v", manifest)
	}
}

func TestSyncRefusesToActOnTruncatedListing(t *testing.T) {
	ws := t.TempDir()
	rem := newMemRemote()
	eng := NewEngine(ws, rem)

	chPath := filepath.Join(ws, "Book", "002.md")
	if err := os.MkdirAll(filepath.Dir(chPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chPath, []byte("draft"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Seed the manifest through a normal pass with the file present remotely.
	_, _ = rem.PutObject(context.Background(), "Book/002.md", []byte("draft"))
	if _, err := eng.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}

	eng.Client = &truncatedClient{memRemote: rem}
	rep, err := eng.Sync(context.Background())
	if !errors.Is(err, ErrListingTruncated) {
		t.Fatalf("expected ErrListingTruncated, got %v", err)
	}
	if rep != nil {
		t.Fatalf("no report should be produced from an incomplete listing: %+v", rep)
	}
	if _, statErr := os.Stat(chPath); statErr != nil {
		t.Fatalf("local draft must survive a truncated listing: %v", statErr)
	}
}

type truncatedClient struct{ *memRemote }

func (c *truncatedClient) ListObjects(context.Context, string) ([]RemoteObject, error) {
	return nil, ErrListingTruncated
}

func TestSyncSkipsAppConfigAtWorkspaceRoot(t *testing.T) {
	ws := t.TempDir()
	rem := newMemRemote()
	eng := NewEngine(ws, rem)

	for _, name := range []string{"config.export.yaml", "gowrite.log"} {
		if err := os.WriteFile(filepath.Join(ws, name), []byte("app-level"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(ws, "Book"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "Book", "a.md"), []byte("manuscript"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := eng.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Uploaded) != 1 || rep.Uploaded[0] != "Book/a.md" {
		t.Fatalf("only the manuscript should sync, got %+v", rep.Uploaded)
	}
	for _, leaked := range []string{"config.export.yaml", "gowrite.log"} {
		if _, ok := rem.objs[leaked]; ok {
			t.Fatalf("%s must not be uploaded", leaked)
		}
	}
}

package sync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gzp233/goWrite/internal/store"
)

type memRemote struct {
	scope string
	objs  map[string]struct {
		data []byte
		etag string
	}
}

func newMemRemote() *memRemote {
	return &memRemote{scope: "memory", objs: make(map[string]struct {
		data []byte
		etag string
	})}
}

func (m *memRemote) Scope() string { return m.scope }

func (m *memRemote) PutIfVersion(ctx context.Context, key string, body io.Reader, size int64, sha, etag string) (string, error) {
	if m.objs[key].etag != etag {
		return "", errors.New("version changed")
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	if int64(len(data)) != size || digest(data) != sha {
		return "", errors.New("object does not match signed size and checksum")
	}
	return m.PutObject(ctx, key, data)
}

func (m *memRemote) DeleteIfVersion(ctx context.Context, key, etag string) error {
	if m.objs[key].etag != etag {
		return errors.New("version changed")
	}
	return m.DeleteObject(ctx, key)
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

func (m *memRemote) OpenObject(_ context.Context, key string) (io.ReadCloser, string, error) {
	v, ok := m.objs[key]
	if !ok {
		return nil, "", os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(v.data)), v.etag, nil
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

func seedSyncBook(t *testing.T, workspace string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(workspace, "Book"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "Book", "book.yaml"), []byte("title: Book\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSyncEngineUploadDownloadAndConflictCopy(t *testing.T) {
	ws := t.TempDir()
	seedSyncBook(t, ws)
	rem := newMemRemote()
	eng := NewEngine(ws, rem)
	eng.Prefix = "test"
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
	if !slices.Equal(rep.Uploaded, []string{"Book/book.yaml", "Book/chapters/085.md"}) {
		t.Fatalf("expected book and chapter uploads, got %+v", rep.Uploaded)
	}
	if _, leaked := rem.objs["config.local.yaml"]; leaked {
		t.Fatalf("config.local.yaml must never be uploaded")
	}

	// Simulate concurrent edit on both local and remote
	if err := os.WriteFile(chPath, []byte("local edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _ = rem.PutObject(context.Background(), "test/Book/chapters/085.md", []byte("remote edit"))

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

func TestS3ClientEndpointURLs(t *testing.T) {
	const bucket = "gowrite-1250000000"
	const bucketHost = bucket + ".cos.ap-guangzhou.myqcloud.com"
	const escapedObject = "/Book/%E6%96%AD%E5%89%91.md"
	for _, tt := range []struct {
		name     string
		endpoint string
		wantBase string
	}{
		{"COS bucket domain without scheme", " " + bucketHost + "/ ", "https://" + bucketHost},
		{"COS regional endpoint", "https://cos.ap-guangzhou.myqcloud.com", "https://" + bucketHost},
		{"S3-compatible path-style endpoint", "s3.example.com/gateway", "https://s3.example.com/gateway/" + bucket},
		{"explicit HTTP loopback", "http://localhost:9000", "http://localhost:9000/" + bucket},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := NewS3Client(tt.endpoint, bucket, "ap-guangzhou", "ak", "sk")
			got, err := c.objectURL("", url.Values{"list-type": {"2"}, "prefix": {"test/"}})
			if want := tt.wantBase + "?list-type=2&prefix=test%2F"; err != nil || got != want {
				t.Fatalf("bucket list URL = %q, %v; want %q", got, err, want)
			}
			got, err = c.objectURL("Book/断剑.md", nil)
			if want := tt.wantBase + escapedObject; err != nil || got != want {
				t.Fatalf("object URL = %q, %v; want %q", got, err, want)
			}
		})
	}

	for _, endpoint := range []string{
		"http://" + bucketHost,
		"https:/" + bucketHost,
		"other-1250000000.cos.ap-guangzhou.myqcloud.com",
		bucketHost + "/Book/断剑.md",
		bucketHost + "?",
	} {
		c := NewS3Client(endpoint, bucket, "ap-guangzhou", "ak", "sk")
		if got, err := c.objectURL("", nil); err == nil {
			t.Errorf("invalid endpoint %q accepted as %q", endpoint, got)
		}
	}
}

type storageTransportFunc func(*http.Request) (*http.Response, error)

func (f storageTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCOSDeleteIfVersionSignsIfMatch(t *testing.T) {
	const host = "gowrite-1250000000.cos.ap-guangzhou.myqcloud.com"
	client := NewS3Client(host, "gowrite-1250000000", "ap-guangzhou", "ak", "sk")
	for _, status := range []int{http.StatusNoContent, http.StatusPreconditionFailed} {
		client.HTTPClient.Transport = storageTransportFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodDelete || req.URL.Host != host || req.URL.Path != "/test/Book/book.yaml" {
				t.Fatalf("unexpected DELETE destination: %s %s", req.Method, req.URL)
			}
			if req.Header.Get("If-Match") != `"test-etag"` || !strings.Contains(req.Header.Get("Authorization"), "SignedHeaders=host;if-match;") {
				t.Fatal("DELETE must sign and send the expected ETag")
			}
			return &http.Response{StatusCode: status, Body: http.NoBody}, nil
		})
		err := client.DeleteIfVersion(context.Background(), "test/Book/book.yaml", "test-etag")
		if status == http.StatusNoContent && err != nil || status == http.StatusPreconditionFailed && err == nil {
			t.Errorf("DELETE returned %v for status %d", err, status)
		}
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
	handler := func(w http.ResponseWriter, r *http.Request) {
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
	}

	c := NewS3Client("https://s3.example.com", "bucket", "us-east-1", "ak", "sk")
	c.HTTPClient.Transport = storageTransportFunc(func(req *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		handler(recorder, req)
		return recorder.Result(), nil
	})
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

func TestS3StreamsSignedConditionalObjects(t *testing.T) {
	ctx := context.Background()
	c := NewS3Client("https://s3.example.com", "bucket", "us-east-1", "ak", "sk")
	content := "附件内容"
	sha := digest([]byte(content))
	c.HTTPClient.Transport = storageTransportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bucket/test/Book/assets/cover.pdf" {
			t.Fatalf("unexpected request path %q", req.URL.Path)
		}
		w := httptest.NewRecorder()
		w.Header().Set("ETag", `"new"`)
		switch req.Method {
		case http.MethodPut:
			defer req.Body.Close()
			data, err := io.ReadAll(req.Body)
			if err != nil || string(data) != content || req.ContentLength != int64(len(content)) ||
				req.Header.Get("If-Match") != `"old"` || req.Header.Get("X-Amz-Content-Sha256") != sha ||
				!strings.Contains(req.Header.Get("Authorization"), "SignedHeaders=host;if-match;x-amz-content-sha256;x-amz-date") {
				t.Fatalf("unexpected signed PUT: %v, size=%d, body=%q, err=%v", req.Header, req.ContentLength, data, err)
			}
		case http.MethodGet:
			if req.Header.Get("Accept-Encoding") != "identity" {
				t.Fatal("download must preserve raw object bytes")
			}
			_, _ = io.WriteString(w, content)
		default:
			t.Fatalf("unexpected method %s", req.Method)
		}
		return w.Result(), nil
	})
	key := "test/Book/assets/cover.pdf"
	if etag, err := c.PutIfVersion(ctx, key, strings.NewReader(content), int64(len(content)), sha, "old"); err != nil || etag != "new" {
		t.Fatalf("put: etag=%q err=%v", etag, err)
	}
	body, etag, err := c.OpenObject(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil || etag != "new" || string(data) != content {
		t.Fatalf("get: etag=%q data=%q err=%v", etag, data, err)
	}
}

func TestSyncTrashsLocalFileDeletedRemotely(t *testing.T) {
	ws := t.TempDir()
	seedSyncBook(t, ws)
	rem := newMemRemote()
	eng := NewEngine(ws, rem)
	eng.Prefix = "test"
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
	if err := rem.DeleteObject(context.Background(), "test/Book/chapters/001.md"); err != nil {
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
	_, _ = rem.PutObject(context.Background(), "test/../../evil.md", []byte("payload"))
	eng := NewEngine(ws, rem)
	eng.Prefix = "test"

	rep, err := eng.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(rep.Skipped) != 1 || rep.Skipped[0] != "test/../../evil.md" {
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
	seedSyncBook(t, ws)
	rem := newMemRemote()
	eng := NewEngine(ws, rem)
	eng.Prefix = "test"
	eng.Now = func() time.Time { return time.Date(2026, 12, 8, 15, 30, 0, 0, time.Local) }

	path := filepath.Join(ws, "Book", "chapters", "a.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "config.local.yaml"), []byte("k: v"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _ = rem.PutObject(context.Background(), "test/Book/chapters/a.md", []byte("remote"))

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
		if len(rep.Conflicts) != 1 || rep.Conflicts[0].ConflictPath != first.Conflicts[0].ConflictPath {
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
	seedSyncBook(t, ws)
	rem := newMemRemote()
	eng := NewEngine(ws, rem)
	eng.Prefix = "test"

	path := filepath.Join(ws, "Book", "chapters", "a.md")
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
	if err := rem.DeleteObject(context.Background(), "test/Book/chapters/a.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	manifest, err := loadManifest(root, filepath.Join(".cache", "sync-"+digest([]byte(rem.Scope()+"\ntest/"))+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := manifest["Book/chapters/a.md"]; ok {
		t.Fatalf("a key absent from both sides must leave the manifest, got %+v", manifest)
	}
}

func TestSyncRefusesToActOnTruncatedListing(t *testing.T) {
	ws := t.TempDir()
	seedSyncBook(t, ws)
	rem := newMemRemote()
	eng := NewEngine(ws, rem)
	eng.Prefix = "test"

	chPath := filepath.Join(ws, "Book", "chapters", "002.md")
	if err := os.MkdirAll(filepath.Dir(chPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chPath, []byte("draft"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Seed the manifest through a normal pass with the file present remotely.
	_, _ = rem.PutObject(context.Background(), "test/Book/chapters/002.md", []byte("draft"))
	if _, err := eng.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}

	eng.Client = &truncatedClient{memRemote: rem}
	rep, err := eng.Sync(context.Background())
	if !errors.Is(err, ErrListingTruncated) {
		t.Fatalf("expected ErrListingTruncated, got %v", err)
	}
	if len(rep.Trashed)+len(rep.Uploaded)+len(rep.Downloaded) != 0 {
		t.Fatalf("incomplete listing produced changes: %+v", rep)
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
	seedSyncBook(t, ws)
	rem := newMemRemote()
	eng := NewEngine(ws, rem)
	eng.Prefix = "test"

	for _, name := range []string{"config.export.yaml", "gowrite.log"} {
		if err := os.WriteFile(filepath.Join(ws, name), []byte("app-level"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(ws, "Book", "chapters"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "Book", "chapters", "a.md"), []byte("manuscript"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := eng.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rep.Uploaded, []string{"Book/book.yaml", "Book/chapters/a.md"}) {
		t.Fatalf("only the manuscript should sync, got %+v", rep.Uploaded)
	}
	for _, leaked := range []string{"config.export.yaml", "gowrite.log"} {
		if _, ok := rem.objs[leaked]; ok {
			t.Fatalf("%s must not be uploaded", leaked)
		}
	}
}

type unavailableBackup struct{ *memRemote }

func (c unavailableBackup) PutIfVersion(ctx context.Context, key string, data io.Reader, size int64, sha, etag string) (string, error) {
	if strings.Contains(key, "/.trash/") {
		return "", errors.New("backup unavailable")
	}
	return c.memRemote.PutIfVersion(ctx, key, data, size, sha, etag)
}

func TestSyncDeletesBookAndKeepsCloudBackups(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	rem := newMemRemote()
	engine := NewEngine(ws, rem)
	engine.Prefix = "test"
	files := map[string]string{"Book/book.yaml": "title: Book", "Book/chapters/a.md": "chapter"}
	for key, contents := range files {
		path := filepath.Join(ws, filepath.FromSlash(key))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := engine.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(ws, "Book")); err != nil {
		t.Fatal(err)
	}
	rep, err := engine.Sync(ctx)
	if err != nil || len(rep.Trashed) != len(files) {
		t.Fatalf("book deletion: %v, report %+v", err, rep)
	}
	for key, contents := range files {
		if _, exists := rem.objs["test/"+key]; exists {
			t.Errorf("unexpected original object %q", key)
		}
		backup := "test/.trash/" + digest([]byte(contents)) + "/" + key
		if saved := string(rem.objs[backup].data); saved != contents {
			t.Errorf("backup for %q = %q, want %q", key, saved, contents)
		}
	}
	rep, err = engine.Sync(ctx)
	if err != nil || len(rep.Trashed)+len(rep.Downloaded) != 0 {
		t.Fatalf("repeated sync: %v, report %+v", err, rep)
	}
}

func TestSyncPreservesBookMarkerWhenAConcurrentEditSurvives(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	seedSyncBook(t, ws)
	chapter := filepath.Join(ws, "Book", "chapter.md")
	if err := os.WriteFile(chapter, []byte("initial"), 0o644); err != nil {
		t.Fatal(err)
	}
	remote := newMemRemote()
	engine := NewEngine(ws, remote)
	engine.Prefix = "test"
	if _, err := engine.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	_, _ = remote.PutObject(ctx, "test/Book/chapter.md", []byte("remote edit"))
	if err := store.NewFSRepo(ws).ArchiveBook("Book"); err != nil {
		t.Fatal(err)
	}
	report, err := engine.Sync(ctx)
	if err != nil || !slices.Contains(report.Downloaded, "Book/book.yaml") {
		t.Fatalf("book marker was not pulled back with the edit: %+v, %v", report, err)
	}
	if got, err := os.ReadFile(chapter); err != nil || string(got) != "remote edit" {
		t.Fatalf("concurrent edit was not preserved: %q, %v", got, err)
	}
}

func TestSyncRetainsRemoteOriginalWhenBackupFails(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	book := filepath.Join(ws, "Book")
	if err := os.MkdirAll(book, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(book, "book.yaml")
	if err := os.WriteFile(file, []byte("title: draft"), 0o600); err != nil {
		t.Fatal(err)
	}
	remote := newMemRemote()
	eng := NewEngine(ws, unavailableBackup{remote})
	eng.Prefix = "test"
	if _, err := eng.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Sync(ctx); err == nil {
		t.Fatal("expected an error when writing the backup")
	}
	if raw := remote.objs["test/Book/book.yaml"].data; string(raw) != "title: draft" {
		t.Fatalf("remote original was not retained: %q", raw)
	}
}

func TestSyncChangingRemoteKeepsLocalDraft(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	book := filepath.Join(ws, "Book")
	if err := os.MkdirAll(book, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(book, "book.yaml")
	if err := os.WriteFile(file, []byte("title: draft"), 0o600); err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(ws, newMemRemote())
	eng.Prefix = "test"
	if _, err := eng.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	other := newMemRemote()
	other.scope = "second bucket"
	eng.Client = other
	if _, err := eng.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(file); err != nil || string(raw) != "title: draft" {
		t.Fatalf("local draft was not retained: %q, %v", raw, err)
	}
}

func TestSyncWorkspaceLockCoversSeparateEngines(t *testing.T) {
	ws := t.TempDir()
	root, err := os.OpenRoot(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	lock, err := lockWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()

	eng := NewEngine(ws, newMemRemote())
	eng.Prefix = "test"
	if _, err := eng.Sync(context.Background()); err == nil {
		t.Fatal("a second sync entered the same workspace")
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Sync(context.Background()); err != nil {
		t.Fatalf("the workspace should become available when the first lock closes: %v", err)
	}
}

func TestSyncUploadsAndDownloadsAllNovelNonCacheFiles(t *testing.T) {
	ctx := context.Background()
	wsA := t.TempDir()
	wsB := t.TempDir()
	rem := newMemRemote()

	novelFiles := map[string]string{
		"Book/book.yaml":                "id: book_1\ntitle: 测试书\n",
		"Book/timeline.yaml":            "- id: tl_1\n  event: 开篇\n",
		"Book/chapters/001.md":          "---\nid: ch_1\n---\n\n正文",
		"Book/wiki/rules.yaml":          "- id: r_1\n  title: 统一规则\n",
		"Book/wiki/style_guide.yaml":    "- id: s_1\n  title: 旧文风\n",
		"Book/wiki/taboos.yaml":         "- id: t_1\n  title: 旧禁忌\n",
		"Book/wiki/foreshadowing.yaml":  "- id: fs_1\n  title: 伏笔一\n",
		"Book/wiki/conflict_rules.yaml": "- id: cr_1\n  title: 冲突规则\n",
		"Book/wiki/characters/hero.md":  "---\nid: hero\nname: 主角\n---\n\n简介",
		"Book/wiki/world/magic.md":      "---\nid: magic\ntitle: 体系\n---\n\n设定",
		"Book/history/001.md.json.gz":   "gzip-bytes",
		"Book/notes/outline.txt":        "大纲笔记",
		"Book/assets/cover.png":         "png-data",
	}
	for rel, content := range novelFiles {
		p := filepath.Join(wsA, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	engA := NewEngine(wsA, rem)
	engA.Prefix = "test"
	repA, err := engA.Sync(ctx)
	if err != nil {
		t.Fatalf("sync A failed: %v", err)
	}
	if len(repA.Uploaded) != len(novelFiles) {
		t.Fatalf("expected %d uploads, got %d (%+v)", len(novelFiles), len(repA.Uploaded), repA.Uploaded)
	}
	for rel := range novelFiles {
		if !slices.Contains(repA.Uploaded, rel) {
			t.Errorf("expected %q to be uploaded", rel)
		}
	}

	engB := NewEngine(wsB, rem)
	engB.Prefix = "test"
	repB, err := engB.Sync(ctx)
	if err != nil {
		t.Fatalf("sync B failed: %v", err)
	}
	if len(repB.Downloaded) != len(novelFiles) {
		t.Fatalf("expected %d downloads, got %d (%+v)", len(novelFiles), len(repB.Downloaded), repB.Downloaded)
	}
	for rel, want := range novelFiles {
		got, err := os.ReadFile(filepath.Join(wsB, filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Errorf("downloaded %q = %q (err=%v), want %q", rel, string(got), err, want)
		}
	}
}

func TestSyncExcludesLocalCacheHiddenConflictTempAndSecrets(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	seedSyncBook(t, ws)
	rem := newMemRemote()

	ignored := []string{
		"Book/.cache/x.json",
		"Book/.DS_Store",
		"Book/.git/HEAD",
		"Book/chapters/001.conflict-abc.md",
		"Book/wiki/rules.yaml.tmp",
		"Book/wiki/rules.yaml.swp",
		"Book/wiki/rules.yaml~",
		"Book/Thumbs.db",
		"Book/desktop.ini",
		"Book/config.local.yaml",
		"Book/config.yaml",
		"Book/secrets.yaml",
		".cache/index.db",
		".cache/index.db-wal",
		".cache/ai-cache/Book/001.md.json",
		"config.export.yaml",
		"exports/outline.txt",
	}
	for _, rel := range ignored {
		p := filepath.Join(ws, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("ignored"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _ = rem.PutObject(ctx, "test/"+rel, []byte("remote-ignored"))
	}
	validPath := filepath.Join(ws, "Book", "wiki", "rules.yaml")
	if err := os.MkdirAll(filepath.Dir(validPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(validPath, []byte("- id: r1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(ws, rem)
	eng.Prefix = "test"
	rep, err := eng.Sync(ctx)
	if err != nil {
		t.Fatalf("sync failed: %v", err)
	}
	if !slices.Equal(rep.Uploaded, []string{"Book/book.yaml", "Book/wiki/rules.yaml"}) {
		t.Fatalf("expected only book metadata and rules uploaded, got %+v", rep.Uploaded)
	}
	if len(rep.Downloaded) != 0 {
		t.Fatalf("expected 0 downloads for ignored remote keys, got %+v", rep.Downloaded)
	}
	if len(rep.Skipped) != len(ignored) {
		t.Fatalf("expected %d remote ignored keys skipped, got %d (%+v)", len(ignored), len(rep.Skipped), rep.Skipped)
	}
}

func TestSyncLargeAttachmentAndRulesRoundTrip(t *testing.T) {
	ctx := context.Background()
	source, target := t.TempDir(), t.TempDir()
	seedSyncBook(t, source)
	attachment := "Book/assets/reference.pdf"
	rules := "Book/wiki/rules.yaml"
	for key, data := range map[string][]byte{
		attachment: bytes.Repeat([]byte("PDF attachment..."), (32<<20)/len("PDF attachment...")+1),
		rules:      []byte("- id: r1\n  title: 创作规则\n"),
	} {
		name := filepath.Join(source, filepath.FromSlash(key))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	remote := newMemRemote()
	upload := NewEngine(source, remote)
	upload.Prefix = "test"
	if report, err := upload.Sync(ctx); err != nil || !slices.Contains(report.Uploaded, attachment) || !slices.Contains(report.Uploaded, rules) {
		t.Fatalf("upload failed: %+v, %v", report, err)
	}
	download := NewEngine(target, remote)
	download.Prefix = "test"
	if report, err := download.Sync(ctx); err != nil || !slices.Contains(report.Downloaded, attachment) || !slices.Contains(report.Downloaded, rules) {
		t.Fatalf("download failed: %+v, %v", report, err)
	}
	for _, key := range []string{attachment, rules} {
		actual, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(key)))
		if err != nil || !bytes.Equal(actual, remote.objs["test/"+key].data) {
			t.Fatalf("downloaded %s has incorrect content: %v", key, err)
		}
	}
	for _, workspace := range []string{source, target} {
		files, err := filepath.Glob(filepath.Join(workspace, ".cache", ".sync-object-*"))
		if err != nil || len(files) > 0 {
			t.Fatalf("transfer files remained: %v, %v", files, err)
		}
	}
}

func TestSyncPreservesUnrelatedDirectoryWithRemoteBookName(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	seedSyncBook(t, ws)
	notes := filepath.Join(ws, "exports", "local.txt")
	if err := os.Mkdir(filepath.Dir(notes), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(notes, []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	remote := newMemRemote()
	_, _ = remote.PutObject(ctx, "test/exports/book.yaml", []byte("title: Remote novel"))
	_, _ = remote.PutObject(ctx, "test/exports/local.txt", []byte("remote"))
	engine := NewEngine(ws, remote)
	engine.Prefix = "test"
	report, err := engine.Sync(ctx)
	if err == nil || !slices.Equal(report.Uploaded, []string{"Book/book.yaml"}) || len(report.Downloaded) != 0 {
		t.Fatalf("expected only the independent book to sync: %+v, %v", report, err)
	}
	if got, err := os.ReadFile(notes); err != nil || string(got) != "local" {
		t.Fatalf("unrelated notes were modified: %q, %v", got, err)
	}
}

type noDeleteRemote struct {
	*memRemote
	t *testing.T
}

func (r *noDeleteRemote) DeleteIfVersion(_ context.Context, key, _ string) error {
	r.t.Fatalf("unexpected DeleteIfVersion called for %s", key)
	return errors.New("unexpected delete")
}

func TestSyncBookHistoryUpdatesSingleFileWithoutRemoteDelete(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	rem := &noDeleteRemote{memRemote: newMemRemote(), t: t}
	if err := os.MkdirAll(filepath.Join(ws, "Book"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "Book", "book.yaml"), []byte("id: b1\ntitle: Book\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	hist := store.NewBookHistory(ws, 2)
	for _, body := range []string{"v1", "v2"} {
		time.Sleep(2 * time.Millisecond)
		if _, _, err := hist.CreateIfChanged("Book", "001.md", "save", body); err != nil {
			t.Fatal(err)
		}
	}

	eng := NewEngine(ws, rem)
	eng.Prefix = "test"
	rep1, err := eng.Sync(ctx)
	if err != nil {
		t.Fatalf("first sync failed: %v", err)
	}
	if !slices.Contains(rep1.Uploaded, "Book/history/001.md.json.gz") {
		t.Fatalf("expected history file uploaded, got %+v", rep1.Uploaded)
	}

	// Exceed MaxSnapshots (2) -> prunes oldest inside the same archive file, no DeleteIfVersion.
	for _, body := range []string{"v3", "v4"} {
		time.Sleep(2 * time.Millisecond)
		if _, _, err := hist.CreateIfChanged("Book", "001.md", "save", body); err != nil {
			t.Fatal(err)
		}
	}

	rep2, err := eng.Sync(ctx)
	if err != nil {
		t.Fatalf("second sync failed: %v", err)
	}
	if len(rep2.Uploaded) != 1 || rep2.Uploaded[0] != "Book/history/001.md.json.gz" {
		t.Fatalf("expected updated single history file uploaded, got %+v", rep2.Uploaded)
	}
	if len(rep2.Trashed) != 0 {
		t.Fatalf("expected no remote deletions, got %+v", rep2.Trashed)
	}

	// Sync down to a second workspace and verify capped history list.
	ws2 := t.TempDir()
	eng2 := NewEngine(ws2, rem)
	eng2.Prefix = "test"
	if _, err := eng2.Sync(ctx); err != nil {
		t.Fatalf("sync to ws2 failed: %v", err)
	}
	hist2 := store.NewBookHistory(ws2, 2)
	list, err := hist2.List("Book", "001.md")
	if err != nil || len(list) != 2 || list[0].Content != "v4" || list[1].Content != "v3" {
		t.Fatalf("unexpected synced history on ws2: %+v err=%v", list, err)
	}
}

package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestDownloadVerifiesChecksumFromRelease(t *testing.T) {
	payload := []byte("installer-bytes")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])
	assetName := "gowrite-0.3.0-darwin-arm64.dmg"

	mux := http.NewServeMux()
	var srvURL string
	mux.HandleFunc("/repos/gzp233/goWrite/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v0.3.0",
			"assets": []map[string]any{
				{"name": assetName, "browser_download_url": srvURL + "/download/" + assetName},
				{"name": "SHA256SUMS-macOS.txt", "browser_download_url": srvURL + "/sums"},
			},
		})
	})
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "<bogus>  some-other-file.zip\n"+hexSum+"  "+assetName+"\n")
	})
	mux.HandleFunc("/download/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	up := New("gzp233/goWrite")
	up.APIBaseURL = srv.URL
	up.GOOS = "darwin"
	up.GOARCH = "arm64"

	info, hasNew, err := up.Check(context.Background(), "v0.1.0")
	if err != nil || !hasNew {
		t.Fatalf("Check: %v", err)
	}
	if len(info.ChecksumURLs) != 1 {
		t.Fatalf("expected checksum asset discovered, got %+v", info.ChecksumURLs)
	}
	// SHA256 is unknown here: DownloadToStaging must fetch the checksum file.
	if _, err := up.DownloadToStaging(context.Background(), info, t.TempDir()); err != nil {
		t.Fatalf("DownloadToStaging should verify via SHA256SUMS: %v", err)
	}
}

func TestDownloadRefusedWhenChecksumMissingOrWrong(t *testing.T) {
	payload := []byte("installer-bytes")
	mux := http.NewServeMux()
	var srvURL string
	mux.HandleFunc("/repos/gzp233/goWrite/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v0.4.0",
			"assets": []map[string]any{
				{"name": "gowrite-0.4.0-darwin-arm64.dmg", "browser_download_url": srvURL + "/dl"},
				{"name": "SHA256SUMS-macOS.txt", "browser_download_url": srvURL + "/sums"},
			},
		})
	})
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
		// Wrong hash for the asset.
		_, _ = io.WriteString(w, "0000000000000000000000000000000000000000000000000000000000000000  gowrite-0.4.0-darwin-arm64.dmg\n")
	})
	mux.HandleFunc("/dl", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	up := New("gzp233/goWrite")
	up.APIBaseURL = srv.URL
	up.GOOS = "darwin"
	up.GOARCH = "arm64"
	info, hasNew, err := up.Check(context.Background(), "v0.1.0")
	if err != nil || !hasNew {
		t.Fatalf("Check: %v", err)
	}
	staging := t.TempDir()
	if _, err := up.DownloadToStaging(context.Background(), info, staging); err == nil {
		t.Fatalf("a checksum mismatch must fail the download")
	}
	entries, _ := os.ReadDir(staging)
	if len(entries) != 0 {
		t.Fatalf("nothing may be staged after a failed verification, got %v", entries)
	}
}

func TestDownloadRefusedWithoutAnyChecksumAsset(t *testing.T) {
	mux := http.NewServeMux()
	var srvURL string
	mux.HandleFunc("/repos/gzp233/goWrite/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v0.5.0",
			"assets": []map[string]any{
				{"name": "gowrite-0.5.0-darwin-arm64.dmg", "browser_download_url": srvURL + "/dl"},
			},
		})
	})
	mux.HandleFunc("/dl", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("x")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	up := New("gzp233/goWrite")
	up.APIBaseURL = srv.URL
	up.GOOS = "darwin"
	up.GOARCH = "arm64"
	info, _, err := up.Check(context.Background(), "v0.1.0")
	if err != nil || info == nil {
		t.Fatalf("Check: %v info=%+v", err, info)
	}
	if _, err := up.DownloadToStaging(context.Background(), info, t.TempDir()); err == nil {
		t.Fatalf("a release without checksums must not be downloaded unverified")
	}
}

func TestIsNewerVersion(t *testing.T) {
	if !IsNewerVersion("v0.2.0", "v0.1.0") {
		t.Fatalf("expected v0.2.0 > v0.1.0")
	}
	if IsNewerVersion("v0.1.0", "v0.1.0") {
		t.Fatalf("equal version must not be newer")
	}
	if IsNewerVersion("v0.1.9", "v0.2.0") {
		t.Fatalf("v0.1.9 must not be newer than v0.2.0")
	}
}

func TestCheckAndDownloadVerified(t *testing.T) {
	payload := []byte("fake-release-binary")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/gzp233/goWrite/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v0.2.0",
				"body":     "Release notes",
				"assets": []map[string]any{
					{
						"name":                 "goWrite-darwin-arm64.tar.gz",
						"browser_download_url": srvURL + "/download/goWrite-darwin-arm64.tar.gz",
					},
				},
			})
		case "/download/goWrite-darwin-arm64.tar.gz":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	up := New("gzp233/goWrite")
	up.APIBaseURL = srv.URL
	up.GOOS = "darwin"
	up.GOARCH = "arm64"

	info, hasNew, err := up.Check(context.Background(), "v0.1.0")
	if err != nil || !hasNew || info == nil {
		t.Fatalf("Check failed: hasNew=%v err=%v", hasNew, err)
	}
	info.SHA256 = hexSum

	dest, err := up.DownloadToStaging(context.Background(), info, t.TempDir())
	if err != nil {
		t.Fatalf("DownloadToStaging failed: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("downloaded payload mismatch: err=%v", err)
	}

	// Verify mygo build installer naming match
	dmgName, _ := matchPlatformAsset([]struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	}{
		{Name: "gowrite-0.2.0-amd64.dmg", BrowserDownloadURL: "https://example.com/amd64.dmg"},
		{Name: "gowrite-0.2.0-arm64.dmg", BrowserDownloadURL: "https://example.com/arm64.dmg"},
	}, "darwin", "arm64")
	if dmgName != "gowrite-0.2.0-arm64.dmg" {
		t.Fatalf("expected arm64 dmg match, got %q", dmgName)
	}

	exeName, _ := matchPlatformAsset([]struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	}{
		{Name: "gowrite-0.2.0-windows-amd64-portable.zip", BrowserDownloadURL: "https://example.com/zip"},
		{Name: "gowrite-setup-0.2.0-amd64.exe", BrowserDownloadURL: "https://example.com/setup.exe"},
	}, "windows", "amd64")
	if exeName != "gowrite-setup-0.2.0-amd64.exe" {
		t.Fatalf("expected windows setup.exe match, got %q", exeName)
	}
}

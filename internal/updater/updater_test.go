package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

func TestSignedUpdateDownload(t *testing.T) {
	const tag = "v0.3.0"
	const asset = "gowrite-0.3.0-arm64.dmg"
	payload := []byte("installer bytes")
	sum := sha256.Sum256(payload)
	valid := "# GoWrite " + tag + "\n" + hex.EncodeToString(sum[:]) + "  " + asset + "\n"
	for _, tc := range []struct {
		name, servedManifest          string
		signature, validPack, success bool
		retry                         bool
	}{
		{name: "verified installer", servedManifest: valid, signature: true, validPack: true, success: true},
		{name: "temporary service failure", servedManifest: valid, signature: true, validPack: true, success: true, retry: true},
		{name: "changed installer", servedManifest: valid, signature: true},
		{name: "changed checksum", servedManifest: valid + "# changed\n", signature: true, validPack: true},
		{name: "missing signature", servedManifest: valid, validPack: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pub, private, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			signature := ed25519.Sign(private, []byte(valid))
			var installerRequests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/gzp233/goWrite/releases/latest":
					base := "http://" + r.Host
					assets := []map[string]string{
						{"name": asset, "browser_download_url": base + "/installer"},
						{"name": "SHA256SUMS-macOS.txt", "browser_download_url": base + "/sums"},
					}
					if tc.signature {
						assets = append(assets, map[string]string{"name": "SHA256SUMS-macOS.txt.sig", "browser_download_url": base + "/signature"})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": assets})
				case "/sums":
					_, _ = fmt.Fprint(w, tc.servedManifest)
				case "/signature":
					_, _ = w.Write(signature)
				case "/installer":
					attempt := installerRequests.Add(1)
					if tc.retry && attempt == 1 {
						w.WriteHeader(http.StatusGatewayTimeout)
						return
					}
					if tc.validPack {
						_, _ = w.Write(payload)
					} else {
						_, _ = fmt.Fprint(w, "changed bytes")
					}
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			up := New("gzp233/goWrite")
			up.APIBaseURL, up.GOOS, up.GOARCH = srv.URL, "darwin", "arm64"
			up.verifyKey = pub
			info, hasNew, err := up.Check(context.Background(), "v0.1.0")
			if err != nil || !hasNew || info == nil || info.AssetName != asset {
				t.Fatalf("Check: hasNew=%v info=%+v err=%v", hasNew, info, err)
			}
			stage := t.TempDir()
			staged, err := up.Download(context.Background(), info, stage)
			if tc.success {
				if err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(staged.file)
				if err != nil || string(got) != string(payload) {
					t.Fatalf("bad staged installer: %q %v", got, err)
				}
				if tc.retry && installerRequests.Load() != 2 {
					t.Fatal("expected a single retry of the installer download")
				}
				return
			}
			if err == nil {
				t.Fatal("expected verification failure")
			}
			if entries, err := os.ReadDir(stage); err != nil || len(entries) != 0 {
				t.Fatalf("download failure left staged files: %v %v", entries, err)
			}
			if (tc.servedManifest != valid || !tc.signature) && installerRequests.Load() != 0 {
				t.Fatal("installer requested before the manifest was verified")
			}
		})
	}
}

func TestIsNewerVersion(t *testing.T) {
	if !IsNewerVersion("v0.2.0", "v0.1.0") {
		t.Fatal("expected v0.2.0 > v0.1.0")
	}
	if IsNewerVersion("v0.1.0", "v0.1.0") || IsNewerVersion("v0.1.9", "v0.2.0") {
		t.Fatal("expected equal and older versions to be rejected")
	}
}

func TestMatchPlatformInstaller(t *testing.T) {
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
	if exeName != "gowrite-0.2.0-windows-amd64-portable.zip" {
		t.Fatalf("expected Windows portable update archive, got %q", exeName)
	}
}

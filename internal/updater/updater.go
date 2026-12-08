package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const CurrentVersion = "v0.1.0"

type ReleaseInfo struct {
	Version      string
	ReleaseNotes string
	AssetName    string
	DownloadURL  string
	SHA256       string
	PublishedAt  string
}

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Body        string `json:"body"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// Updater checks GitHub Releases and stages verified updates.
type Updater struct {
	Repo       string
	APIBaseURL string
	Client     *http.Client
	GOOS       string
	GOARCH     string
}

func New(repo string) *Updater {
	if repo == "" {
		repo = "gzp233/goWrite"
	}
	return &Updater{
		Repo:       repo,
		APIBaseURL: "https://api.github.com",
		Client:     &http.Client{Timeout: 20 * time.Second},
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
	}
}

// Check queries GitHub Releases latest endpoint and returns ReleaseInfo if a newer semver exists.
func (u *Updater) Check(ctx context.Context, currentVersion string) (*ReleaseInfo, bool, error) {
	url := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(u.APIBaseURL, "/"), u.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "goWrite-Updater/1.0")

	client := u.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, false, fmt.Errorf("github releases status %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, false, err
	}
	if !IsNewerVersion(rel.TagName, currentVersion) {
		return nil, false, nil
	}

	info := &ReleaseInfo{
		Version:      rel.TagName,
		ReleaseNotes: rel.Body,
		PublishedAt:  rel.PublishedAt,
	}
	info.AssetName, info.DownloadURL = matchPlatformAsset(rel.Assets, u.GOOS, u.GOARCH)
	return info, true, nil
}

func matchPlatformAsset(assets []struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}, goos, goarch string) (string, string) {
	targetToken := fmt.Sprintf("%s-%s", goos, goarch)
	bestScore := 0
	var bestName, bestURL string

	for _, a := range assets {
		lower := strings.ToLower(a.Name)
		if strings.HasSuffix(lower, ".sha256") || strings.HasSuffix(lower, ".txt") {
			continue
		}
		score := 0
		switch {
		case strings.Contains(lower, targetToken):
			score = 4
		case goos == "darwin" && strings.HasSuffix(lower, ".dmg"):
			if strings.Contains(lower, goarch) {
				score = 5
			} else if strings.Contains(lower, "universal") || (!strings.Contains(lower, "arm64") && !strings.Contains(lower, "amd64")) {
				score = 3
			}
		case goos == "windows" && strings.HasSuffix(lower, ".exe"):
			if strings.Contains(lower, goarch) {
				score = 4
				if strings.Contains(lower, "setup") {
					score = 5
				}
			}
		case goos == "windows" && strings.HasSuffix(lower, ".zip") && strings.Contains(lower, "windows") && strings.Contains(lower, goarch):
			score = 2
		}
		if score > bestScore {
			bestScore = score
			bestName = a.Name
			bestURL = a.BrowserDownloadURL
		}
	}
	return bestName, bestURL
}

// DownloadToStaging downloads the release asset, optionally verifies SHA-256, and writes it atomically.
func (u *Updater) DownloadToStaging(ctx context.Context, info *ReleaseInfo, stagingDir string) (string, error) {
	if info == nil || info.DownloadURL == "" {
		return "", fmt.Errorf("no matching release asset for %s-%s", u.GOOS, u.GOARCH)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		return "", err
	}
	client := u.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("download status %d", resp.StatusCode)
	}

	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(stagingDir, info.AssetName)
	tmp := dest + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	gotHash := hex.EncodeToString(h.Sum(nil))
	if info.SHA256 != "" && !strings.EqualFold(gotHash, info.SHA256) {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("sha256 mismatch: got %s want %s", gotHash, info.SHA256)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// IsNewerVersion compares vX.Y.Z semver strings.
func IsNewerVersion(latest, current string) bool {
	l := parseSemver(latest)
	c := parseSemver(current)
	for i := 0; i < 3; i++ {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func parseSemver(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n, _ := strconv.Atoi(parts[i])
		out[i] = n
	}
	return out
}

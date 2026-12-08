package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	// ChecksumURLs point at the release's SHA256SUMS-*.txt assets. The
	// download path fetches them to learn the expected hash when it is not
	// already known, instead of silently skipping verification.
	ChecksumURLs []string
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
	for _, a := range rel.Assets {
		lower := strings.ToLower(a.Name)
		if strings.HasPrefix(lower, "sha256sums") && strings.HasSuffix(lower, ".txt") {
			info.ChecksumURLs = append(info.ChecksumURLs, a.BrowserDownloadURL)
		}
	}
	return info, true, nil
}

// resolveExpectedSHA256 returns the hash for info.AssetName, reading the
// release's SHA256SUMS assets when the hash is not already known. Verification
// is mandatory: an unverifiable download is refused rather than installed.
func (u *Updater) resolveExpectedSHA256(ctx context.Context, info *ReleaseInfo) (string, error) {
	if info.SHA256 != "" {
		return strings.ToLower(info.SHA256), nil
	}
	client := u.Client
	if client == nil {
		client = http.DefaultClient
	}
	var lastErr error
	for _, sumURL := range info.ChecksumURLs {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, sumURL, nil)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("checksum %s status %d", sumURL, resp.StatusCode)
			continue
		}
		if hash := parseChecksumFile(string(body), info.AssetName); hash != "" {
			info.SHA256 = hash
			return hash, nil
		}
		lastErr = fmt.Errorf("校验文件中没有 %s", info.AssetName)
	}
	if lastErr == nil {
		lastErr = errors.New("发布中缺少 SHA256SUMS 校验文件")
	}
	return "", fmt.Errorf("无法验证更新包完整性，已拒绝下载：%w", lastErr)
}

// parseChecksumFile finds the hash of fileName in `sha256sum` output
// ("<hex>  <name>" per line).
func parseChecksumFile(body, fileName string) string {
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == fileName || filepath.Base(name) == filepath.Base(fileName) {
			if len(fields[0]) == 64 {
				return strings.ToLower(fields[0])
			}
		}
	}
	return ""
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

// DownloadToStaging downloads the release asset, verifies its SHA-256 against
// the release checksums, and writes it atomically. A download that cannot be
// verified is deleted and refused.
func (u *Updater) DownloadToStaging(ctx context.Context, info *ReleaseInfo, stagingDir string) (string, error) {
	if info == nil || info.DownloadURL == "" {
		return "", fmt.Errorf("no matching release asset for %s-%s", u.GOOS, u.GOARCH)
	}
	expected, err := u.resolveExpectedSHA256(ctx, info)
	if err != nil {
		return "", err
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
	dest := filepath.Join(stagingDir, filepath.Base(info.AssetName))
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
	if !strings.EqualFold(gotHash, expected) {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("sha256 mismatch: got %s want %s", gotHash, expected)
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

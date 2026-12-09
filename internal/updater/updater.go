package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gzp233/goWrite/internal/netpolicy"
	"github.com/gzp233/goWrite/internal/store"
)

const CurrentVersion = "v0.1.1"

// releasePublicKey contains Base64-encoded Ed25519 SPKI DER pinned at build time.
var releasePublicKey string

var releaseTagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$`)

const maxInstallerBytes = 512 << 20

type ReleaseInfo struct {
	Version       string
	ReleaseNotes  string
	AssetName     string
	DownloadURL   string
	ChecksumURLs  []string
	signatureURLs map[string]string
	PublishedAt   string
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
	verifyKey  ed25519.PublicKey
}

func New(repo string) *Updater {
	if repo == "" {
		repo = "gzp233/goWrite"
	}
	var verifyKey ed25519.PublicKey
	if der, err := base64.StdEncoding.DecodeString(releasePublicKey); err == nil {
		if key, err := x509.ParsePKIXPublicKey(der); err == nil {
			verifyKey, _ = key.(ed25519.PublicKey)
		}
	}
	return &Updater{
		verifyKey:  verifyKey,
		Repo:       repo,
		APIBaseURL: "https://api.github.com",
		Client:     &http.Client{Timeout: 20 * time.Second},
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
	}
}

// Check queries GitHub Releases latest endpoint and returns ReleaseInfo if a newer semver exists.
func (u *Updater) Check(ctx context.Context, currentVersion string) (*ReleaseInfo, bool, error) {
	if !repoPattern.MatchString(u.Repo) {
		return nil, false, errors.New("GitHub 仓库名无效")
	}
	url := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(u.APIBaseURL, "/"), u.Repo)
	body, err := u.read(ctx, url, 4<<20)
	if err != nil {
		return nil, false, err
	}
	var rel githubRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, false, err
	}
	if !releaseTagPattern.MatchString(rel.TagName) {
		return nil, false, errors.New("GitHub 发布版本格式无效")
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
	urls := make(map[string]string, len(rel.Assets))
	for _, asset := range rel.Assets {
		urls[asset.Name] = asset.BrowserDownloadURL
	}
	info.signatureURLs = make(map[string]string)
	for _, asset := range rel.Assets {
		if strings.HasPrefix(asset.Name, "SHA256SUMS-") && strings.HasSuffix(asset.Name, ".txt") {
			info.ChecksumURLs = append(info.ChecksumURLs, asset.BrowserDownloadURL)
			info.signatureURLs[asset.BrowserDownloadURL] = urls[asset.Name+".sig"]
		}
	}
	return info, true, nil
}

func (u *Updater) get(ctx context.Context, address string) (*http.Response, error) {
	target, err := netpolicy.ParseURL(address)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GoWrite-Updater")
	if target.Hostname() == "api.github.com" {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	client := u.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	safe := *client
	safe.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || (target.Scheme == "https" && req.URL.Scheme != "https") {
			return errors.New("更新下载重定向无效")
		}
		_, err := netpolicy.ParseURL(req.URL.String())
		return err
	}
	resp, err := safe.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("更新服务返回 HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (u *Updater) read(ctx context.Context, address string, limit int64) ([]byte, error) {
	resp, err := u.get(ctx, address)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, errors.New("更新元数据超过大小限制")
	}
	return data, err
}

func (u *Updater) resolveExpectedSHA256(ctx context.Context, info *ReleaseInfo) (string, error) {
	if len(u.verifyKey) != ed25519.PublicKeySize {
		return "", errors.New("此构建未配置 GoWrite 更新验签公钥")
	}
	header := "# GoWrite " + info.Version + "\n"
	for _, url := range info.ChecksumURLs {
		signatureURL := info.signatureURLs[url]
		if signatureURL == "" {
			continue
		}
		sums, err := u.read(ctx, url, 1<<20)
		if err != nil || !strings.HasPrefix(string(sums), header) {
			continue
		}
		signature, err := u.read(ctx, signatureURL, ed25519.SignatureSize)
		if err != nil || !ed25519.Verify(u.verifyKey, sums, signature) {
			continue
		}
		if hash := parseChecksumFile(string(sums), info.AssetName); hash != "" {
			return hash, nil
		}
	}
	return "", errors.New("该版本缺少对应的有效签名校验清单")
}

func parseChecksumFile(body, fileName string) string {
	var match string
	for _, line := range strings.Split(body, "\n") {
		hash, name, ok := strings.Cut(line, "  ")
		if !ok || name != fileName {
			continue
		}
		decoded, err := hex.DecodeString(hash)
		if match != "" || err != nil || len(decoded) != sha256.Size {
			return ""
		}
		match = strings.ToLower(hash)
	}
	return match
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
		if !store.ValidComponent(a.Name) {
			continue
		}
		if (goos == "darwin" && !strings.HasSuffix(lower, ".dmg") && !strings.HasSuffix(lower, ".tar.gz")) ||
			(goos == "windows" && !strings.HasSuffix(lower, ".exe") && !strings.HasSuffix(lower, ".zip")) {
			continue
		}
		score := 0
		switch {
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
		case strings.Contains(lower, targetToken):
			score = 4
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
	if !releaseTagPattern.MatchString(info.Version) || !IsNewerVersion(info.Version, CurrentVersion) || !store.ValidComponent(info.AssetName) {
		return "", errors.New("更新包名称或版本无效")
	}
	expected, err := u.resolveExpectedSHA256(ctx, info)
	if err != nil {
		return "", err
	}
	resp, err := u.get(ctx, info.DownloadURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxInstallerBytes {
		return "", errors.New("更新包超过大小限制")
	}

	if err := os.MkdirAll(stagingDir, 0o700); err != nil {
		return "", err
	}
	dir, err := os.Lstat(stagingDir)
	if err != nil {
		return "", err
	}
	if !dir.IsDir() {
		return "", errors.New("更新缓存目录无效")
	}
	root, err := os.OpenRoot(stagingDir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	tmp := ".download-" + rand.Text() + ".tmp"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer root.Remove(tmp)
	h := sha256.New()
	count, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxInstallerBytes+1))
	if err := errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	if count > maxInstallerBytes {
		return "", errors.New("更新包超过大小限制")
	}
	if hex.EncodeToString(h.Sum(nil)) != expected {
		return "", errors.New("更新包 SHA-256 与已签名清单不一致")
	}
	if err := root.Rename(tmp, info.AssetName); err != nil {
		return "", err
	}
	return filepath.Join(stagingDir, info.AssetName), nil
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

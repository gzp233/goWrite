package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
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

const CurrentVersion = "v0.2.0"

// releasePublicKey contains Base64-encoded Ed25519 SPKI DER pinned at build time.
var releasePublicKey string

var releaseTagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$`)

const (
	maxInstallerBytes = 512 << 20
	metadataTimeout   = 20 * time.Second
	packageTimeout    = 3 * time.Minute
)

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
	return &Updater{
		verifyKey:  pinnedPublicKey(),
		Repo:       repo,
		APIBaseURL: "https://api.github.com",
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
	}
}

func pinnedPublicKey() ed25519.PublicKey {
	der, err := base64.StdEncoding.DecodeString(releasePublicKey)
	if err != nil {
		return nil
	}
	key, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil
	}
	publicKey, _ := key.(ed25519.PublicKey)
	return publicKey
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
	if info.DownloadURL == "" {
		return nil, false, fmt.Errorf("版本 %s 未提供此平台的自动更新包", info.Version)
	}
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

func (u *Updater) get(ctx context.Context, address string, timeout time.Duration) (*http.Response, error) {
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
		client = &http.Client{Timeout: timeout}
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
		return nil, updateHTTPError(resp.StatusCode)
	}
	return resp, nil
}

func (u *Updater) read(ctx context.Context, address string, limit int64) ([]byte, error) {
	resp, err := u.get(ctx, address, metadataTimeout)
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

type manifestProof struct {
	Manifest  []byte
	Signature []byte
}

func (p manifestProof) expectedSHA256(version, asset string, key ed25519.PublicKey) (string, error) {
	if len(key) != ed25519.PublicKeySize {
		return "", errors.New("此构建未配置 GoWrite 更新验签公钥")
	}
	if !ed25519.Verify(key, p.Manifest, p.Signature) ||
		!strings.HasPrefix(string(p.Manifest), "# GoWrite "+version+"\n") {
		return "", errors.New("更新清单签名无效")
	}
	if hash := parseChecksumFile(string(p.Manifest), asset); hash != "" {
		return hash, nil
	}
	return "", errors.New("签名清单中没有此更新包")
}

func (u *Updater) fetchProof(ctx context.Context, info *ReleaseInfo) (manifestProof, string, error) {
	if len(u.verifyKey) != ed25519.PublicKeySize {
		return manifestProof{}, "", errors.New("此构建未配置 GoWrite 更新验签公钥")
	}
	var readErr error
	for _, url := range info.ChecksumURLs {
		signatureURL := info.signatureURLs[url]
		if signatureURL == "" {
			continue
		}
		sums, err := u.read(ctx, url, 1<<20)
		if err != nil {
			readErr = err
			continue
		}
		signature, err := u.read(ctx, signatureURL, ed25519.SignatureSize)
		if err != nil {
			readErr = err
			continue
		}
		proof := manifestProof{Manifest: sums, Signature: signature}
		if hash, err := proof.expectedSHA256(info.Version, info.AssetName, u.verifyKey); err == nil {
			return proof, hash, nil
		}
	}
	if readErr != nil {
		return manifestProof{}, "", fmt.Errorf("无法下载更新签名清单: %w", readErr)
	}
	return manifestProof{}, "", errors.New("该版本缺少对应的有效签名校验清单")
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
		if !installablePackage(goos, lower) {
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

type updateHTTPError int

func (e updateHTTPError) Error() string { return fmt.Sprintf("更新服务返回 HTTP %d", e) }

func retryableDownload(err error) bool {
	var status updateHTTPError
	if errors.As(err, &status) {
		return status == http.StatusTooManyRequests || status == http.StatusBadGateway ||
			status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
	}
	var network net.Error
	return errors.Is(err, io.ErrUnexpectedEOF) || (errors.As(err, &network) && network.Timeout())
}

// StagedUpdate is a downloaded package and the signed proof used to verify it.
type StagedUpdate struct {
	Version string
	file    string
	proof   manifestProof
}

func installablePackage(goos, name string) bool {
	return (goos == "darwin" && strings.HasSuffix(name, ".dmg")) ||
		(goos == "windows" && strings.HasSuffix(name, ".zip"))
}

// Download verifies the signed manifest and the package before offering installation.
func (u *Updater) Download(ctx context.Context, info *ReleaseInfo, stagingDir string) (*StagedUpdate, error) {
	if info == nil || info.DownloadURL == "" {
		return nil, fmt.Errorf("没有适用于 %s-%s 的更新包", u.GOOS, u.GOARCH)
	}
	if !releaseTagPattern.MatchString(info.Version) || !IsNewerVersion(info.Version, CurrentVersion) ||
		!store.ValidComponent(info.AssetName) || !installablePackage(u.GOOS, strings.ToLower(info.AssetName)) {
		return nil, errors.New("更新包名称或版本无效")
	}
	proof, expected, err := u.fetchProof(ctx, info)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(stagingDir, 0o700); err != nil {
		return nil, err
	}
	dir, err := os.Lstat(stagingDir)
	if err != nil {
		return nil, err
	}
	if !dir.IsDir() {
		return nil, errors.New("更新缓存目录无效")
	}
	work, err := os.MkdirTemp(stagingDir, "download-")
	if err != nil {
		return nil, err
	}
	file := filepath.Join(work, info.AssetName)
	for attempt := 0; attempt < 2; attempt++ {
		err = u.downloadPackage(ctx, info.DownloadURL, file, expected)
		if err == nil {
			return &StagedUpdate{Version: info.Version, file: file, proof: proof}, nil
		}
		if ctx.Err() != nil || !retryableDownload(err) {
			break
		}
	}
	_ = os.RemoveAll(work)
	return nil, err
}

func (u *Updater) downloadPackage(ctx context.Context, address, file, expected string) error {
	resp, err := u.get(ctx, address, packageTimeout)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxInstallerBytes {
		return errors.New("更新包超过大小限制")
	}
	out, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			_ = os.Remove(file)
		}
	}()
	h := sha256.New()
	count, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(resp.Body, maxInstallerBytes+1))
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	if count > maxInstallerBytes {
		return errors.New("更新包超过大小限制")
	}
	if hex.EncodeToString(h.Sum(nil)) != expected {
		return errors.New("更新包 SHA-256 与已签名清单不一致")
	}
	success = true
	return nil
}

func (s *StagedUpdate) Discard() {
	if s != nil {
		_ = os.Remove(s.file)
		_ = os.Remove(filepath.Dir(s.file))
	}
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

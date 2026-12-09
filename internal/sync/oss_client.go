package sync

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/gzp233/goWrite/internal/netpolicy"
)

type RemoteObject struct {
	Key  string
	ETag string
	Size int64
}

// StorageClient abstracts object storage operations for OSS / S3 / R2.
type StorageClient interface {
	Scope() string
	ListObjects(ctx context.Context, prefix string) ([]RemoteObject, error)
	GetObject(ctx context.Context, key string) ([]byte, string, error)
	// An empty version means the object must not already exist.
	PutIfVersion(ctx context.Context, key string, data []byte, etag string) (string, error)
	DeleteIfVersion(ctx context.Context, key string, etag string) error
}

// ErrListingTruncated reports that a remote listing ended before every object
// was read. Callers must treat it as "incomplete input", never as deletions.
var ErrListingTruncated = errors.New("远端对象列表不完整（分页未读完），本轮同步已中止")

// S3Client implements AWS Signature V4 over REST for S3, Aliyun OSS (S3 endpoint), and Cloudflare R2.
type S3Client struct {
	Endpoint        string
	Bucket          string
	Region          string
	AccessKeyID     string
	AccessKeySecret string
	HTTPClient      *http.Client
	Now             func() time.Time
}

func NewS3Client(endpoint, bucket, region, ak, sk string) *S3Client {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint != "" && !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	if region == "" {
		region = "auto"
	}
	return &S3Client{
		Endpoint:        strings.TrimRight(endpoint, "/"),
		Bucket:          bucket,
		Region:          region,
		AccessKeyID:     ak,
		AccessKeySecret: sk,
		HTTPClient:      &http.Client{Timeout: 20 * time.Second},
		Now:             func() time.Time { return time.Now().UTC() },
	}
}

func (c *S3Client) Scope() string {
	return c.Endpoint + "/" + c.Bucket + "\n" + c.Region
}

func (c *S3Client) objectURL(key string, query url.Values) (string, error) {
	endpoint, err := netpolicy.ParseURL(c.Endpoint)
	if err != nil {
		return "", err
	}
	if endpoint.ForceQuery || endpoint.RawQuery != "" || strings.HasSuffix(endpoint.Host, ":") ||
		c.Bucket == "" || strings.ContainsFunc(c.Bucket, func(b rune) bool {
		return !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '-' || b == '.')
	}) {
		return "", errors.New("云存储服务端点或存储桶无效")
	}

	base := endpoint.String() + "/" + c.Bucket
	if bucket, ok := cosEndpointBucket(endpoint.Hostname()); ok {
		// COS requires bucket subdomains for newer buckets. A bucket endpoint
		// from the console already includes the bucket name.
		switch {
		case bucket == "":
			endpoint.Host = c.Bucket + "." + endpoint.Host
		case bucket != c.Bucket:
			return "", errors.New("腾讯云 COS 服务端点中的桶名与存储桶配置不一致")
		}
		if endpoint.Path != "" && endpoint.Path != "/" {
			return "", errors.New("腾讯云 COS 服务端点请填写域名，勿包含对象路径")
		}
		base = endpoint.Scheme + "://" + endpoint.Host
	}
	esc := escapeS3Path(key)
	if esc != "" {
		base += "/" + esc
	}
	if len(query) > 0 {
		base += "?" + query.Encode()
	}
	return base, nil
}

// cosEndpointBucket recognizes Tencent COS service domains. A regional
// endpoint has no bucket name in its host.
func cosEndpointBucket(host string) (string, bool) {
	service, ok := strings.CutSuffix(strings.ToLower(host), ".myqcloud.com")
	if !ok {
		return "", false
	}
	if region, ok := strings.CutPrefix(service, "cos."); ok {
		return "", region != "" && !strings.Contains(region, ".")
	}
	bucket, region, ok := strings.Cut(service, ".cos.")
	return bucket, ok && bucket != "" && region != "" && !strings.Contains(region, ".")
}

func escapeS3Path(key string) string {
	if key == "" {
		return ""
	}
	parts := strings.Split(strings.TrimLeft(key, "/"), "/")
	for i, p := range parts {
		parts[i] = awsURIEscape(p, false)
	}
	return strings.Join(parts, "/")
}

// awsURIEscape percent-encodes per AWS SigV4 rules: everything except the
// unreserved set A-Z a-z 0-9 - _ . ~ is escaped. url.PathEscape leaves '+' and
// '@' literal and url.QueryEscape turns a space into '+', both of which produce
// a signature the service rejects for keys like "断剑+指痕.md".
func awsURIEscape(s string, encodeSlash bool) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func (c *S3Client) doSigned(ctx context.Context, method, key string, query url.Values, body []byte) (*http.Response, error) {
	return c.doSignedWithCondition(ctx, method, key, query, body, "", "")
}

func (c *S3Client) doSignedWithCondition(ctx context.Context, method, key string, query url.Values, body []byte, condition, value string) (*http.Response, error) {
	fullURL, err := c.objectURL(key, query)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	now := c.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	sum := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(sum[:])

	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	if condition != "" {
		req.Header.Set(condition, value)
	}

	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalQuery := canonicalQueryString(query)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", req.URL.Host, payloadHash, amzDate)
	if condition != "" {
		signedHeaders = "host;" + condition + ";x-amz-content-sha256;x-amz-date"
		canonicalHeaders = fmt.Sprintf("host:%s\n%s:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", req.URL.Host, condition, value, payloadHash, amzDate)
	}
	canonicalRequest := strings.Join([]string{
		method, canonicalURI, canonicalQuery, canonicalHeaders, signedHeaders, payloadHash,
	}, "\n")

	crSum := sha256.Sum256([]byte(canonicalRequest))
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, c.Region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hex.EncodeToString(crSum[:]),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+c.AccessKeySecret), dateStamp)
	kRegion := hmacSHA256(kDate, c.Region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	auth := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.AccessKeyID, scope, signedHeaders, sig,
	)
	req.Header.Set("Authorization", auth)

	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return safeClient.Do(req)
}

func canonicalQueryString(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			// SigV4 requires %20 for spaces and the unreserved set unescaped,
			// which is neither QueryEscape's "+" nor PathEscape's rules.
			parts = append(parts, awsURIEscape(k, true)+"="+awsURIEscape(v, true))
		}
	}
	return strings.Join(parts, "&")
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write([]byte(data))
	return m.Sum(nil)
}

// ListObjects lists every object under prefix, following S3/OSS continuation
// tokens so a bucket larger than one page (1000 keys) is never mistaken for a
// bucket with missing objects.
func (c *S3Client) ListObjects(ctx context.Context, prefix string) ([]RemoteObject, error) {
	var out []RemoteObject
	token := ""
	for page := 0; page < 10000; page++ {
		q := url.Values{}
		q.Set("list-type", "2")
		if prefix != "" {
			q.Set("prefix", prefix)
		}
		if token != "" {
			q.Set("continuation-token", token)
		}
		resp, err := c.doSigned(ctx, http.MethodGet, "", q, nil)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
			resp.Body.Close()
			return nil, fmt.Errorf("s3 list status %d: %s", resp.StatusCode, string(b))
		}
		var parsed listBucketResult
		decodeErr := xml.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&parsed)
		resp.Body.Close()
		if decodeErr != nil {
			return nil, decodeErr
		}
		if len(out)+len(parsed.Contents) > maxSyncObjects {
			return nil, fmt.Errorf("云端对象数量超过同步限制: %w", ErrListingTruncated)
		}
		for _, item := range parsed.Contents {
			out = append(out, RemoteObject{
				Key:  item.Key,
				ETag: strings.Trim(item.ETag, `"`),
				Size: item.Size,
			})
		}
		if !parsed.IsTruncated {
			return out, nil
		}
		if parsed.NextContinuationToken == "" || parsed.NextContinuationToken == token {
			return nil, ErrListingTruncated
		}
		token = parsed.NextContinuationToken
	}
	return nil, ErrListingTruncated
}

type listBucketResult struct {
	XMLName  xml.Name `xml:"ListBucketResult"`
	Contents []struct {
		Key  string `xml:"Key"`
		ETag string `xml:"ETag"`
		Size int64  `xml:"Size"`
	} `xml:"Contents"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

func (c *S3Client) GetObject(ctx context.Context, key string) ([]byte, string, error) {
	resp, err := c.doSigned(ctx, http.MethodGet, key, nil, nil)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, "", fmt.Errorf("s3 get %s status %d: %s", key, resp.StatusCode, string(b))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxObjectBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxObjectBytes {
		return nil, "", fmt.Errorf("云端对象超过 %d 字节", maxObjectBytes)
	}
	return data, strings.Trim(resp.Header.Get("ETag"), `"`), nil
}

func (c *S3Client) PutIfVersion(ctx context.Context, key string, data []byte, etag string) (string, error) {
	condition, value := "if-none-match", "*"
	if etag != "" {
		condition, value = "if-match", quoteETag(etag)
	}
	resp, err := c.doSignedWithCondition(ctx, http.MethodPut, key, nil, data, condition, value)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("s3 put %s status %d: %s", key, resp.StatusCode, string(b))
	}
	return strings.Trim(resp.Header.Get("ETag"), `"`), nil
}

func (c *S3Client) DeleteIfVersion(ctx context.Context, key string, etag string) error {
	if etag == "" {
		return errors.New("无法删除没有 ETag 的对象")
	}
	endpoint, err := url.Parse(c.Endpoint)
	if err != nil {
		return err
	}
	host := strings.ToLower(endpoint.Hostname())
	_, isCOS := cosEndpointBucket(host)
	// COS's S3-compatible bucket API, like Amazon S3, rejects an If-Match
	// DELETE with 412 when the ETag differs. Some other services ignore it.
	if !isCOS && !strings.HasSuffix(host, ".amazonaws.com") && !strings.HasSuffix(host, ".amazonaws.com.cn") {
		return errors.New("此云端服务的条件删除未获验证，云端原对象已保留")
	}
	resp, err := c.doSignedWithCondition(ctx, http.MethodDelete, key, nil, nil, "if-match", quoteETag(etag))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusPreconditionFailed {
		return errors.New("云端对象在同步期间已更新，原对象已保留")
	}
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("s3 delete %s status %d: %s", key, resp.StatusCode, string(b))
	}
	return nil
}

func quoteETag(etag string) string {
	return "\"" + etag + "\""
}

package netpolicy

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// ParseURL requires TLS except for explicitly configured loopback services.
func ParseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("服务地址无效")
	}
	host := u.Hostname()
	loopback := strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return nil, errors.New("服务地址必须使用 HTTPS")
	}
	return u, nil
}

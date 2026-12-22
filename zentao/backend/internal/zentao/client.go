package zentao

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config is everything one connection needs. Secrets stay in this struct and
// never reach logs, RPC results or the UI.
type Config struct {
	Scheme        string
	Host          string
	Port          int
	BasePath      string
	AuthMode      string // "cookie" / "password" / "sso"
	SessionCookie string
	// SSOPortal 是登录中心地址；AuthMode=sso 时用它换新的 zentaosid。
	SSOPortal          string
	Username           string
	Password           string
	RequestTimeout     time.Duration
	ConnectTimeout     time.Duration
	KeepAliveInterval  time.Duration
	InsecureSkipVerify bool
	ReadOnly           bool
	PageSize           int
}

// Client talks to one ZenTao instance.
type Client struct {
	base *url.URL
	cfg  Config
	http *http.Client

	// 会话 Cookie 是可变状态：SSO 登录会把换到的新值放进来。
	mu            sync.RWMutex
	sessionCookie string
}

// NewClient builds the base URL from a connection config.
func NewClient(cfg Config) (*Client, error) {
	scheme := cfg.Scheme
	if scheme == "" {
		scheme = "https"
	}
	if cfg.Host == "" || strings.ContainsAny(cfg.Host, "/@?#\\ \r\n") || cfg.Port < 0 || cfg.Port > 65535 {
		return nil, fmt.Errorf("%w: 连接地址无效", ErrInvalidParam)
	}
	if strings.ContainsAny(cfg.BasePath, "?#\\") || strings.Contains(cfg.BasePath, "..") {
		return nil, fmt.Errorf("%w: 上下文路径无效", ErrInvalidParam)
	}
	if cfg.AuthMode != "sso" && cfg.AuthMode != "cookie" && cfg.AuthMode != "password" {
		return nil, fmt.Errorf("%w: 不支持的登录方式", ErrInvalidParam)
	}
	if strings.ContainsAny(cfg.SessionCookie, "\r\n") {
		return nil, fmt.Errorf("%w: 会话 Cookie 无效", ErrInvalidParam)
	}
	port := cfg.Port
	if port == 0 {
		if scheme == "http" {
			port = 80
		} else {
			port = 443
		}
	}
	base := scheme + "://" + net.JoinHostPort(strings.Trim(cfg.Host, "[]"), strconv.Itoa(port)) + normaliseBasePath(cfg.BasePath)
	return NewClientFromURL(base, cfg)
}

// BaseURL 是连接的根地址（scheme://host[:port]/basePath）。禅道返回的站内链接
// 是相对路径，界面要用它还原成绝对地址才能交给宿主打开。
func (c Config) BaseURL() string {
	scheme := c.Scheme
	if scheme == "" {
		scheme = "https"
	}
	port := c.Port
	if port == 0 {
		if scheme == "http" {
			port = 80
		} else {
			port = 443
		}
	}
	host := c.Host
	if (scheme == "https" && port == 443) || (scheme == "http" && port == 80) {
		return scheme + "://" + host + normaliseBasePath(c.BasePath)
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port)) + normaliseBasePath(c.BasePath)
}

// NewClientFromURL pins the base URL directly (tests and dev hosts).
func NewClientFromURL(base string, cfg Config) (*Client, error) {
	parsed, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConfig, err)
	}
	if (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, fmt.Errorf("%w: base url needs scheme and host", ErrConfig)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConfig, err)
	}
	timeout := cfg.RequestTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	if cfg.InsecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in for self-signed intranet certs
	}
	return &Client{
		base: parsed,
		cfg:  cfg,
		http: &http.Client{Jar: jar, Timeout: timeout, Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		sessionCookie: cfg.SessionCookie,
	}, nil
}

func normaliseBasePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" || path == "/" {
		return ""
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return strings.TrimRight(path, "/")
}

// Base returns the normalised base URL without credentials.
func (c *Client) Base() string { return c.base.String() }

func (c *Client) urlFor(path string) string {
	clone := *c.base
	clone.RawQuery = ""
	trimmed := strings.TrimLeft(path, "/")
	if index := strings.IndexByte(trimmed, '?'); index >= 0 {
		clone.Path = strings.TrimRight(c.base.Path, "/") + "/" + trimmed[:index]
		clone.RawQuery = trimmed[index+1:]
		return clone.String()
	}
	clone.Path = strings.TrimRight(c.base.Path, "/") + "/" + trimmed
	return clone.String()
}

// Get fetches a PATH_INFO path such as "bug-view-24377.json".
func (c *Client) Get(ctx context.Context, path string) (json.RawMessage, error) {
	body, err := c.getRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	return DecodeEnvelope(body)
}

// GetHTML fetches a server-rendered page (used to read the user's default
// product from the QA workspace, which is cookie-driven on the web).
func (c *Client) GetHTML(ctx context.Context, path string) ([]byte, error) {
	return c.getRaw(ctx, path)
}

func (c *Client) getRaw(ctx context.Context, path string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.urlFor(path), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConfig, err)
	}
	request.Header.Set("Accept", "application/json, text/plain, */*")
	request.Header.Set("X-Requested-With", "XMLHttpRequest")
	c.addSessionCookie(request)
	return c.do(request)
}

// PostForm posts a form body and decodes the JSON view response.
func (c *Client) PostForm(ctx context.Context, path string, form url.Values) (json.RawMessage, error) {
	body, err := c.postFormRaw(ctx, path, form)
	if err != nil {
		return nil, err
	}
	return DecodeEnvelope(body)
}

func (c *Client) postFormRaw(ctx context.Context, path string, form url.Values) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.urlFor(path), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConfig, err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("X-Requested-With", "XMLHttpRequest")
	request.Header.Set("Referer", c.urlFor(strings.SplitN(path, "?", 2)[0]))
	c.addSessionCookie(request)
	return c.do(request)
}

// currentCookie 返回当前有效的会话 Cookie（可能来自连接配置，也可能是 SSO 刚换到的）。
func (c *Client) currentCookie() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sessionCookie
}

func (c *Client) setSessionCookie(value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessionCookie = value
}

func (c *Client) addSessionCookie(request *http.Request) {
	cookie := c.currentCookie()
	if cookie == "" {
		return
	}
	// Accept both the bare session id and a pasted "zentaosid=..." pair
	// (DevTools copies either shape depending on what the user selects).
	if strings.Contains(cookie, "=") {
		request.Header.Set("Cookie", strings.TrimSpace(cookie))
		return
	}
	request.AddCookie(&http.Cookie{Name: "zentaosid", Value: cookie})
}

func (c *Client) do(request *http.Request) ([]byte, error) {
	response, err := c.http.Do(request)
	if err != nil {
		return nil, classifyTransportError(err)
	}
	defer response.Body.Close()
	if request.Method == http.MethodPost && strings.HasSuffix(request.URL.Path, "/user-login.json") && response.StatusCode < 400 {
		if id := responseSession(response); id != "" {
			c.setSessionCookie(id)
		}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	switch {
	case response.StatusCode == http.StatusUnauthorized:
		return nil, ErrLoginRequired
	case response.StatusCode >= 300 && response.StatusCode < 400:
		// Password login may set the session on the redirect itself.
		if request.Method == http.MethodPost && strings.HasSuffix(request.URL.Path, "/user-login.json") {
			return body, nil
		}
		if request.Method == http.MethodPost {
			return nil, fmt.Errorf("%w: HTTP %d 跳转，请核对请求结果", ErrUpstream, response.StatusCode)
		}
		return nil, ErrLoginRequired
	case response.StatusCode == http.StatusForbidden:
		return nil, ErrForbidden
	case response.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case response.StatusCode >= 400:
		return nil, fmt.Errorf("%w: http %d", ErrUpstream, response.StatusCode)
	}
	if bytes.Contains(body, []byte("user-deny")) {
		return nil, ErrForbidden
	}
	return body, nil
}

func classifyTransportError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: %v", ErrTimeout, err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("%w: %v", ErrTimeout, err)
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return fmt.Errorf("%w: %v", ErrConfig, err)
	}
	return fmt.Errorf("%w: %v", ErrConfig, err)
}

// postEncoded 提交一张回放表单：按表单 enctype 选择 multipart 或 urlencoded。
func (c *Client) postEncoded(ctx context.Context, path, contentType string, body []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.urlFor(path), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConfig, err)
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("X-Requested-With", "XMLHttpRequest")
	request.Header.Set("Referer", c.urlFor(strings.SplitN(path, "?", 2)[0]))
	c.addSessionCookie(request)
	return c.do(request)
}

// GetBinary 直接取一张图片/附件，返回内容与 Content-Type。
func (c *Client) GetBinary(ctx context.Context, path string) ([]byte, string, error) {
	target := c.urlFor(path)
	if strings.HasPrefix(path, "/") {
		clone := *c.base
		clone.Path = path
		clone.RawQuery = ""
		target = clone.String()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrConfig, err)
	}
	request.Header.Set("Referer", c.urlFor(""))
	c.addSessionCookie(request)
	response, err := c.http.Do(request)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return nil, "", ErrLoginRequired
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, "", fmt.Errorf("%w: HTTP %d", ErrUpstream, response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	return data, response.Header.Get("Content-Type"), nil
}

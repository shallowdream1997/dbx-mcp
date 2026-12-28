package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type object = map[string]any

func record(v any) object      { m, _ := v.(object); return m }
func array(v any) []any        { a, _ := v.([]any); return a }
func stringValue(v any) string { s, _ := v.(string); return s }

// YApi identifiers are positive integers, also used as JavaScript numbers by its web UI.
func number(v any) int64 {
	var s string
	switch v := v.(type) {
	case int64:
		s = strconv.FormatInt(v, 10)
	case int:
		s = strconv.Itoa(v)
	case json.Number:
		s = v.String()
	case string:
		s = v
	default:
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 1 || n > 1<<53-1 {
		return 0
	}
	return n
}

type config struct {
	base, email, password string
	group                 int64
	readOnly              bool
}

func configuration(connection object) (config, error) {
	fields := record(connection["external_config"])
	rawURL := strings.TrimSpace(stringValue(fields["group_url"]))
	const groupMarker = "/group/"
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return config{}, errors.New("请填写完整的 YApi 分组网址，如 https://yapi.example.org/group/1")
	}
	path := strings.TrimRight(u.Path, "/")
	cut := strings.LastIndex(path, groupMarker)
	if cut < 0 || number(path[cut+len(groupMarker):]) == 0 {
		return config{}, errors.New("分组地址应以 /group/数字 结尾")
	}
	group := number(path[cut+len(groupMarker):])
	u.Path, u.RawPath, u.RawQuery, u.Fragment, u.ForceQuery = path[:cut], "", "", "", false
	password := stringValue(record(connection["connection_secrets"])["password"])
	if password == "" {
		password = stringValue(connection["password"])
	}
	cfg := config{base: u.String(), group: group, email: strings.TrimSpace(stringValue(connection["username"])), password: password}
	if cfg.email == "" || cfg.password == "" {
		return config{}, errors.New("请在 DBX 连接中填写 YApi 邮箱和密码")
	}
	for _, src := range []object{connection, fields} {
		for _, key := range []string{"read_only", "readOnly"} {
			if value := src[key]; value != nil {
				ro, err := strconv.ParseBool(fmt.Sprint(value))
				if err != nil {
					return config{}, errors.New("只读连接设置无效")
				}
				cfg.readOnly = cfg.readOnly || ro
			}
		}
	}
	return cfg, nil
}

type client struct {
	uid            int64
	grants         *mcpPolicy
	mcpID, mcpName string
	cfg            config
	http           *http.Client
}

func newClient(cfg config) *client {
	jar, _ := cookiejar.New(nil)
	return &client{cfg: cfg, http: &http.Client{
		Jar: jar, Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

var expired = errors.New("YApi 登录已过期")

func (c *client) request(method, path string, query url.Values, payload object) (any, error) {
	endpoint := c.cfg.base + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		return nil, errors.New("YApi 服务地址无效")
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("无法完成 YApi 请求，请检查网络、证书和服务地址")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return nil, expired
	}
	if res.StatusCode/100 != 2 {
		return nil, fmt.Errorf("YApi %s 返回 HTTP %d", path, res.StatusCode)
	}
	const maxBody = 32 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(raw) > maxBody {
		return nil, errors.New("YApi 响应不完整或超过 32 MiB")
	}
	var envelope struct {
		Errcode *int
		Errmsg  string
		Data    any
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&envelope) != nil || envelope.Errcode == nil {
		return nil, errors.New("服务未返回 YApi API 响应，请检查分组地址和登录方式")
	}
	if *envelope.Errcode == 40011 {
		return nil, expired
	}
	if *envelope.Errcode != 0 {
		if path == "/api/user/login" {
			return nil, fmt.Errorf("YApi 登录失败（%d），请检查邮箱和密码", *envelope.Errcode)
		}
		return nil, &apiError{*envelope.Errcode, envelope.Errmsg}
	}
	return envelope.Data, nil
}

type apiError struct {
	code    int
	message string
}

func (e *apiError) Error() string { return fmt.Sprintf("YApi（%d）%.300s", e.code, e.message) }

func (c *client) login() error {
	v, err := c.request(http.MethodPost, "/api/user/login", nil, object{"email": c.cfg.email, "password": c.cfg.password})
	c.uid = number(record(v)["_id"])
	if c.uid == 0 {
		c.uid = number(record(v)["uid"])
	}
	return err
}

func (c *client) get(path, key string, id int64) (any, error) {
	query := url.Values{}
	if key != "" {
		query.Set(key, strconv.FormatInt(id, 10))
	}
	return c.query(path, query)
}

func (c *client) query(path string, query url.Values) (any, error) {
	v, err := c.request(http.MethodGet, path, query, nil)
	if errors.Is(err, expired) {
		if err = c.login(); err == nil {
			return c.request(http.MethodGet, path, query, nil)
		}
	}
	return v, err
}

func (c *client) write(path string, body object) (any, error) {
	if c.cfg.readOnly {
		return nil, errors.New("此 YApi 连接为只读")
	}
	if c.mcpID != "" {
		if err := c.authorizeMCP(c.mcpID, c.mcpName); err != nil {
			return nil, err
		}
	}
	v, err := c.request(http.MethodPost, path, nil, body)
	var rejected *apiError
	if err != nil && !errors.As(err, &rejected) && !errors.Is(err, expired) {
		return nil, fmt.Errorf("%w。写入结果待核对，请先刷新 YApi 文档", err)
	}
	return v, err
}

package app

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"

	"zentao/backend/internal/zentao"
)

type connectionPayload struct {
	Connection struct {
		ID                string         `json:"id"`
		Host              string         `json:"host"`
		Port              int            `json:"port"`
		Username          string         `json:"username"`
		Password          string         `json:"password"`
		ExternalConfig    map[string]any `json:"external_config"`
		ConnectionSecrets map[string]any `json:"connection_secrets"`
		Secrets           map[string]any `json:"secrets"`
	} `json:"connection"`
	Runtime *struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	} `json:"runtime"`
}

func (payload *connectionPayload) config() zentao.Config {
	external := payload.Connection.ExternalConfig
	if external == nil {
		external = map[string]any{}
	}
	host := payload.Connection.Host
	port := payload.Connection.Port
	if payload.Runtime != nil {
		if payload.Runtime.Host != "" {
			host = payload.Runtime.Host
		}
		if payload.Runtime.Port != 0 {
			port = payload.Runtime.Port
		}
	}
	scheme := stringValue(external["scheme"])
	if scheme == "" {
		scheme = "https"
	}
	basePath := "/pro"
	if raw, ok := external["base_path"]; ok {
		basePath = stringValue(raw)
	}
	authMode := "sso"
	if raw, ok := external["auth_mode"]; ok {
		authMode = stringValue(raw)
	}
	password := payload.Connection.Password
	if password == "" {
		password = stringValue(payload.Connection.ConnectionSecrets["password"])
	}
	cookie := stringValue(payload.Connection.ConnectionSecrets["session_cookie"])
	if cookie == "" {
		cookie = stringValue(payload.Connection.Secrets["session_cookie"])
	}
	requestTimeout := intValue(external["request_timeout_secs"])
	if requestTimeout <= 0 {
		requestTimeout = 30
	}
	connectTimeout := intValue(external["connect_timeout_secs"])
	if connectTimeout <= 0 {
		connectTimeout = 20
	}
	pageSize := intValue(external["page_size"])
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 100 {
		pageSize = 100
	}
	keepAlive := 300
	if raw, ok := external["keep_alive_secs"]; ok {
		keepAlive = intValue(raw)
	}
	if keepAlive < 0 {
		keepAlive = 0
	}
	// SSO 免密登录要打登录中心，门户地址可覆盖（内网环境可能不同名）。
	ssoPortal := stringValue(external["sso_portal"])
	if ssoPortal == "" {
		ssoPortal = zentao.DefaultSSOPortal
	}

	// 只读模式默认关闭：连接表单未给出该项时按可写处理（工作台与 MCP 的写工具
	// 仍各自受宿主授权约束）。
	readOnly := false
	if value, ok := external["read_only"]; ok {
		readOnly = boolValue(value)
	}
	return zentao.Config{
		Scheme:             scheme,
		Host:               host,
		Port:               port,
		BasePath:           basePath,
		AuthMode:           authMode,
		SSOPortal:          ssoPortal,
		SessionCookie:      cookie,
		Username:           payload.Connection.Username,
		Password:           password,
		RequestTimeout:     time.Duration(requestTimeout) * time.Second,
		ConnectTimeout:     time.Duration(connectTimeout) * time.Second,
		KeepAliveInterval:  time.Duration(keepAlive) * time.Second,
		InsecureSkipVerify: boolValue(external["insecure_skip_verify"]),
		ReadOnly:           readOnly,
		PageSize:           pageSize,
	}
}

func decodeConnection(params json.RawMessage) (*connectionPayload, *dbxpluginsdk.PluginError) {
	var payload connectionPayload
	if err := json.Unmarshal(params, &payload); err != nil {
		return nil, invalidParams("连接参数无法解析")
	}
	if payload.Connection.ID == "" {
		return nil, invalidParams("缺少 connection.id")
	}
	return &payload, nil
}

func (h *Handler) connectionTest(params json.RawMessage) (any, *dbxpluginsdk.PluginError) {
	payload, pluginErr := decodeConnection(params)
	if pluginErr != nil {
		return nil, pluginErr
	}
	cfg := payload.config()
	client, err := zentao.NewClient(cfg)
	if err != nil {
		return nil, toPluginError(err)
	}
	user, err := loginWithTimeout(client, cfg.ConnectTimeout)
	if err != nil {
		return nil, toPluginError(err)
	}
	return map[string]any{"success": true, "message": "登录成功（" + displayUser(user) + "）"}, nil
}

func (h *Handler) connectionConnect(params json.RawMessage) (any, *dbxpluginsdk.PluginError) {
	payload, pluginErr := decodeConnection(params)
	if pluginErr != nil {
		return nil, pluginErr
	}
	lock := h.connectionMutex(payload.Connection.ID)
	lock.Lock()
	defer lock.Unlock()
	cfg := payload.config()
	client, err := zentao.NewClient(cfg)
	if err != nil {
		return nil, toPluginError(err)
	}
	user, err := loginWithTimeout(client, cfg.ConnectTimeout)
	if err != nil {
		return nil, toPluginError(err)
	}
	session := &zentao.Session{Client: client, Config: cfg, User: user}
	session.StartKeepAlive(cfg.KeepAliveInterval)
	h.store.Put(payload.Connection.ID, session)
	return map[string]any{"success": true}, nil
}

func (h *Handler) connectionDisconnect(params json.RawMessage) (any, *dbxpluginsdk.PluginError) {
	payload, pluginErr := decodeConnection(params)
	if pluginErr != nil {
		return nil, pluginErr
	}
	lock := h.connectionMutex(payload.Connection.ID)
	lock.Lock()
	defer lock.Unlock()
	h.store.Delete(payload.Connection.ID)
	return map[string]any{"success": true}, nil
}

func (h *Handler) session(connectionID string) (*zentao.Session, *dbxpluginsdk.PluginError) {
	if connectionID == "" {
		return nil, invalidParams("缺少 connectionId")
	}
	session, ok := h.store.Get(connectionID)
	if !ok {
		return nil, authRequired("禅道会话不存在或已断开，请重新连接")
	}
	return session, nil
}

func loginWithTimeout(client *zentao.Client, timeout time.Duration) (zentao.User, error) {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return client.Login(ctx)
}

func displayUser(user zentao.User) string {
	if user.RealName != "" {
		return user.RealName
	}
	return user.Account
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func intValue(value any) int {
	switch typed := value.(type) {
	case json.Number:
		parsed, _ := typed.Int64()
		return int(parsed)
	case float64:
		return int(typed)
	case string:
		parsed, _ := strconv.Atoi(strings.TrimSpace(typed))
		return parsed
	case bool:
		if typed {
			return 1
		}
		return 0
	default:
		return 0
	}
}

func boolValue(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return typed == "true" || typed == "1" || typed == "on"
	case float64:
		return typed != 0
	default:
		return false
	}
}

package app

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"

	"zentao/backend/internal/zentao"
)

// Handler routes every sidecar method: connection lifecycle, read RPCs and MCP.
type Handler struct {
	store           *zentao.Store
	connectionLocks sync.Map
}

func New() *Handler { return &Handler{store: zentao.NewStore()} }

func (h *Handler) connectionMutex(id string) *sync.Mutex {
	lock, _ := h.connectionLocks.LoadOrStore(id, new(sync.Mutex))
	return lock.(*sync.Mutex)
}

func (h *Handler) Handle(
	_ dbxpluginsdk.RequestContext,
	method string,
	params json.RawMessage,
	_ *dbxpluginsdk.Emitter,
) (any, *dbxpluginsdk.PluginError) {
	switch method {
	case "connection/test":
		return h.connectionTest(params)
	case "connection/connect":
		return h.connectionConnect(params)
	case "connection/disconnect":
		return h.connectionDisconnect(params)
	case "mcp/tools":
		return h.mcpTools(), nil
	case "mcp/call":
		return h.mcpCall(params)
	case "mcp/settings/get", "mcp/settings/set", "zentao/audit":
		return h.mcpSettings(method, params)
	}
	if strings.HasPrefix(method, "zentao/") {
		switch method {
		case "zentao/bug/create", "zentao/bug/resolve", "zentao/bug/close", "zentao/bug/assign",
			"zentao/bug/edit", "zentao/bug/confirm",
			"zentao/testtask/create", "zentao/testtask/edit",
			"zentao/testtask/start", "zentao/testtask/block", "zentao/testtask/close", "zentao/testtask/activate",
			"zentao/story/create", "zentao/build/create", "zentao/build/link-stories":
			return h.writeRPC(method, params)
		}
		return h.readRPC(method, params)
	}
	return nil, dbxpluginsdk.MethodNotFound(method)
}

func invalidParams(message string) *dbxpluginsdk.PluginError {
	return dbxpluginsdk.NewError(-32602, "invalid_params: "+message)
}

func authRequired(message string) *dbxpluginsdk.PluginError {
	return dbxpluginsdk.NewError(-32000, "auth_required: "+message)
}

// optionalID rejects malformed identifiers instead of silently treating them
// as "no filter". An explicit 0 still means "no filter".
func optionalID(values map[string]any, key string) (int, *dbxpluginsdk.PluginError) {
	raw, ok := values[key]
	if !ok || raw == nil {
		return 0, nil
	}
	switch typed := raw.(type) {
	case float64:
		if typed < 0 || typed != float64(int64(typed)) {
			return 0, invalidParams(key + " 必须是正整数")
		}
		return int(typed), nil
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil || parsed < 0 {
			return 0, invalidParams(key + " 必须是正整数")
		}
		return int(parsed), nil
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil || parsed < 0 {
			return 0, invalidParams(key + " 必须是正整数")
		}
		return parsed, nil
	case int:
		if typed < 0 {
			return 0, invalidParams(key + " 必须是正整数")
		}
		return typed, nil
	default:
		return 0, invalidParams(key + " 必须是正整数")
	}
}

func toPluginError(err error) *dbxpluginsdk.PluginError {
	kind := "upstream_error"
	code := -32000
	detail := err.Error()
	switch {
	case errors.Is(err, zentao.ErrLoginRequired):
		kind = "auth_required"
	case errors.Is(err, zentao.ErrForbidden):
		kind = "forbidden"
	case errors.Is(err, zentao.ErrNotFound):
		kind = "not_found"
		code = -32001
	case errors.Is(err, zentao.ErrConfig):
		kind = "invalid_config"
	case errors.Is(err, zentao.ErrInvalidParam):
		kind = "invalid_params"
		code = -32602
	case errors.Is(err, zentao.ErrTimeout):
		kind = "timeout"
	}
	// Drop the sentinel prefix so the message reads "kind: detail".
	for _, prefix := range []string{"login required: ", "forbidden: ", "not found: ", "invalid config: ", "invalid param: ", "upstream error: ", "timeout: "} {
		detail = strings.TrimPrefix(detail, prefix)
	}
	defaults := map[string]string{
		"auth_required":  "禅道会话已失效，请重新连接",
		"forbidden":      "当前账号无权执行该操作",
		"not_found":      "数据不存在",
		"invalid_config": "连接配置有误",
		"invalid_params": "请求参数不合法",
		"timeout":        "请求超时",
		"upstream_error": "禅道返回异常",
	}
	if detail == "" || detail == kind || detail == strings.ReplaceAll(kind, "_", " ") {
		detail = defaults[kind]
	}
	return dbxpluginsdk.NewError(code, kind+": "+detail)
}

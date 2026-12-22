package app

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

// 每个连接一份 MCP 权限策略与调用记录，存在插件数据目录里。
// UI 与 MCP 可能是两个 sidecar 进程，因此落盘而不是只放内存。
type mcpPolicy struct {
	Enabled      bool     `json:"enabled"`
	AllowedTools []string `json:"allowedTools"`
	Revision     uint64   `json:"revision"`
}

type auditEntry struct {
	Time    int64  `json:"time"`
	Tool    string `json:"tool"`
	Success bool   `json:"success"`
}

type policyState struct {
	Policy  mcpPolicy    `json:"policy"`
	Entries []auditEntry `json:"entries"`
}

const maxAuditEntries = 200

func pluginDataDir() string {
	if dir := strings.TrimSpace(os.Getenv("DBX_PLUGIN_DATA_DIR")); dir != "" {
		return dir
	}
	if runtime.GOOS == "windows" {
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			return filepath.Join(dir, "com.dbx.app", "plugin-data", "com.ux168.zentao")
		}
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "com.dbx.app", "plugin-data", "com.ux168.zentao")
}

func policyFile(connectionID string) (string, *dbxpluginsdk.PluginError) {
	if connectionID == "" || len(connectionID) > 110 {
		return "", invalidParams("连接标识无效")
	}
	dir := pluginDataDir()
	if dir == "" {
		return "", invalidParams("缺少插件数据目录")
	}
	dir = filepath.Join(dir, "mcp-permissions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", invalidParams("权限目录不可用")
	}
	return filepath.Join(dir, hex.EncodeToString([]byte(connectionID))), nil
}

func readToolNames() []string {
	names := []string{}
	for name, method := range mcpRoutes {
		if !isWriteTool(name) && method != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// Rust and Go sidecars use the same per-connection lock, file name and JSON layout.
func withPolicy(id string, update func(*policyState) *dbxpluginsdk.PluginError) (policyState, *dbxpluginsdk.PluginError) {
	file, perr := policyFile(id)
	if perr != nil {
		return policyState{}, perr
	}
	lock, err := os.OpenFile(file+".lock", os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return policyState{}, invalidParams("无法打开权限锁")
	}
	defer lock.Close()
	if err = lockPolicy(lock); err != nil {
		return policyState{}, invalidParams("无法锁定权限配置")
	}
	var state policyState
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		state = policyState{Policy: mcpPolicy{Enabled: true, AllowedTools: readToolNames()}, Entries: []auditEntry{}}
	} else if err != nil {
		return state, invalidParams("无法读取权限配置")
	} else {
		var required struct {
			Policy struct {
				Enabled      *bool    `json:"enabled"`
				Revision     *uint64  `json:"revision"`
				AllowedTools []string `json:"allowedTools"`
			} `json:"policy"`
			Entries []auditEntry `json:"entries"`
		}
		if json.Unmarshal(data, &required) != nil || required.Policy.Enabled == nil || required.Policy.Revision == nil || required.Policy.AllowedTools == nil || required.Entries == nil {
			return state, invalidParams("权限配置损坏，已拒绝调用")
		}
		state = policyState{Policy: mcpPolicy{Enabled: *required.Policy.Enabled, Revision: *required.Policy.Revision, AllowedTools: required.Policy.AllowedTools}, Entries: required.Entries}
	}
	if update == nil {
		return state, nil
	}
	if perr = update(&state); perr != nil {
		return state, perr
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".*.tmp")
	if err != nil {
		return state, invalidParams("无法写入权限目录")
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(state)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil || closeErr != nil || os.Rename(tmp.Name(), file) != nil {
		return state, invalidParams("无法保存权限配置")
	}
	return state, nil
}
func (state policyState) permits(name string, readOnly bool) bool {
	if !state.Policy.Enabled || mcpRoutes[name] == "" || (readOnly && isWriteTool(name)) {
		return false
	}
	for _, item := range state.Policy.AllowedTools {
		if item == name {
			return true
		}
	}
	return false
}

// updatePolicy 校验版本号与工具清单后写回。
func updatePolicy(connectionID string, params map[string]any, readOnly bool) (policyState, *dbxpluginsdk.PluginError) {
	return withPolicy(connectionID, func(state *policyState) *dbxpluginsdk.PluginError {
		raw, ok := params["revision"].(json.Number)
		revision, err := strconv.ParseUint(raw.String(), 10, 64)
		if !ok || err != nil || revision != state.Policy.Revision || revision == ^uint64(0) {
			return invalidParams("权限已被更新，请重新读取")
		}
		enabled, ok := params["enabled"].(bool)
		if !ok {
			return invalidParams("缺少权限开关")
		}
		rawTools, ok := params["allowedTools"].([]any)
		if !ok {
			return invalidParams("缺少工具清单")
		}
		allowed := make([]string, 0, len(rawTools))
		seen := map[string]bool{}
		for _, item := range rawTools {
			name, _ := item.(string)
			if mcpRoutes[name] == "" {
				return invalidParams("未知工具 " + name)
			}
			if seen[name] {
				continue
			}
			if enabled && readOnly && isWriteTool(name) {
				return invalidParams("当前连接为只读模式")
			}
			seen[name] = true
			allowed = append(allowed, name)
		}
		if !enabled {
			allowed = []string{}
		} else if !state.Policy.Enabled {
			allowed = readToolNames()
		}
		sort.Strings(allowed)
		state.Policy = mcpPolicy{Enabled: enabled, AllowedTools: allowed, Revision: state.Policy.Revision + 1}
		return nil
	})
}

func appendAudit(connectionID, tool string, success bool) *dbxpluginsdk.PluginError {
	_, err := withPolicy(connectionID, func(state *policyState) *dbxpluginsdk.PluginError {
		state.Entries = append([]auditEntry{{Time: time.Now().Unix(), Tool: tool, Success: success}}, state.Entries...)
		if len(state.Entries) > maxAuditEntries {
			state.Entries = state.Entries[:maxAuditEntries]
		}
		return nil
	})
	return err
}

func settingsPayload(state policyState, readOnly bool) map[string]any {
	tools := make([]map[string]any, 0, 40)
	for _, tool := range toolDefinitions() {
		name := tool["name"].(string)
		access := "read"
		if tool["annotations"].(map[string]any)["readOnlyHint"] != true {
			access = "write"
		}
		group := "query"
		if access == "write" {
			group = writeToolset[name]
		}
		label := toolLabelMap[name]
		if label == "" {
			label = name
		}
		tools = append(tools, map[string]any{"name": name, "label": label, "group": group, "access": access})
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i]["name"].(string) < tools[j]["name"].(string) })
	return map[string]any{"policy": state.Policy, "tools": tools, "readOnly": readOnly}
}

var toolLabelMap = map[string]string{
	"get_current_user": "当前用户", "list_products": "查询产品", "list_modules": "查询 Bug 模块",
	"list_bugs": "查询 Bug", "get_bug": "查看 Bug", "list_testtasks": "查询测试单",
	"list_my_testtasks": "我的测试单", "get_testtask": "查看测试单", "list_testtask_cases": "测试单用例",
	"list_stories": "查询需求", "list_projects": "查询迭代", "list_project_stories": "迭代需求",
	"list_story_modules": "需求模块", "get_story": "查看需求", "list_builds": "查询版本",
	"list_tasks": "迭代任务", "list_users": "查询用户", "get_bug_form_options": "Bug 表单选项",
	"get_testtask_form_options": "测试单表单选项", "export_bugs": "导出 Bug", "search_bugs": "搜索 Bug",
	"create_bug": "新建 Bug", "edit_bug": "编辑 Bug", "confirm_bug": "确认 Bug", "resolve_bug": "解决 Bug",
	"close_bug": "关闭 Bug", "assign_bug": "指派 Bug", "start_testtask": "开始测试",
	"block_testtask": "阻塞测试", "create_testtask": "提交测试单", "edit_testtask": "编辑测试单",
	"activate_testtask": "激活测试单", "close_testtask": "关闭测试单", "create_build": "创建版本",
	"link_build_stories": "版本关联需求", "create_story": "创建需求", "get_story_form_options": "需求表单选项",
}

var writeToolset = map[string]string{
	"create_bug": "bugs", "edit_bug": "bugs", "confirm_bug": "bugs", "resolve_bug": "bugs",
	"close_bug": "bugs", "assign_bug": "bugs",
	"create_testtask": "testing", "edit_testtask": "testing", "activate_testtask": "testing",
	"start_testtask": "testing", "block_testtask": "testing", "close_testtask": "testing",
	"create_story": "stories", "create_build": "builds", "link_build_stories": "builds",
}

// mcpSettings 处理 mcp/settings/get|set 与 zentao/audit。
func (h *Handler) mcpSettings(method string, params json.RawMessage) (any, *dbxpluginsdk.PluginError) {
	var values map[string]any
	decoder := json.NewDecoder(bytes.NewReader(params))
	decoder.UseNumber()
	if err := decoder.Decode(&values); err != nil {
		return nil, invalidParams("参数无法解析")
	}
	connectionID := stringValue(values["connectionId"])
	if connectionID == "" {
		if connection := values["connection"]; connection != nil {
			if mapped, ok := connection.(map[string]any); ok {
				connectionID = stringValue(mapped["id"])
			}
		}
	}
	session, ok := h.store.Get(connectionID)
	if !ok {
		return nil, authRequired("缺少连接信息")
	}
	var state policyState
	var policyErr *dbxpluginsdk.PluginError
	if method == "mcp/settings/set" {
		state, policyErr = updatePolicy(connectionID, values, session.Config.ReadOnly)
	} else {
		state, policyErr = withPolicy(connectionID, nil)
	}
	if policyErr != nil {
		return nil, policyErr
	}
	if method == "zentao/audit" {
		return map[string]any{"entries": state.Entries}, nil
	}
	return settingsPayload(state, session.Config.ReadOnly), nil
}

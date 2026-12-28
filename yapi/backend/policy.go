package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

type mcpPolicy struct {
	Enabled      bool     `json:"enabled"`
	AllowedTools []string `json:"allowedTools"`
	Revision     uint64   `json:"revision"`
}

type auditScope struct {
	ProjectID   int64  `json:"project_id,omitempty"`
	InterfaceID int64  `json:"interface_id,omitempty"`
	Revision    uint64 `json:"revision"`
}

type auditEntry struct {
	auditScope
	Time    int64  `json:"time"`
	Tool    string `json:"tool"`
	Success bool   `json:"success"`
}

type policyState struct {
	Policy  mcpPolicy    `json:"policy"`
	Entries []auditEntry `json:"entries"`
}

const maxAuditEntries = 200

func policyFile(id string) (string, error) {
	if strings.TrimSpace(id) == "" || len(id) > 110 {
		return "", errors.New("连接标识无效")
	}
	dir := strings.TrimSpace(os.Getenv("DBX_PLUGIN_DATA_DIR"))
	if dir == "" {
		base, _ := os.UserConfigDir()
		if runtime.GOOS == "windows" {
			base = os.Getenv("LOCALAPPDATA")
		}
		if base == "" {
			return "", errors.New("缺少插件数据目录")
		}
		dir = filepath.Join(base, "com.dbx.app", "plugin-data", "com.ux168.yapi")
	}
	dir = filepath.Join(dir, "mcp-permissions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", errors.New("权限目录不可用")
	}
	return filepath.Join(dir, hex.EncodeToString([]byte(id))), nil
}

func knownPolicyTool(name string) bool {
	return slices.ContainsFunc(tools, func(t tool) bool { return t.name == name })
}

func defaultTools() []string {
	var allowed []string
	for _, t := range tools {
		if !t.write {
			allowed = append(allowed, t.name)
		}
	}
	return allowed
}
func isWriteTool(name string) bool { t := findTool(name); return t != nil && t.write }

// Only a missing file gets defaults. Missing fields or unrecognised grants must
// never cause an existing policy to be replaced by a more permissive one.
func readPolicy(file string) (policyState, error) {
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return policyState{Policy: mcpPolicy{Enabled: true, AllowedTools: defaultTools()}, Entries: []auditEntry{}}, nil
	}
	if err != nil {
		return policyState{}, errors.New("无法读取权限配置")
	}
	var raw struct {
		Policy struct {
			Enabled      *bool    `json:"enabled"`
			AllowedTools []string `json:"allowedTools"`
			Revision     *uint64  `json:"revision"`
		} `json:"policy"`
		Entries []struct {
			auditScope
			Time    int64  `json:"time"`
			Tool    string `json:"tool"`
			Success *bool  `json:"success"`
		} `json:"entries"`
	}
	invalid := errors.New("权限配置损坏，已拒绝调用")
	if json.Unmarshal(data, &raw) != nil || raw.Policy.Enabled == nil || raw.Policy.Revision == nil ||
		raw.Policy.AllowedTools == nil || raw.Entries == nil || len(raw.Entries) > maxAuditEntries {
		return policyState{}, invalid
	}
	for _, name := range raw.Policy.AllowedTools {
		if !knownPolicyTool(name) {
			return policyState{}, invalid
		}
	}
	entries := make([]auditEntry, len(raw.Entries))
	for i, entry := range raw.Entries {
		if entry.Time <= 0 || entry.Success == nil || !knownPolicyTool(entry.Tool) {
			return policyState{}, invalid
		}
		entries[i] = auditEntry{auditScope: entry.auditScope, Time: entry.Time, Tool: entry.Tool, Success: *entry.Success}
	}
	p := mcpPolicy{Enabled: *raw.Policy.Enabled, AllowedTools: raw.Policy.AllowedTools, Revision: *raw.Policy.Revision}
	return policyState{Policy: p, Entries: entries}, nil
}

// UI and MCP can run in separate processes. Lock a stable sibling, since the
// policy file itself is atomically replaced with each successful update.
func withPolicy(id string, update func(*policyState) error) (policyState, error) {
	file, err := policyFile(id)
	if err != nil {
		return policyState{}, err
	}
	lock, err := os.OpenFile(file+".lock", os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return policyState{}, errors.New("无法打开权限锁")
	}
	defer lock.Close()
	if err = lockPolicy(lock); err != nil {
		return policyState{}, errors.New("无法锁定权限配置")
	}
	state, err := readPolicy(file)
	if err != nil || update == nil {
		return state, err
	}
	if err = update(&state); err != nil {
		return policyState{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".*.tmp")
	if err != nil {
		return policyState{}, errors.New("无法写入权限目录")
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(state)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil || closeErr != nil || os.Rename(tmp.Name(), file) != nil {
		return policyState{}, errors.New("无法保存权限配置")
	}
	return state, nil
}

func (c *client) permits(name string) bool {
	return c.grants == nil || (c.grants.Enabled && slices.Contains(c.grants.AllowedTools, name))
}
func (c *client) authorizeMCP(id, toolName string) error {
	if !knownPolicyTool(toolName) {
		return errors.New("未知 MCP 工具")
	}
	if c.cfg.readOnly && isWriteTool(toolName) {
		return errors.New("当前连接为只读模式")
	}
	state, err := withPolicy(id, nil)
	if err != nil {
		return err
	}
	c.grants = &state.Policy
	if !c.permits(toolName) {
		return errors.New("当前连接未授权此 MCP 工具，请在插件工作台设置权限")
	}
	return nil
}

func updatePolicy(id string, params object, readOnly bool) (policyState, error) {
	return withPolicy(id, func(state *policyState) error {
		raw, ok := params["revision"].(json.Number)
		revision, err := strconv.ParseUint(raw.String(), 10, 64)
		if !ok || err != nil || revision != state.Policy.Revision || revision == ^uint64(0) {
			return errors.New("权限已被更新，请重新读取")
		}
		enabled, ok := params["enabled"].(bool)
		if !ok {
			return errors.New("缺少权限开关")
		}
		rawTools, ok := params["allowedTools"].([]any)
		if !ok {
			return errors.New("缺少工具清单")
		}
		allowed := []string{}
		for _, item := range rawTools {
			name, _ := item.(string)
			if !knownPolicyTool(name) {
				return errors.New("未知 MCP 工具")
			}
			if enabled && readOnly && isWriteTool(name) {
				return errors.New("当前连接为只读模式")
			}
			if enabled && !slices.Contains(allowed, name) {
				allowed = append(allowed, name)
			}
		}
		if enabled && !state.Policy.Enabled {
			allowed = defaultTools()
		}
		slices.Sort(allowed)
		state.Policy = mcpPolicy{Enabled: enabled, AllowedTools: allowed, Revision: revision + 1}
		return nil
	})
}

func appendAudit(id, toolName string, success bool, args object, grants *mcpPolicy) error {
	if !knownPolicyTool(toolName) {
		return errors.New("未知 MCP 工具")
	}
	_, err := withPolicy(id, func(state *policyState) error {
		entry := auditEntry{Time: time.Now().Unix(), Tool: toolName, Success: success}
		if grants != nil {
			entry.Revision = grants.Revision
			if grants.Enabled && slices.Contains(grants.AllowedTools, toolName) {
				entry.ProjectID = number(args["project_id"])
				entry.InterfaceID = number(args["id"])
			}
		}
		state.Entries = append([]auditEntry{entry}, state.Entries...)
		if len(state.Entries) > maxAuditEntries {
			state.Entries = state.Entries[:maxAuditEntries]
		}
		return nil
	})
	return err
}

func mcpSettings(id, method string, params object, readOnly bool) (any, error) {
	var state policyState
	var err error
	switch method {
	case "mcp/settings/get", "yapi/audit":
		state, err = withPolicy(id, nil)
	case "mcp/settings/set":
		state, err = updatePolicy(id, params, readOnly)
	default:
		return nil, errors.New("未知权限操作")
	}
	if err != nil {
		return nil, err
	}
	if method == "yapi/audit" {
		return object{"entries": state.Entries}, nil
	}
	items := make([]object, 0, len(tools))
	for _, t := range tools {
		access := "read"
		if isWriteTool(t.name) {
			access = "write"
		}
		items = append(items, object{"name": t.name, "label": toolLabels[t.name], "group": access, "access": access, "readOnly": access == "read"})
	}
	return object{"policy": state.Policy, "tools": items, "readOnly": readOnly}, nil
}

var toolLabels = map[string]string{"list_groups": "分组列表", "list_projects": "项目列表", "list_categories": "接口分类", "list_interfaces": "接口列表", "get_interface": "查看接口详情", "get_project_wiki": "查看项目 Wiki", "create_interface": "新建接口", "update_interface": "编辑接口", "save_project_wiki": "保存项目 Wiki"}

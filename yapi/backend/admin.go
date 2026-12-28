package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// These operations are private to the DBX workbench. Keep the transport
// parameters separate from the user-editable fields, including on updates.
func memberArgs(extra object) object {
	extra["group_id"], extra["project_id"] = idField, idField
	return extra
}

var roleField = options("owner", "dev", "guest")
var adminTools = []tool{
	{"list_members", "查看分组或项目成员", memberArgs(object{}), nil, false},
	{"search_users", "按用户名或邮箱搜索候选成员", memberArgs(object{"keyword": textField("用户名或邮箱")}), []string{"keyword"}, false},
	{"add_member", "添加成员", memberArgs(object{"uid": idField, "role": roleField, "expected_revision": revisionField}), []string{"uid", "role", "expected_revision"}, true},
	{"change_member_role", "修改成员角色", memberArgs(object{"uid": idField, "role": roleField, "expected_revision": revisionField}), []string{"uid", "role", "expected_revision"}, true},
	{"remove_member", "移除成员", memberArgs(object{"uid": idField, "expected_revision": revisionField}), []string{"uid", "expected_revision"}, true},
	{"change_member_notice", "设置项目邮件通知", object{"project_id": idField, "uid": idField, "notice": object{"type": "boolean"}, "expected_revision": revisionField}, []string{"project_id", "uid", "notice", "expected_revision"}, true},
	{"get_group_settings", "读取分组设置", object{"group_id": idField}, []string{"group_id"}, false},
	{"update_group_settings", "修改分组设置", object{"group_id": idField, "expected_revision": revisionField, "group_name": textField("分组名"), "group_desc": textField("描述"), "custom_field": objectSchema(object{"name": textField("字段名"), "enable": object{"type": "boolean"}}, []string{"name", "enable"})}, []string{"group_id", "expected_revision", "group_name"}, true},
	{"get_project_settings", "读取项目设置", object{"project_id": idField}, []string{"project_id"}, false},
	{"update_project_settings", "修改项目设置", object{"project_id": idField, "expected_revision": revisionField, "name": textField("项目名"), "desc": textField("描述"), "basepath": textField("基础路径"), "project_type": options("public", "private"), "switch_notice": object{"type": "boolean"}, "strice": object{"type": "boolean"}, "is_json5": object{"type": "boolean"}}, []string{"project_id", "expected_revision"}, true},
	{"update_project_env", "编辑环境", object{"project_id": idField, "expected_revision": revisionField,
		"env": arrayField(objectSchema(object{"name": textField("环境名"), "domain": textField("地址"), "source_index": object{"type": "integer", "minimum": int64(0), "maximum": int64(1<<31 - 1)}}, []string{"name", "domain"}), "环境列表"),
	}, []string{"project_id", "expected_revision", "env"}, true},
	{"update_project_tags", "设置项目标签", object{"project_id": idField, "expected_revision": revisionField,
		"tag": arrayField(objectSchema(object{"name": textField("标签名"), "desc": textField("描述")}, []string{"name"}), "标签列表"),
	}, []string{"project_id", "expected_revision", "tag"}, true},
	{"create_category", "添加接口分类", object{"project_id": idField, "name": textField("分类名"), "desc": textField("描述")}, []string{"project_id", "name"}, true},
	{"update_category", "编辑接口分类", object{"project_id": idField, "catid": idField, "expected_revision": revisionField, "name": textField("分类名"), "desc": textField("描述")}, []string{"project_id", "catid", "expected_revision", "name"}, true},
}

var errYAPIAccess = errors.New("当前 YApi 账号无此管理权限")
var errYAPIConflict = errors.New("内容已变更，请先刷新，再核对需要的修改")
var errYAPIUnconfirmed = errors.New("YApi 已受理请求，但无法确认结果。请刷新核对后再操作")

type adminScope struct {
	kind         string
	id           int64
	doc, group   object
	manage, edit bool
}

func (c *client) adminGroup(id int64) (object, error) {
	if err := c.checkGroup(id); err != nil {
		return nil, err
	}
	raw, err := c.get("/api/group/get", "id", id)
	if err != nil {
		return nil, err
	}
	g := record(raw)
	if number(g["_id"]) != id {
		return nil, errors.New("YApi 分组不匹配")
	}
	return g, nil
}

func (c *client) adminTarget(args object, needGroup bool) (adminScope, error) {
	gid, pid := number(args["group_id"]), number(args["project_id"])
	var s adminScope
	if (gid > 0) == (pid > 0) {
		return s, errors.New("请指定一个分组或一个项目")
	}
	var err error
	if pid != 0 {
		s.kind, s.id = "project", pid
		s.doc, err = c.project(pid)
		if err != nil {
			return s, err
		}
		if needGroup {
			data, e := c.get("/api/group/get", "id", number(s.doc["group_id"]))
			if e != nil {
				return s, e
			}
			s.group = record(data)
			if number(s.group["_id"]) != number(s.doc["group_id"]) {
				return s, errors.New("项目所属分组不匹配")
			}
		}
	} else {
		s.kind, s.id = "group", gid
		s.doc, err = c.adminGroup(gid)
		if err != nil {
			return s, err
		}
		s.group = s.doc
	}
	role := stringValue(s.doc["role"])
	s.manage = !c.cfg.readOnly && (role == "owner" || role == "admin")
	s.edit = s.manage || (!c.cfg.readOnly && role == "dev")
	if s.kind == "group" && s.group["type"] == "private" {
		s.manage, s.edit = false, false
	}
	return s, nil
}

// Whitelist scalar fields even if a custom YApi deployment nests additional
// data under a field the standard response defines as text or a number.
func adminFields(doc object, keys ...string) object {
	out := object{}
	for _, key := range keys {
		switch value := doc[key].(type) {
		case string, bool, int, int64, json.Number:
			out[key] = value
		}
	}
	return out
}

func (s adminScope) settings() object {
	var result object
	if s.kind == "group" {
		result = adminFields(s.doc, "_id", "uid", "group_name", "group_desc", "type", "role", "add_time", "up_time")
	} else {
		result = adminFields(s.doc, "_id", "uid", "name", "desc", "group_id", "basepath", "project_type", "switch_notice", "strice", "is_json5", "role", "add_time", "up_time", "icon", "color", "is_mock_open")
		var envs, tags = []object{}, []object{}
		for idx, item := range array(s.doc["env"]) {
			env := record(item)
			name, domain := stringValue(env["name"]), stringValue(env["domain"])
			// Embedded URL credentials or query strings must not reach the webview.
			mask := sensitiveAddress(domain)
			if mask {
				domain = ""
			}
			envs = append(envs, object{"name": name, "domain": domain, "source_index": idx, "header_count": len(array(env["header"])), "global_count": len(array(env["global"])), "masked": mask})
		}
		for _, item := range array(s.doc["tag"]) {
			tag := record(item)
			tags = append(tags, object{"name": stringValue(tag["name"]), "desc": stringValue(tag["desc"])})
		}
		result["env"], result["tag"] = envs, tags
	}
	custom := record(s.group["custom_field1"])
	result["custom_field"] = object{"name": stringValue(custom["name"]), "enable": custom["enable"] == true}
	result["private_group"] = s.group["type"] == "private"
	result["can_manage"], result["can_edit"] = s.manage, s.edit
	// A change to hidden values must also invalidate the open editor.
	result["revision"] = revision(object{"base": result, "env": s.doc["env"], "tag": s.doc["tag"]})
	return result
}

func sensitiveAddress(domain string) bool {
	u, err := url.Parse(domain)
	return err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Contains(domain, "@")
}

func envPayload(original, edited []any) ([]object, error) {
	result := make([]object, 0, len(edited))
	indices, names := map[int]bool{}, map[string]bool{}
	for _, entry := range edited {
		row := record(entry)
		name, domain := strings.TrimSpace(stringValue(row["name"])), strings.TrimSpace(stringValue(row["domain"]))
		if name == "" || names[name] {
			return nil, errors.New("环境名称不能为空或重复")
		}
		names[name] = true
		var previous object
		if source, exists := row["source_index"]; exists {
			index, ok := source.(json.Number)
			n, err := index.Int64()
			if !ok || err != nil || n < 0 || n >= int64(len(original)) || indices[int(n)] {
				return nil, errors.New("原环境索引无效或重复")
			}
			indices[int(n)] = true
			previous = record(original[n])
			if previous == nil {
				return nil, errors.New("原环境数据无效")
			}
		}
		old := stringValue(previous["domain"])
		if sensitiveAddress(old) && domain == "" {
			domain = old
		}
		if previous == nil || domain != old {
			if len(array(previous["header"])) > 0 || len(array(previous["global"])) > 0 || sensitiveAddress(old) {
				return nil, errors.New("环境含请求头、全局变量或敏感地址，请到原站核对后修改地址")
			}
			u, err := url.Parse(domain)
			if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || sensitiveAddress(domain) {
				return nil, errors.New("环境地址需为不含凭据、查询或片段的 HTTP(S) 网址")
			}
		}
		env := selectFields(previous, "_id", "header", "global")
		env["name"], env["domain"] = name, domain
		result = append(result, env)
	}
	if len(indices) != len(original) || len(result) == 0 {
		return nil, errors.New("请保留所有已有环境，新增环境无需提供 source_index")
	}
	return result, nil
}

func tagPayload(items []any) ([]object, error) {
	tags := make([]object, 0, len(items))
	names := map[string]bool{}
	for _, v := range items {
		row := record(v)
		name := strings.TrimSpace(stringValue(row["name"]))
		if name == "" || names[name] {
			return nil, errors.New("标签名称不能为空或重复")
		}
		names[name] = true
		tags = append(tags, object{"name": name, "desc": stringValue(row["desc"])})
	}
	return tags, nil
}

func (c *client) saveSettings(s adminScope, name string, args object) (object, error) {
	if !s.edit || (!s.manage && (name == "update_group_settings" || name == "update_project_settings")) {
		return nil, errYAPIAccess
	}
	if s.settings()["revision"] != args["expected_revision"] {
		return nil, errYAPIConflict
	}
	body := object{"id": s.id}
	var path string
	switch name {
	case "update_group_settings":
		path = "/api/group/up"
		groupName := strings.TrimSpace(stringValue(args["group_name"]))
		if groupName == "" {
			return nil, errors.New("分组名称不能为空")
		}
		body["group_name"] = groupName
		if desc, ok := args["group_desc"]; ok {
			body["group_desc"] = desc
		}
		if field := record(args["custom_field"]); field != nil {
			label := strings.TrimSpace(stringValue(field["name"]))
			if field["enable"] == true && label == "" {
				return nil, errors.New("请填写启用的自定义字段名称")
			}
			body["custom_field1"] = object{"name": label, "enable": field["enable"]}
		}
	case "update_project_settings":
		path = "/api/project/up"
		body = selectFields(args, "name", "desc", "basepath", "project_type", "switch_notice", "strice", "is_json5")
		if len(body) == 0 {
			return nil, errors.New("请填写需要修改的设置")
		}
		if v, ok := body["name"]; ok {
			title := strings.TrimSpace(stringValue(v))
			if title == "" {
				return nil, errors.New("项目名称不能为空")
			}
			body["name"] = title
		}
		body["id"], body["group_id"] = s.id, s.doc["group_id"]
	case "update_project_env":
		path = "/api/project/up_env"
		original, ok := s.doc["env"].([]any)
		if !ok {
			return nil, errors.New("未读取到完整环境列表，请到原站核对")
		}
		data, err := envPayload(original, array(args["env"]))
		if err != nil {
			return nil, err
		}
		body["env"] = data
	case "update_project_tags":
		path = "/api/project/up_tag"
		data, err := tagPayload(array(args["tag"]))
		if err != nil {
			return nil, err
		}
		body["tag"] = data
	default:
		return nil, errors.New("未知设置操作")
	}
	return c.adminWrite(path, body)
}

func (c *client) adminWrite(path string, body object) (object, error) {
	if _, err := c.write(path, body); err != nil {
		// Server validation errors can echo the environment's original values.
		var api *apiError
		if path == "/api/project/up_env" && errors.As(err, &api) {
			return nil, fmt.Errorf("YApi 拒绝环境配置更新（%d），请到原站核对权限与环境", api.code)
		}
		return nil, err
	}
	return object{"ok": true}, nil
}

func (c *client) saveCategory(s adminScope, name string, args object) (object, error) {
	if !s.edit {
		return nil, errYAPIAccess
	}
	title := strings.TrimSpace(stringValue(args["name"]))
	if title == "" {
		return nil, errors.New("分类名称不能为空")
	}
	var current object
	id := number(args["catid"])
	for _, cat := range categories(s.doc) {
		if number(cat["_id"]) == id {
			current = cat
			continue
		}
		if strings.TrimSpace(stringValue(cat["name"])) == title {
			return nil, errors.New("该项目已存在同名分类")
		}
	}
	body := object{"name": title, "desc": stringValue(args["desc"])}
	if name == "create_category" {
		body["project_id"] = s.id
		return c.adminWrite("/api/interface/add_cat", body)
	}
	if current == nil {
		return nil, errors.New("接口分类不属于当前项目")
	}
	if args["expected_revision"] != current["revision"] {
		return nil, errYAPIConflict
	}
	if args["desc"] == nil {
		body["desc"] = stringValue(current["desc"])
	}
	body["catid"] = id
	return c.adminWrite("/api/interface/up_cat", body)
}

func (c *client) members(s adminScope) (object, error) {
	raw, err := c.get("/api/"+s.kind+"/get_member_list", "id", s.id)
	if err != nil {
		return nil, err
	}
	rows, ok := raw.([]any)
	if !ok {
		return nil, errors.New("YApi 成员列表格式无效")
	}
	owner := number(s.doc["uid"])
	private := s.group["type"] == "private"
	writable := !c.cfg.readOnly && !private && c.uid != 0
	manage := s.manage && writable
	members := make([]object, 0, len(rows))
	seen := map[int64]bool{}
	for _, rawMember := range rows {
		v := record(rawMember)
		uid := number(v["uid"])
		if uid == 0 || seen[uid] {
			return nil, errors.New("YApi 成员编号无效或重复")
		}
		seen[uid] = true
		member := adminFields(v, "username", "email", "role", "add_time", "email_notice")
		member["uid"] = uid
		protected := uid == owner || uid == c.uid || v["role"] == "owner" || v["role"] == "admin"
		member["protected"] = protected
		member["can_notice"] = s.kind == "project" && writable && (uid == c.uid || (manage && !protected))
		members = append(members, member)
	}
	out := object{"members": members, "role": stringValue(s.doc["role"]), "owner_uid": owner, "current_uid": c.uid, "private_group": private,
		"can_manage": manage, "can_add": manage || (writable && s.kind == "project" && s.edit)}
	out["revision"] = revision(object{"scope": s.kind, "id": s.id, "state": out})
	return out, nil
}

func (c *client) searchUsers(s adminScope, keyword string) (object, error) {
	if s.group["type"] == "private" || c.cfg.readOnly || c.uid == 0 || !(s.manage || (s.kind == "project" && s.edit)) {
		return nil, errYAPIAccess
	}
	keyword = strings.TrimSpace(keyword)
	if keyword == "" || len(keyword) > 320 || strings.ContainsAny(keyword, "\r\n\x00") {
		return nil, errors.New("请输入有效的用户名或邮箱")
	}
	raw, err := c.query("/api/user/search", url.Values{"q": {keyword}})
	if err != nil {
		return nil, err
	}
	rows, ok := raw.([]any)
	if !ok && raw != nil {
		return nil, errors.New("YApi 用户搜索格式无效")
	}
	result := []object{}
	for _, item := range rows {
		u := record(item)
		uid := number(u["uid"])
		if uid == 0 {
			uid = number(u["_id"])
		}
		if uid == 0 || uid == c.uid || u["role"] == "admin" || uid == number(s.doc["uid"]) {
			continue
		}
		result = append(result, object{"uid": uid, "username": stringValue(u["username"]), "email": stringValue(u["email"])})
	}
	return object{"users": result}, nil
}

func memberByID(list object, id int64) object {
	members, _ := list["members"].([]object)
	for _, user := range members {
		if user["uid"] == id {
			return user
		}
	}
	return nil
}

func (c *client) saveMember(s adminScope, name string, args object) (object, error) {
	state, err := c.members(s)
	if err != nil {
		return nil, err
	}
	if state["revision"] != args["expected_revision"] {
		return nil, errYAPIConflict
	}
	uid := number(args["uid"])
	current := memberByID(state, uid)
	if uid == 0 {
		return nil, errors.New("成员编号无效")
	}
	body := object{"id": s.id, "member_uid": uid}
	endpoint := "/api/" + s.kind + "/"
	switch name {
	case "add_member":
		if state["can_add"] != true || (state["can_manage"] != true && args["role"] == "owner") {
			return nil, errYAPIAccess
		}
		if current != nil || uid == c.uid || uid == state["owner_uid"] {
			return nil, errors.New("该用户已属于当前范围")
		}
		endpoint += "add_member"
		body = object{"id": s.id, "member_uids": []int64{uid}, "role": args["role"]}
	case "change_member_role", "remove_member":
		if state["can_manage"] != true || current == nil || current["protected"] != false {
			return nil, errors.New("不能操作当前成员，请检查权限、创建者和本人身份")
		}
		if name == "change_member_role" {
			if args["role"] == current["role"] {
				return nil, errors.New("成员角色没有变化")
			}
			endpoint += "change_member_role"
			body["role"] = args["role"]
		} else {
			endpoint += "del_member"
		}
	case "change_member_notice":
		if current["can_notice"] != true {
			return nil, errYAPIAccess
		}
		endpoint += "change_member_email_notice"
		body["notice"] = args["notice"]
	default:
		return nil, errors.New("未知成员操作")
	}
	if _, err = c.write(endpoint, body); err != nil {
		return nil, err
	}
	// YApi add_member can return
	// errcode 0 with no_members or exist_members and no effective change.
	after, err := c.members(s)
	if err != nil {
		return nil, errYAPIUnconfirmed
	}
	updated := memberByID(after, uid)
	if name == "remove_member" {
		if updated != nil {
			return nil, errYAPIUnconfirmed
		}
	} else if name == "change_member_notice" {
		if updated["email_notice"] != args["notice"] {
			return nil, errYAPIUnconfirmed
		}
	} else if updated["role"] != args["role"] {
		return nil, errYAPIUnconfirmed
	}
	return object{"ok": true}, nil
}

func (c *client) runAdmin(t *tool, args object) (any, error) {
	if c.mcpID != "" {
		return nil, errors.New("管理操作仅限 YApi 工作台")
	}
	if t.write && c.cfg.readOnly {
		return nil, errors.New("此 YApi 连接为只读")
	}
	if err := validateObject(t.fields, t.required, args); err != nil {
		return nil, err
	}
	category := t.name == "create_category" || t.name == "update_category"
	s, err := c.adminTarget(args, !category)
	if err != nil {
		return nil, err
	}
	switch t.name {
	case "list_members":
		return c.members(s)
	case "search_users":
		return c.searchUsers(s, stringValue(args["keyword"]))
	case "add_member", "change_member_role", "remove_member", "change_member_notice":
		return c.saveMember(s, t.name, args)
	case "get_group_settings", "get_project_settings":
		return s.settings(), nil
	case "update_group_settings", "update_project_settings", "update_project_env", "update_project_tags":
		return c.saveSettings(s, t.name, args)
	case "create_category", "update_category":
		return c.saveCategory(s, t.name, args)
	}
	return nil, errors.New("未知 YApi 管理操作")
}

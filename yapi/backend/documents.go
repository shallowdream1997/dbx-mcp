package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

func selectFields(m object, keys ...string) object {
	r := object{}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			r[k] = v
		}
	}
	return r
}

func (c *client) groups() (object, error) {
	data, err := c.get("/api/group/list", "", 0)
	if err != nil {
		return nil, err
	}
	rows, ok := data.([]any)
	if !ok {
		return nil, errors.New("YApi 分组列表格式无效")
	}
	groups := []object{}
	seen := map[int64]bool{}
	for _, raw := range rows {
		group := record(raw)
		id := number(group["_id"])
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		groups = append(groups, object{
			"_id": id, "name": stringValue(group["group_name"]),
			"desc": stringValue(group["group_desc"]), "type": stringValue(group["type"]),
		})
	}
	// A public group can be opened by URL even when it is absent from the account's sidebar.
	if !seen[c.cfg.group] {
		groups = append(groups, object{"_id": c.cfg.group, "name": fmt.Sprintf("分组 %d", c.cfg.group)})
	}
	return object{"groups": groups, "base_url": c.cfg.base, "default_group": c.cfg.group, "read_only": c.cfg.readOnly}, nil
}

func (c *client) checkGroup(id int64) error {
	if id == c.cfg.group {
		return nil
	}
	result, err := c.groups()
	if err != nil {
		return err
	}
	for _, group := range result["groups"].([]object) {
		if group["_id"] == id {
			return nil
		}
	}
	return errors.New("当前账号无法访问此 YApi 分组")
}

func (c *client) projects(groupID int64, keyword string) (object, error) {
	if err := c.checkGroup(groupID); err != nil {
		return nil, err
	}
	data, err := c.get("/api/project/list", "group_id", groupID)
	if err != nil {
		return nil, err
	}
	rows, ok := record(data)["list"].([]any)
	if !ok {
		return nil, errors.New("YApi 项目列表格式无效")
	}
	projects := []object{}
	for _, v := range rows {
		p := record(v)
		if p["follow"] == true {
			// Some YApi versions include the follow record ID as well.
			if projectID := number(p["projectid"]); projectID > 0 {
				p["_id"] = projectID
			}
			if stringValue(p["name"]) == "" {
				p["name"] = p["projectname"]
			}
		}
		if (number(p["group_id"]) == groupID || p["follow"] == true) && number(p["_id"]) != 0 && strings.Contains(strings.ToLower(stringValue(p["name"])), strings.ToLower(keyword)) {
			projects = append(projects, selectFields(p, "_id", "name", "group_id", "basepath", "desc", "project_type", "follow", "role", "up_time", "color", "icon", "add_time", "uid", "username"))
		}
	}
	return object{"group_id": groupID, "read_only": c.cfg.readOnly, "projects": projects}, nil
}

func (c *client) project(id int64) (object, error) {
	data, err := c.get("/api/project/get", "id", id)
	if err != nil {
		return nil, err
	}
	p := record(data)
	if number(p["_id"]) != id || number(p["group_id"]) == 0 {
		return nil, errors.New("找不到指定的 YApi 项目")
	}
	if err := c.checkGroup(number(p["group_id"])); err != nil {
		return nil, err
	}
	return p, nil
}

func categories(p object) []object {
	items := []object{}
	for _, raw := range array(p["cat"]) {
		cat := record(raw)
		if number(cat["project_id"]) == number(p["_id"]) && number(cat["_id"]) != 0 {
			view := selectFields(cat, "_id", "name", "desc", "project_id")
			view["revision"] = revision(view)
			items = append(items, view)
		}
	}
	return items
}

func hasCategory(p object, id int64) bool {
	for _, cat := range categories(p) {
		if number(cat["_id"]) == id {
			return true
		}
	}
	return false
}

func (c *client) listInterfaces(projectID int64, args object) (object, error) {
	raw, err := c.get("/api/interface/list_menu", "project_id", projectID)
	if err != nil {
		return nil, err
	}
	menu, ok := raw.([]any)
	if !ok {
		return nil, errors.New("YApi 接口目录格式无效")
	}
	page, limit := number(args["page"]), number(args["limit"])
	if page == 0 {
		page = 1
	}
	if limit == 0 {
		limit = 50
	}
	categoryID := number(args["catid"])
	keyword := strings.ToLower(strings.TrimSpace(stringValue(args["keyword"])))
	var count int64
	items := []object{}
	start := (page - 1) * limit
	for _, rawCat := range menu {
		cat := record(rawCat)
		id := number(cat["_id"])
		if id == 0 || number(cat["project_id"]) != projectID || (categoryID != 0 && categoryID != id) {
			continue
		}
		for _, rawItem := range array(cat["list"]) {
			item := record(rawItem)
			if number(item["project_id"]) != projectID || number(item["catid"]) != id {
				continue
			}
			label := stringValue(item["title"]) + " " + stringValue(item["method"]) + " " + stringValue(item["path"])
			if !strings.Contains(strings.ToLower(label), keyword) {
				continue
			}
			if count >= start && count < start+limit {
				items = append(items, selectFields(item, "_id", "project_id", "catid", "title", "method", "path", "status", "tag", "up_time", "api_opened", "uid", "username", "add_time"))
			}
			count++
		}
	}
	return object{"list": items, "count": count, "page": page, "limit": limit}, nil
}

func revision(doc object) string {
	b, _ := json.Marshal(doc)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (c *client) docURL(projectID, id int64) string {
	return fmt.Sprintf("%s/project/%d/interface/api/%d", c.cfg.base, projectID, id)
}

func (c *client) getInterface(projectID, id int64) (object, error) {
	raw, err := c.get("/api/interface/get", "id", id)
	if err != nil {
		return nil, err
	}
	m := record(raw)
	if number(m["_id"]) != id || number(m["project_id"]) != projectID {
		return nil, errors.New("接口不属于指定项目")
	}
	doc := selectFields(m, "_id", "project_id", "desc", "query_path", "type", "api_opened", "uid", "username", "edit_uid", "edit_username", "add_time", "up_time")
	for k := range documentFields {
		if v, ok := m[k]; ok {
			doc[k] = v
		}
	}
	doc["revision"] = revision(doc)
	doc["url"] = c.docURL(projectID, id)
	return doc, nil
}

func (c *client) getWiki(projectID int64) (object, error) {
	raw, err := c.get("/api/plugin/wiki_desc/get", "project_id", projectID)
	if err != nil {
		return nil, err
	}
	m := record(raw)
	if raw != nil && number(m["project_id"]) != projectID {
		return nil, errors.New("Wiki 不属于指定项目")
	}
	doc := selectFields(m, "markdown", "desc", "username", "up_time")
	doc["exists"], doc["project_id"] = raw != nil, projectID
	doc["revision"] = revision(doc)
	doc["url"] = fmt.Sprintf("%s/project/%d/wiki", c.cfg.base, projectID)
	return doc, nil
}

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

func renderDescription(body object) error {
	if source, ok := body["markdown"].(string); ok {
		var html bytes.Buffer
		if err := markdown.Convert([]byte(source), &html); err != nil {
			return err
		}
		body["desc"] = html.String()
	}
	return nil
}

func checkRevision(args, current object) error {
	if want, ok := args["expected_revision"]; ok && want != current["revision"] {
		return errors.New("文档已更新，请重新读取并合并修改后保存")
	}
	return nil
}

var methodPattern = regexp.MustCompile("^[A-Z][A-Z0-9_-]*$")
var pathVariable = regexp.MustCompile(`(?:^|/):([A-Za-z0-9_-]+)|\{([^/{}]+)\}`)

func pathParameters(path string, previous any) []any {
	byName := map[string]object{}
	for _, v := range array(previous) {
		row := record(v)
		byName[stringValue(row["name"])] = row
	}
	params := []any{}
	seen := map[string]bool{}
	path, _, _ = strings.Cut(path, "?")
	for _, match := range pathVariable.FindAllStringSubmatch(path, -1) {
		name := match[1] + match[2]
		if seen[name] {
			continue
		}
		seen[name] = true
		item := byName[name]
		if item == nil {
			item = object{"name": name, "desc": ""}
		}
		params = append(params, item)
	}
	return params
}

// YApi checks duplicates with both path and method, and rebuilds Content-Type from the submitted rows.
func prepareInterface(args, current object) (object, error) {
	body := object{}
	for k := range documentFields {
		if v, ok := args[k]; ok {
			body[k] = v
		}
	}
	if len(body) == 0 {
		return nil, errors.New("请至少提供一个需要修改的文档字段")
	}
	if title, ok := body["title"].(string); ok {
		if strings.TrimSpace(title) == "" {
			return nil, errors.New("接口标题不能为空")
		}
		body["title"] = strings.TrimSpace(title)
	}
	if body["method"] != nil || body["path"] != nil {
		if body["method"] == nil {
			body["method"] = current["method"]
		}
		if body["path"] == nil {
			body["path"] = current["path"]
		}
		method := strings.ToUpper(strings.TrimSpace(stringValue(body["method"])))
		path := strings.TrimSpace(stringValue(body["path"]))
		if !methodPattern.MatchString(method) || !strings.HasPrefix(path, "/") {
			return nil, errors.New("请填写有效的 HTTP 方法和以 / 开头的接口路径")
		}
		body["method"], body["path"] = method, path
		if current != nil && path != current["path"] && body["req_params"] == nil {
			body["req_params"] = pathParameters(path, current["req_params"])
		}
	}
	if body["req_body_type"] == nil && body["req_body_form"] != nil && current["req_body_type"] == "form" {
		body["req_body_type"] = "form"
	}
	if body["req_body_type"] == "form" || body["req_body_type"] == "json" {
		if body["req_headers"] == nil {
			body["req_headers"] = arrayOrEmpty(current["req_headers"])
		}
		if body["req_body_type"] == "form" && body["req_body_form"] == nil {
			body["req_body_form"] = arrayOrEmpty(current["req_body_form"])
		}
	}
	// YApi replaces arrays as a whole. Preserve extra fields on known rows
	// without accepting arbitrary new fields from the workbench or MCP.
	for _, key := range []string{"req_params", "req_headers", "req_query", "req_body_form"} {
		rows := array(body[key])
		if len(rows) == 0 || current == nil {
			continue
		}
		prev := map[string]object{}
		for _, v := range array(current[key]) {
			row := record(v)
			if id := stringValue(row["_id"]); id != "" {
				prev[id] = row
			}
		}
		for i, v := range rows {
			patch := record(v)
			id := stringValue(patch["_id"])
			if id == "" || prev[id] == nil {
				continue
			}
			merged := object{}
			for k, val := range prev[id] {
				merged[k] = val
			}
			for k, val := range patch {
				merged[k] = val
			}
			rows[i] = merged
		}
	}
	return body, renderDescription(body)
}

func arrayOrEmpty(v any) []any {
	if a := array(v); a != nil {
		return a
	}
	return []any{}
}

func (c *client) saveInterface(projectID int64, args object, create bool) (object, error) {
	var current object
	var err error
	id := number(args["id"])
	if !create {
		current, err = c.getInterface(projectID, id)
		if err != nil {
			return nil, err
		}
		if err := checkRevision(args, current); err != nil {
			return nil, err
		}
	}
	body, err := prepareInterface(args, current)
	if err != nil {
		return nil, err
	}
	if create {
		body["project_id"] = projectID
		raw, err := c.write("/api/interface/add", body)
		if err != nil {
			return nil, err
		}
		id = number(record(raw)["_id"])
		if id == 0 {
			return nil, errors.New("YApi 已受理新增，但未返回接口 ID，请刷新分类核对")
		}
	} else {
		body["id"] = id
		// YApi uses project_id when updating its tag index and reads the
		// notification summary from the request rather than from storage.
		if len(array(body["tag"])) > 0 || body["switch_notice"] == true {
			body["project_id"] = projectID
		}
		if body["switch_notice"] == true {
			for _, field := range []string{"title", "method", "path", "catid"} {
				if body[field] == nil && current[field] != nil {
					body[field] = current[field]
				}
			}
		}
		if _, err := c.write("/api/interface/up", body); err != nil {
			return nil, err
		}
	}
	return object{"id": id, "project_id": projectID, "url": c.docURL(projectID, id)}, nil
}

func (c *client) run(t *tool, args object) (any, error) {
	if t.write && c.cfg.readOnly {
		return nil, errors.New("此 YApi 连接为只读")
	}
	if t.name == "list_groups" {
		return c.groups()
	}
	if t.name == "list_projects" {
		groupID := number(args["group_id"])
		if groupID == 0 {
			groupID = c.cfg.group
		}
		return c.projects(groupID, stringValue(args["keyword"]))
	}
	projectID := number(args["project_id"])
	p, err := c.project(projectID)
	if err != nil {
		return nil, err
	}
	if cat := number(args["catid"]); cat != 0 && !hasCategory(p, cat) {
		return nil, errors.New("接口分类不属于指定项目")
	}
	switch t.name {
	case "list_categories":
		return object{"categories": categories(p)}, nil
	case "list_interfaces":
		return c.listInterfaces(projectID, args)
	case "get_interface":
		return c.getInterface(projectID, number(args["id"]))
	case "get_project_wiki":
		return c.getWiki(projectID)
	case "create_interface", "update_interface":
		return c.saveInterface(projectID, args, t.name == "create_interface")
	case "save_project_wiki":
		if args["expected_revision"] != nil {
			current, err := c.getWiki(projectID)
			if err != nil {
				return nil, err
			}
			if err := checkRevision(args, current); err != nil {
				return nil, err
			}
		}
		body := object{"project_id": projectID, "markdown": args["markdown"]}
		if err := renderDescription(body); err != nil {
			return nil, err
		}
		if _, err := c.write("/api/plugin/wiki_desc/up", body); err != nil {
			return nil, err
		}
		return object{"project_id": projectID, "url": fmt.Sprintf("%s/project/%d/wiki", c.cfg.base, projectID)}, nil
	}
	return nil, errors.New("未知 YApi 工具")
}

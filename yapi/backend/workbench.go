package main

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
)

// Only the DBX workbench can call these routes. Never publish membership
// administration or project configuration operations through mcp/tools.
var browseTools = []tool{
	{"render_markdown", "预览 Markdown", object{"markdown": textField("正文")}, []string{"markdown"}, false},
	{"interface_catalog", "浏览项目接口与分类", object{"project_id": idField}, []string{"project_id"}, false},
	{"activity", "查看分组或项目动态", object{"project_id": idField, "group_id": idField, "page": integerField("页码", 100000)}, []string{"page"}, false},
}

func workbenchTool(name string) *tool {
	for _, set := range [][]tool{browseTools, adminTools} {
		for i := range set {
			if set[i].name == name {
				return &set[i]
			}
		}
	}
	return nil
}
func (c *client) workbench(t *tool, args object) (any, error) {
	switch t.name {
	case "render_markdown":
		if err := renderDescription(args); err != nil {
			return nil, err
		}
		return selectFields(args, "desc"), nil
	case "interface_catalog":
		return c.catalog(number(args["project_id"]))
	case "activity":
		return c.activity(args)
	default:
		return c.runAdmin(t, args)
	}
}

// list_menu is authoritative for the category order. Some versions omit
// api_opened in that endpoint, so join only the metadata from paged lists.
func (c *client) catalog(id int64) (object, error) {
	p, err := c.project(id)
	if err != nil {
		return nil, err
	}
	menu, err := c.get("/api/interface/list_menu", "project_id", id)
	if err != nil {
		return nil, err
	}
	if _, ok := menu.([]any); !ok {
		return nil, errors.New("接口目录响应无效")
	}
	cats := categories(p)
	catMap := map[int64]object{}
	for _, cat := range cats {
		catMap[number(cat["_id"])] = cat
		cat["count"] = 0
	}
	rows := []object{}
	byID := map[int64]object{}
	missing := false
	for _, v := range array(menu) {
		group := record(v)
		cid := number(group["_id"])
		if cid == 0 || number(group["project_id"]) != id {
			continue
		}
		if catMap[cid] == nil {
			cat := selectFields(group, "_id", "name", "desc", "project_id")
			cat["count"] = 0
			cats = append(cats, cat)
			catMap[cid] = cat
		}
		for _, x := range array(group["list"]) {
			item := record(x)
			iid := number(item["_id"])
			if iid == 0 || byID[iid] != nil || number(item["project_id"]) != id || number(item["catid"]) != cid {
				continue
			}
			meta := selectFields(item, "_id", "project_id", "catid", "title", "method", "path", "status", "tag", "api_opened", "uid", "username", "up_time", "add_time")
			missing = missing || meta["api_opened"] == nil
			byID[iid] = meta
			rows = append(rows, meta)
			catMap[cid]["count"] = catMap[cid]["count"].(int) + 1
		}
	}
	if missing {
		const size = 200
		page, seen := 1, map[int64]bool{}
		for len(seen) < len(rows) {
			q := url.Values{"project_id": {strconv.FormatInt(id, 10)}, "page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(size)}}
			raw, e := c.query("/api/interface/list", q)
			if e != nil {
				break
			}
			batch := array(record(raw)["list"])
			before := len(seen)
			for _, v := range batch {
				item := record(v)
				iid := number(item["_id"])
				match := byID[iid]
				if match == nil || number(item["project_id"]) != id || number(item["catid"]) != number(match["catid"]) {
					continue
				}
				seen[iid] = true
				if opened, ok := item["api_opened"].(bool); ok {
					match["api_opened"] = opened
				}
			}
			if before == len(seen) || (len(batch) < size && number(record(raw)["total"]) <= int64(page)) {
				break
			}
			page++
		}
	}
	// A project page needs tag names and the group's custom field label,
	// not environment addresses, tokens or full settings. Reuse the project
	// we already checked and tolerate read access without group settings.
	project := adminFields(p, "_id", "name", "group_id", "basepath", "switch_notice", "is_json5", "strice", "project_type", "role", "is_mock_open")
	labels := []string{}
	for _, v := range array(p["tag"]) {
		label := stringValue(record(v)["name"])
		if label == "" {
			label = stringValue(v)
		}
		if label != "" {
			labels = append(labels, label)
		}
	}
	project["tag"] = labels
	gid := number(p["group_id"])
	if raw, e := c.get("/api/group/get", "id", gid); e == nil && number(record(raw)["_id"]) == gid {
		project["custom_field"] = adminFields(record(record(raw)["custom_field1"]), "name", "enable")
	}
	return object{"categories": cats, "list": rows, "count": len(rows), "project": project}, nil
}

func (c *client) activity(args object) (object, error) {
	pid, gid := number(args["project_id"]), number(args["group_id"])
	if (pid == 0) == (gid == 0) {
		return nil, errors.New("请选择单一项目或分组")
	}
	kind, id := "group", gid
	if pid != 0 {
		if _, err := c.project(pid); err != nil {
			return nil, err
		}
		kind, id = "project", pid
	} else if err := c.checkGroup(gid); err != nil {
		return nil, err
	}
	page := number(args["page"])
	raw, err := c.query("/api/log/list", url.Values{"type": {kind}, "typeid": {fmt.Sprint(id)}, "page": {fmt.Sprint(page)}, "limit": {"20"}})
	if err != nil {
		return nil, err
	}
	m := record(raw)
	rows, ok := m["list"].([]any)
	if !ok {
		return nil, errors.New("动态列表格式无效")
	}
	entries := []object{}
	for _, v := range rows {
		row := record(v)
		if row == nil {
			continue
		}
		if kind == "project" && row["type"] != nil && row["type"] != kind {
			continue
		}
		if row["type"] == kind && row["typeid"] != nil && number(row["typeid"]) != id {
			continue
		}
		entries = append(entries, selectFields(row, "add_time", "uid", "username", "content"))
	}
	return object{"list": entries, "page": page, "pages": number(m["total"])}, nil
}

package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type tool struct {
	name, description string
	fields            object
	required          []string
	write             bool
}

func textField(description string) object {
	return object{"type": "string", "description": description}
}

func options(values ...string) object {
	return object{"type": "string", "enum": values}
}

func integerField(description string, max int64) object {
	return object{"type": "integer", "description": description, "minimum": int64(1), "maximum": max}
}

func arrayField(item object, description string) object {
	return object{"type": "array", "items": item, "description": description}
}

func objectSchema(fields object, required []string) object {
	schema := object{"type": "object", "properties": fields, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func parameters(description string, extra ...string) object {
	fields := object{"name": textField("参数名"), "desc": textField("说明"), "example": textField("示例"), "_id": textField("已有参数标识")}
	for _, k := range extra {
		switch k {
		case "required":
			fields[k] = options("0", "1")
		case "type":
			fields[k] = options("text", "file")
		case "value":
			fields[k] = textField("参数值")
		}
	}
	return arrayField(objectSchema(fields, []string{"name"}), description)
}

var idField = integerField("使用 YApi 列表或链接中的数字 ID", 1<<53-1)
var revisionField = textField("读取详情时返回的 revision；填写后可检测期间已有的修改")
var documentFields = object{
	"title": textField("接口标题"), "method": textField("HTTP 方法，如 GET、POST"),
	"path": textField("以 / 开头的接口路径，可包含路径变量和固定查询串"), "catid": idField,
	"status": options("undone", "done"), "tag": arrayField(textField("标签"), "接口标签"),
	"markdown":   textField("Markdown 正文，同步生成 YApi 网页使用的 HTML 说明"),
	"req_params": parameters("路径参数"), "req_query": parameters("查询参数", "required", "value"),
	"req_headers": parameters("请求头", "required", "value"), "req_body_type": options("form", "json", "text", "file", "raw"),
	"req_body_form": parameters("表单参数", "type", "required", "value"), "req_body_other": textField("请求体示例或 JSON Schema 文本"),
	"res_body_type": options("json", "text", "xml", "raw", "json-schema"), "res_body": textField("响应示例或 JSON Schema 文本"),
	"req_body_is_json_schema": object{"type": "boolean"}, "res_body_is_json_schema": object{"type": "boolean"},
	"api_opened": object{"type": "boolean", "description": "是否开放接口"}, "switch_notice": object{"type": "boolean", "description": "更新时通知项目成员"},
	"custom_field_value": textField("项目自定义字段的值"),
}

func interfaceFields(extra object) object {
	for k, v := range documentFields {
		extra[k] = v
	}
	return extra
}

var tools = []tool{
	{"list_groups", "列出当前 YApi 账号可见的分组及默认分组", object{}, nil, false},
	{"list_projects", "列出指定分组内可访问的项目，未指定分组时使用连接的默认分组。先调用 list_groups 查询分组", object{
		"group_id": idField, "keyword": textField("项目名称关键词"),
	}, nil, false},
	{"list_categories", "列出项目的接口分类", object{"project_id": idField}, []string{"project_id"}, false},
	{"list_interfaces", "按项目浏览或搜索接口；可按分类筛选，支持分页", object{
		"project_id": idField, "catid": idField, "keyword": textField("匹配接口标题、路径或方法"),
		"page": integerField("页码，从 1 开始", 1<<31-1), "limit": integerField("每页条数，默认 50", 200),
	}, []string{"project_id"}, false},
	{"get_interface", "阅读接口说明、请求参数、请求体、响应和 YApi 原文链接", object{"project_id": idField, "id": idField}, []string{"project_id", "id"}, false},
	{"get_project_wiki", "阅读项目 Wiki；尚未编写时 exists 为 false", object{"project_id": idField}, []string{"project_id"}, false},
	{"create_interface", "在指定项目分类下新增一篇接口文档", interfaceFields(object{"project_id": idField}), []string{"project_id", "catid", "title", "path", "method"}, true},
	{"update_interface", "编辑指定接口，只传需要修改的字段；数组整体替换，expected_revision 可检测过期草稿", interfaceFields(object{
		"project_id": idField, "id": idField, "expected_revision": revisionField,
	}), []string{"project_id", "id"}, true},
	{"save_project_wiki", "首次编写或更新项目 Wiki 全文；每个项目一篇", object{
		"project_id": idField, "markdown": documentFields["markdown"], "expected_revision": revisionField,
	}, []string{"project_id", "markdown"}, true},
}

func discovery() object {
	defs := make([]object, 0, len(tools))
	for _, t := range tools {
		defs = append(defs, object{"name": t.name, "description": t.description, "inputSchema": objectSchema(t.fields, t.required),
			"annotations": object{"readOnlyHint": !t.write, "destructiveHint": false}})
	}
	return object{"tools": defs}
}

func findTool(name string) *tool {
	for i := range tools {
		if tools[i].name == name {
			return &tools[i]
		}
	}
	return nil
}

func validateObject(fields object, required []string, args object) error {
	for _, k := range required {
		if args[k] == nil {
			return fmt.Errorf("缺少参数 %s", k)
		}
	}
	for k, v := range args {
		field := record(fields[k])
		if field == nil {
			return fmt.Errorf("未知参数 %s", k)
		}
		if err := validateValue(k, field, v); err != nil {
			return err
		}
	}
	return nil
}

func validateValue(key string, field object, v any) error {
	switch field["type"] {
	case "integer":
		num, ok := v.(json.Number)
		n, err := num.Int64()
		min, _ := field["minimum"].(int64)
		if !ok || err != nil || n < min || n > field["maximum"].(int64) {
			return fmt.Errorf("%s 应为 %d 至 %d 之间的整数", key, min, field["maximum"])
		}
	case "string":
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s 应为字符串", key)
		}
		if values, ok := field["enum"].([]string); ok && !slices.Contains(values, s) {
			return fmt.Errorf("%s 的可选值为 %s", key, strings.Join(values, "、"))
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("%s 应为布尔值", key)
		}
	case "array":
		items, ok := v.([]any)
		if !ok {
			return fmt.Errorf("%s 应为数组", key)
		}
		for i, item := range items {
			if err := validateValue(fmt.Sprintf("%s[%d]", key, i), record(field["items"]), item); err != nil {
				return err
			}
		}
	case "object":
		if record(v) == nil {
			return fmt.Errorf("%s 应为对象", key)
		}
		required, _ := field["required"].([]string)
		if err := validateObject(record(field["properties"]), required, record(v)); err != nil {
			return fmt.Errorf("%s %w", key, err)
		}
	}
	return nil
}
